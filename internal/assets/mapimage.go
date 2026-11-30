package assets

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

// mapAtlasTilesPerRow 让打包后的图集接近正方形，这样瓦片
// 选择器会将其显示为紧凑的块，而不是一条很长的条带。
const mapAtlasTilesPerRow = 16

// packedCells 是将一张整图设计切成瓦片格子，并将相同
// 的格子合并为单个图集条目。
type packedCells struct {
	atlas   *image.NRGBA
	columns int
	unique  int
	/** 每个设计格子对应一个图集瓦片，逐行排列；空格子为 -1。 */
	index []int
}

// ApplyMapFromImage 将一张整图 AI 设计转换为普通的图集地图。
// 图片会被适配到地图的像素尺寸，切成瓦片格子，相同的格子
// 会打包进紧凑的图集。每个非空格子都会
// 绘制到地面层，因此地图仍可逐瓦片编辑，而不会
// 变成一整张平面背景。
func ApplyMapFromImage(store *project.Store, mapID, assetID string) (project.GameMap, error) {
	m, err := store.LoadMap(mapID)
	if err != nil {
		return project.GameMap{}, err
	}
	if m.TileSize < 1 || m.Width < 1 || m.Height < 1 {
		return project.GameMap{}, apperr.New("INVALID_MAP", "地图尺寸不合法")
	}
	src, _, err := LoadAssetImage(store, assetID)
	if err != nil {
		return project.GameMap{}, err
	}
	targetW, targetH := m.Width*m.TileSize, m.Height*m.TileSize
	img := toNRGBA(src)
	if img.Bounds().Dx() != targetW || img.Bounds().Dy() != targetH {
		// 提供方渲染时会按整数倍缩小一档；最近邻缩放能让
		// 像素保持方正，而不会模糊每条瓦片接缝。
		img = nearestScale(img, targetW, targetH)
	}
	packed := packMapCells(img, m.TileSize)
	if packed.unique == 0 {
		return project.GameMap{}, apperr.New("INVALID_MAP", "生成结果没有可铺到地图上的像素")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, packed.atlas); err != nil {
		return project.GameMap{}, apperr.Wrap("IO", "无法编码地图图集", err)
	}
	created, err := CreateGeneratedAsset(store, GeneratedInput{
		Name:      m.Name + " 地形",
		Type:      project.AssetTile,
		Width:     packed.atlas.Bounds().Dx(),
		Height:    packed.atlas.Bounds().Dy(),
		Pivot:     project.Point{X: m.TileSize / 2, Y: m.TileSize - 1},
		PNG:       buf.Bytes(),
		Generator: "map-image",
		Provider:  "ai",
		Options:   map[string]any{"mapId": m.ID, "sourceAssetId": assetID},
		Collision: AnimationRect{W: m.TileSize, H: m.TileSize},
	})
	if err != nil {
		return project.GameMap{}, err
	}

	set := project.MapTileset{
		ID:        project.NewID(),
		AssetID:   created.ID,
		TileSize:  m.TileSize,
		Columns:   packed.columns,
		TileCount: packed.unique,
	}
	setIndex := len(m.Tilesets)
	m.Tilesets = append(m.Tilesets, set)

	tiles := make([]project.MapTile, 0, len(packed.index))
	for y := 0; y < m.Height; y++ {
		for x := 0; x < m.Width; x++ {
			tile := packed.index[y*m.Width+x]
			if tile < 0 {
				continue
			}
			tiles = append(tiles, project.MapTile{X: x, Y: y, Set: setIndex, Tile: tile})
		}
	}

	ground := -1
	for i := range m.Layers {
		if m.Layers[i].Type == project.MapGround {
			ground = i
			break
		}
	}
	if ground >= 0 {
		m.Layers[ground].Tiles = tiles
	} else {
		layer := project.MapLayer{
			ID:      project.NewID(),
			Name:    "地面",
			Type:    project.MapGround,
			Visible: true,
			Opacity: 1,
			Tiles:   tiles,
		}
		m.Layers = append([]project.MapLayer{layer}, m.Layers...)
	}
	return store.SaveMap(m)
}

