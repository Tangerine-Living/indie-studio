package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"sort"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

// MapOutpaintOptions 是扩边结果生成时对应的画布扩展量。
type MapOutpaintOptions struct {
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
	Left   int `json:"left"`
}

type tileCandidate struct {
	set      int
	tile     int
	img      image.Image
	columns  int
	tileSize int
}

// MapOutpaintPreview 是将生成图片映射到 tileset 后的地图与诊断统计。
type MapOutpaintPreview struct {
	Map                 project.GameMap `json:"map"`
	NewCells            int             `json:"newCells"`
	MatchedCells        int             `json:"matchedCells"`
	TransparentCells    int             `json:"transparentCells"`
	HighDifferenceCells int             `json:"highDifferenceCells"`
	AverageDifference   float64         `json:"averageDifference"`
	// SourceVersion 是预览所针对的源地图内容与当前瓦片集图片字节的
	// 不透明 SHA256 指纹。采纳时前端把它与生成前记录的版本比较，并作为
	// ApplyMapOutpaintAtVersion 的期望摘要传入，用于检测等待 AI 期间
	// 地图或图集是否变化。
	SourceVersion string `json:"sourceVersion"`
}

const maxTileSampleDistance = 25 * (2 + 4 + 3 + 4) * 255
const highDifferenceThreshold = 0.25

// mapFingerprintDomain 让指纹在不同用途间不会意外碰撞。
const mapFingerprintDomain = "pixelbench/map-outpaint-source/v1\x00"

// tilesetByteEntry 是单个瓦片集图片的原始字节快照。
type tilesetByteEntry struct {
	index   int
	assetID string
	data    []byte
}

type tilesetByteSnapshot []tilesetByteEntry

// PreviewMapOutpaint 只计算结果，不写地图。它和 ApplyMapOutpaint 共用同一
// 映射路径，确保用户确认前看到的瓦片效果与最终写回一致。sourceVersion 与
// 候选瓦片共用同一份瓦片集字节快照，因此指纹始终对应实际采样的字节。
func PreviewMapOutpaint(store *project.Store, source project.GameMap, result image.Image, opts MapOutpaintOptions) (MapOutpaintPreview, error) {
	if source.IsIsometric() {
		return MapOutpaintPreview{}, apperr.New("MAP_UNSUPPORTED_ORIENTATION", "等距地图暂不支持 AI 扩边").
			WithDetail("请改用正交地图，或使用「扩展画布」手动扩边。")
	}
	if opts.Top+opts.Right+opts.Bottom+opts.Left <= 0 {
		return MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "没有需要扩展的方向")
	}
	if result == nil {
		return MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "扩边结果为空")
	}
	snapshot := deepCopyMap(source)
	if err := project.ValidateMap(&snapshot); err != nil {
		return MapOutpaintPreview{}, err
	}
	if len(snapshot.Tilesets) == 0 {
		return MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "地图没有图集，无法自动铺瓦")
	}
	candidates, tilesetSnap, err := loadTileCandidatesWithBytes(store, snapshot)
	if err != nil {
		return MapOutpaintPreview{}, err
	}
	if len(candidates) == 0 {
		return MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "找不到可用的瓦片图集")
	}
	// 指纹与候选共用同一份字节快照，避免计算期间图集变更后指纹与采样字节不一致。
	sourceVersion, err := fingerprintFromSnapshot(snapshot, tilesetSnap)
	if err != nil {
		return MapOutpaintPreview{}, err
	}
	preview, err := buildMapOutpaintPreview(snapshot, result, opts, candidates)
	if err != nil {
		return MapOutpaintPreview{}, err
	}
	preview.SourceVersion = sourceVersion
	return preview, nil
}

// MapOutpaintSourceVersion 返回源地图（规范化：去掉时间戳）与当前
// 瓦片集图片字节的 SHA256 指纹。指纹只依赖内容，因此同一内容的地图
// 在任何保存后保持稳定，只有地图内容或图集字节变化才会改变。前端在
// 生成扩边结果前调用，用于后续采纳时检测过期。
func MapOutpaintSourceVersion(store *project.Store, source project.GameMap) (string, error) {
	_, version, err := mapOutpaintSourceSnapshot(store, source)
	return version, err
}

// ApplyMapOutpaint 扩展已保存地图，并将预览中同一套匹配结果写入新图层。
func ApplyMapOutpaint(store *project.Store, mapID, assetID string, opts MapOutpaintOptions) (project.GameMap, error) {
	m, err := store.LoadMap(mapID)
	if err != nil {
		return project.GameMap{}, err
	}
	result, _, err := LoadAssetImage(store, assetID)
	if err != nil {
		return project.GameMap{}, err
	}
	preview, err := PreviewMapOutpaint(store, m, result, opts)
	if err != nil {
		return project.GameMap{}, err
	}
	return store.SaveMap(preview.Map)
}

// ApplyMapOutpaintAtVersion 仅在当前地图与图集的内容指纹仍等于生成时
// 记录的 sourceVersion 时写回，防止等待 AI 期间保存的新编辑（或图集
// 变化）被旧结果覆盖。expectedSourceVersion 是生成前通过
// GetMapOutpaintVersion / PreviewMapOutpaint 得到的不透明 SHA256 摘要
// （不是时间戳）；为空或与当前内容不符时拒绝。
func ApplyMapOutpaintAtVersion(store *project.Store, mapID, assetID string, opts MapOutpaintOptions, expectedSourceVersion string) (project.GameMap, error) {
	if expectedSourceVersion == "" {
		return project.GameMap{}, apperr.New("MAP_OUTPAINT_STALE", "缺少扩边来源版本，请重新生成扩边结果")
	}
	// 先快速校验当前内容，避免对明显过期的请求做昂贵的预览计算。
	current, err := store.LoadMap(mapID)
	if err != nil {
		return project.GameMap{}, err
	}
	if current.IsIsometric() {
		return project.GameMap{}, apperr.New("MAP_UNSUPPORTED_ORIENTATION", "等距地图暂不支持 AI 扩边").
			WithDetail("请改用正交地图，或使用「扩展画布」手动扩边。")
	}
	actual, err := MapOutpaintSourceVersion(store, current)
	if err != nil {
		return project.GameMap{}, err
	}
	if actual != expectedSourceVersion {
		return project.GameMap{}, apperr.New("MAP_OUTPAINT_STALE", "地图已变化，请重新生成扩边结果")
	}
	result, _, err := LoadAssetImage(store, assetID)
	if err != nil {
		return project.GameMap{}, err
	}
	preview, err := PreviewMapOutpaint(store, current, result, opts)
	if err != nil {
		return project.GameMap{}, err
	}
	// 预览的指纹必须仍与期望一致：若计算期间图集变化，预览采用了不同
	// 候选，拒绝采纳，避免用与来源版本不符的瓦片覆盖地图。
	if preview.SourceVersion != expectedSourceVersion {
		return project.GameMap{}, apperr.New("MAP_OUTPAINT_STALE", "地图已变化，请重新生成扩边结果")
	}
	expanded := preview.Map

	// 在写锁内重新读取并校验指纹后再原子写回，关闭检查与写回之间的竞态。
	// check 与 update 直接通过 root 读取文件，不再调用会加锁的 Store 方法。
	return store.SaveMapIfContentMatches(mapID, expectedSourceVersion,
		func(m project.GameMap, root string) (string, error) {
			return mapOutpaintFingerprint(root, m)
		},
		func(m project.GameMap, root string) (project.GameMap, error) {
			return expanded, nil
		},
	)
}

// mapOutpaintSourceSnapshot 校验源地图的深拷贝并返回该快照及其内容
// 指纹（独立读取瓦片集字节）。调用方的 source 不会被改动，因此预览是
// 纯函数。
func mapOutpaintSourceSnapshot(store *project.Store, source project.GameMap) (project.GameMap, string, error) {
	snapshot := deepCopyMap(source)
	if err := project.ValidateMap(&snapshot); err != nil {
		return project.GameMap{}, "", err
	}
	version, err := mapOutpaintFingerprint(store.Root(), snapshot)
	if err != nil {
		return project.GameMap{}, "", err
	}
	return snapshot, version, nil
}

// mapOutpaintFingerprint 独立计算规范化地图内容与各瓦片集图片字节的
// SHA256 指纹。瓦片集图片字节通过与 LoadAssetImage 相同的路径选择
// 逻辑（assetImagePath）读取，因此指纹指向候选加载与前端渲染实际
// 使用的字节。无法读取的瓦片集图片会被跳过，但其元数据仍包含在地图
// 指纹中。
func mapOutpaintFingerprint(root string, m project.GameMap) (string, error) {
	return fingerprintFromSnapshot(m, readTilesetByteSnapshot(root, m))
}