// packMapCells 将设计切成 tileSize 大小的格子并按原始像素去重。
// 相同的地形（草地、石头、水）会合并为一个
// 图集瓦片，因此一张 40×30 的设计通常只需几十个瓦片，而不是 1200 个。
func packMapCells(img *image.NRGBA, tileSize int) packedCells {
	cols := img.Bounds().Dx() / tileSize
	rows := img.Bounds().Dy() / tileSize
	if cols < 1 || rows < 1 {
		return packedCells{index: []int{}}
	}
	index := make([]int, 0, cols*rows)
	cells := make([]*image.NRGBA, 0)
	// 对每个格子做哈希，而不是用其 4 KB 像素块作为 map 键；
	// 下面的比较可防止哈希碰撞把不同的瓦片错误合并。
	seen := map[uint64][]int{}
	rowBytes := tileSize * 4
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			cell := image.NewNRGBA(image.Rect(0, 0, tileSize, tileSize))
			for row := 0; row < tileSize; row++ {
				from := (y*tileSize+row)*img.Stride + x*tileSize*4
				copy(cell.Pix[row*cell.Stride:row*cell.Stride+rowBytes], img.Pix[from:from+rowBytes])
			}
			if cellEmpty(cell) {
				index = append(index, -1)
				continue
			}
			key := hashPixels(cell.Pix)
			at := -1
			for _, candidate := range seen[key] {
				if bytes.Equal(cells[candidate].Pix, cell.Pix) {
					at = candidate
					break
				}
			}
			if at < 0 {
				at = len(cells)
				seen[key] = append(seen[key], at)
				cells = append(cells, cell)
			}
			index = append(index, at)
		}
	}
	columns := mapAtlasTilesPerRow
	if len(cells) < columns {
		columns = len(cells)
	}
	if columns < 1 {
		return packedCells{index: index}
	}
	atlasRows := (len(cells) + columns - 1) / columns
	atlas := image.NewNRGBA(image.Rect(0, 0, columns*tileSize, atlasRows*tileSize))
	for i, cell := range cells {
		x := (i % columns) * tileSize
		y := (i / columns) * tileSize
		draw.Draw(atlas, image.Rect(x, y, x+tileSize, y+tileSize), cell, image.Point{}, draw.Src)
	}
	return packedCells{atlas: atlas, columns: columns, unique: len(cells), index: index}
}

// hashPixels 对格子的字节做 FNV-1a 哈希；对几千个格子来说开销足够低，
// 且避免了为每个瓦片分配一个字符串。
func hashPixels(pix []byte) uint64 {
	var hash uint64 = 14695981039346656037
	for _, b := range pix {
		hash ^= uint64(b)
		hash *= 1099511628211
	}
	return hash
}

func cellEmpty(cell *image.NRGBA) bool {
	for i := 3; i < len(cell.Pix); i += 4 {
		if cell.Pix[i] != 0 {
			return false
		}
	}
	return true
}

// nearestScale 将源图映射到精确的像素尺寸且不混色，因此
// 当提供方渲染得较小时，生成的像素画仍能保持锐利边缘。
func nearestScale(src *image.NRGBA, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	sw := src.Bounds().Dx()
	sh := src.Bounds().Dy()
	if sw < 1 || sh < 1 {
		return dst
	}
	dstPix := dst.Pix
	srcPix := src.Pix
	for y := 0; y < height; y++ {
		sy := y * sh / height
		srcRow := sy * src.Stride
		dstRow := y * dst.Stride
		for x := 0; x < width; x++ {
			from := srcRow + (x*sw/width)*4
			to := dstRow + x*4
			dstPix[to] = srcPix[from]
			dstPix[to+1] = srcPix[from+1]
			dstPix[to+2] = srcPix[from+2]
			dstPix[to+3] = srcPix[from+3]
		}
	}
	return dst
}