// readTilesetByteSnapshot 通过与 LoadAssetImage 相同的路径选择逻辑读取
// 每个瓦片集的原始图片字节。无法读取的瓦片集被跳过。
func readTilesetByteSnapshot(root string, m project.GameMap) tilesetByteSnapshot {
	var snap tilesetByteSnapshot
	for i, set := range m.Tilesets {
		asset, err := project.ReadAsset(root, set.AssetID)
		if err != nil {
			continue
		}
		path, err := assetImagePath(root, asset)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		snap = append(snap, tilesetByteEntry{index: i, assetID: set.AssetID, data: data})
	}
	return snap
}

// fingerprintFromSnapshot 计算规范化地图内容与给定瓦片集字节快照的
// SHA256 指纹。
func fingerprintFromSnapshot(m project.GameMap, snap tilesetByteSnapshot) (string, error) {
	h := sha256.New()
	h.Write([]byte(mapFingerprintDomain))
	canonical, err := json.Marshal(mapFingerprintView(m))
	if err != nil {
		return "", apperr.Wrap("INVALID_MAP", "无法计算地图指纹", err)
	}
	h.Write(canonical)
	h.Write([]byte{0})
	for _, e := range snap {
		sum := sha256.Sum256(e.data)
		fmt.Fprintf(h, "set=%d asset=%s bytes=%d\x00", e.index, e.assetID, len(e.data))
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// mapFingerprintView 返回去掉时间戳的地图副本，使指纹只反映内容而非
// 保存时刻，因此同一内容的地图在保存后指纹保持稳定。
func mapFingerprintView(m project.GameMap) project.GameMap {
	m.CreatedAt = time.Time{}
	m.UpdatedAt = time.Time{}
	return m
}

// deepCopyMap 复制地图及其嵌套切片，保证预览与指纹不改动调用方数据。
func deepCopyMap(m project.GameMap) project.GameMap {
	c := m
	c.Tilesets = append([]project.MapTileset(nil), m.Tilesets...)
	for i := range c.Tilesets {
		if m.Tilesets[i].SideTile != nil {
			side := *m.Tilesets[i].SideTile
			c.Tilesets[i].SideTile = &side
		}
	}
	c.Layers = append([]project.MapLayer(nil), m.Layers...)
	for i := range c.Layers {
		c.Layers[i].Tiles = append([]project.MapTile(nil), m.Layers[i].Tiles...)
	}
	c.Objects = append([]project.MapObject(nil), m.Objects...)
	c.Heights = append([]project.MapHeight(nil), m.Heights...)
	return c
}

// loadTileCandidatesWithBytes 读取瓦片集图片的原始字节并解码，返回
// 候选瓦片与字节快照。候选与指纹共用同一份字节快照，避免计算期间图集
// 变更后指纹与实际采样字节不一致。无法读取或解码的瓦片集被跳过。
func loadTileCandidatesWithBytes(store *project.Store, m project.GameMap) ([]tileCandidate, tilesetByteSnapshot, error) {
	var candidates []tileCandidate
	var snap tilesetByteSnapshot
	for index, set := range m.Tilesets {
		asset, err := store.GetAsset(set.AssetID)
		if err != nil {
			continue
		}
		path, err := assetImagePath(store.Root(), asset)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		snap = append(snap, tilesetByteEntry{index: index, assetID: set.AssetID, data: data})
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}
		tileSize := set.TileSize
		if tileSize < 1 {
			tileSize = m.TileSize
		}
		if set.Columns < 1 || set.TileCount < 1 {
			continue
		}
		for tile := 0; tile < set.TileCount; tile++ {
			candidates = append(candidates, tileCandidate{
				set: index, tile: tile, img: img, columns: set.Columns, tileSize: tileSize,
			})
		}
	}
	// 稳定排序可在两个瓦片距离相同时保证输出结果确定。
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].set != candidates[j].set {
			return candidates[i].set < candidates[j].set
		}
		return candidates[i].tile < candidates[j].tile
	})
	return candidates, snap, nil
}

func buildMapOutpaintPreview(source project.GameMap, result image.Image, opts MapOutpaintOptions, candidates []tileCandidate) (MapOutpaintPreview, error) {
	// ExpandMap 移动切片与对象坐标；先复制嵌套切片，保证预览纯函数不改动调用方。
	m := deepCopyMap(source)
	oldW, oldH := m.Width, m.Height
	if err := project.ExpandMap(&m, opts.Top, opts.Right, opts.Bottom, opts.Left); err != nil {
		return MapOutpaintPreview{}, err
	}
	resultW := result.Bounds().Dx()
	resultH := result.Bounds().Dy()
	if resultW < 1 || resultH < 1 {
		return MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "扩边结果为空")
	}

	stats := MapOutpaintPreview{Map: m}
	tiles := make([]project.MapTile, 0)
	differenceSum := 0.0
	for y := 0; y < m.Height; y++ {
		for x := 0; x < m.Width; x++ {
			insideOld := x >= opts.Left && x < opts.Left+oldW &&
				y >= opts.Top && y < opts.Top+oldH
			if insideOld {
				continue
			}
			stats.NewCells++
			// 把地图格子映射到结果图的像素区域：结果图横向覆盖
			// m.Width 个格子，因此用地图宽度（格子数）作除数，而不是
			// 像素宽度，否则每个格子只会采样到一条像素带。
			rx0 := x * resultW / m.Width
			ry0 := y * resultH / m.Height
			rx1 := (x + 1) * resultW / m.Width
			ry1 := (y + 1) * resultH / m.Height
			if rx1 <= rx0 || ry1 <= ry0 {
				stats.TransparentCells++
				continue
			}
			rect := image.Rect(rx0, ry0, rx1, ry1)
			if sampleOpaqueRatio(result, rect) < 0.15 {
				stats.TransparentCells++
				continue
			}
			best := -1
			bestDistance := int(^uint(0) >> 1)
			for index, candidate := range candidates {
				distance := tileDistance(result, rect, candidate)
				if distance < bestDistance {
					best = index
					bestDistance = distance
				}
			}
			if best < 0 {
				stats.TransparentCells++
				continue
			}
			tiles = append(tiles, project.MapTile{
				X: x, Y: y,
				Set: candidates[best].set, Tile: candidates[best].tile,
			})
			stats.MatchedCells++
			difference := float64(bestDistance) / maxTileSampleDistance
			differenceSum += difference
			if difference > highDifferenceThreshold {
				stats.HighDifferenceCells++
			}
		}
	}
	if len(tiles) == 0 {
		return MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "扩边结果没有可铺到地图上的非透明瓦片")
	}
	if stats.MatchedCells > 0 {
		stats.AverageDifference = differenceSum / float64(stats.MatchedCells)
	}
	layer := project.MapLayer{
		ID:        project.NewID(),
		Name:      "AI 扩边",
		Type:      project.MapDecoration,
		Elevation: 0,
		Visible:   true,
		Opacity:   1,
		Tiles:     tiles,
	}
	insert := len(m.Layers)
	for index, existing := range m.Layers {
		switch existing.Type {
		case project.MapBuilding, project.MapRoof, project.MapCollision, project.MapLight:
			insert = index
		}
		if insert != len(m.Layers) {
			break
		}
	}
	m.Layers = append(m.Layers, project.MapLayer{})
	copy(m.Layers[insert+1:], m.Layers[insert:])
	m.Layers[insert] = layer
	stats.Map = m
	return stats, nil
}

func sampleOpaqueRatio(src image.Image, rect image.Rectangle) float64 {
	const grid = 4
	opaque := 0
	total := 0
	for gy := 0; gy < grid; gy++ {
		for gx := 0; gx < grid; gx++ {
			x := rect.Min.X + gx*rect.Dx()/grid
			y := rect.Min.Y + gy*rect.Dy()/grid
			total++
			if toNRGBAAt(src, x, y).A >= 32 {
				opaque++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(opaque) / float64(total)
}

func tileDistance(result image.Image, rect image.Rectangle, candidate tileCandidate) int {
	const grid = 5
	sum := 0
	for gy := 0; gy < grid; gy++ {
		for gx := 0; gx < grid; gx++ {
			rx := rect.Min.X + gx*rect.Dx()/grid
			ry := rect.Min.Y + gy*rect.Dy()/grid
			rc := toNRGBAAt(result, rx, ry)

			col := candidate.tile % candidate.columns
			row := candidate.tile / candidate.columns
			tx := col*candidate.tileSize + gx*candidate.tileSize/grid
			ty := row*candidate.tileSize + gy*candidate.tileSize/grid
			tc := toNRGBAAt(candidate.img, tx, ty)
			if rc.A < 32 && tc.A < 32 {
				continue
			}
			dr := int(rc.R) - int(tc.R)
			dg := int(rc.G) - int(tc.G)
			db := int(rc.B) - int(tc.B)
			da := int(rc.A) - int(tc.A)
			if dr < 0 {
				dr = -dr
			}
			if dg < 0 {
				dg = -dg
			}
			if db < 0 {
				db = -db
			}
			if da < 0 {
				da = -da
			}
			sum += 2*dr + 4*dg + 3*db + 4*da
		}
	}
	return sum
}

func toNRGBAAt(src image.Image, x, y int) color.NRGBA {
	c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
	return c
}
