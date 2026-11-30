package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
)

const (
	maxStitchBlocks = 128
	/** AI 生图侧单块上限：再大模型也处理不了，靠增加分块数解决。 */
	maxStitchBlockSide = 2048
	/** 每边最多分 32 段（=128 块，正好是总块数上限）。 */
	maxStitchSplitN      = 32
	maxStitchSide        = 8192
	maxStitchPixels      = 16 * 1024 * 1024
	maxStitchUploadBytes = 32 * 1024 * 1024
	stitchLayerID        = "map-stitch"
)

// Workspace operations are serialized independently of the Store lock. Never
// acquire this mutex from inside a Store callback: the publication callback
// reads fingerprints directly from root and cannot re-enter Store methods.
var stitchMu sync.Mutex

type StitchRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}
type StitchFeather struct {
	Top    float64 `json:"top"`
	Right  float64 `json:"right"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
}
type MapStitchBlock struct {
	StitchRect
	ID           string        `json:"id"`
	HasImage     bool          `json:"hasImage"`
	HasCandidate bool          `json:"hasCandidate"`
	Feather      StitchFeather `json:"feather"`
	JobID        string        `json:"jobId,omitempty"`
	JobRevision  int           `json:"jobRevision"`
	// These are validated content hashes, never client-supplied paths. Immutable
	// blobs make the manifest the single commit point even on a failed write.
	ImageID     string     `json:"imageId,omitempty"`
	CandidateID string     `json:"candidateId,omitempty"`
	Core        StitchRect `json:"core"`
}
type MapStitchWorkspace struct {
	SchemaVersion int              `json:"schemaVersion"`
	ID            string           `json:"id"`
	MapID         string           `json:"mapId"`
	SourceVersion string           `json:"sourceVersion"`
	SourceMap     project.GameMap  `json:"sourceMap"`
	Revision      int              `json:"revision"`
	Split         int              `json:"split"`
	OverlapX      float64          `json:"overlapX"`
	OverlapY      float64          `json:"overlapY"`
	Blocks        []MapStitchBlock `json:"blocks"`
	Applied       bool             `json:"applied,omitempty"`
	// Written before publishing the map. If the app stops between map commit
	// and manifest update, reopening recognizes this exact committed result.
	CommitVersion string `json:"commitVersion,omitempty"`
}
type MapStitchUpdate struct {
	Action       string        `json:"action"`
	BlockID      string        `json:"blockId,omitempty"`
	ImageDataURL string        `json:"imageDataURL,omitempty"`
	Split        int           `json:"split,omitempty"`
	OverlapX     float64       `json:"overlapX,omitempty"`
	OverlapY     float64       `json:"overlapY,omitempty"`
	Feather      StitchFeather `json:"feather,omitempty"`
	JobID        string        `json:"jobId,omitempty"`
	JobRevision  int           `json:"jobRevision"`
}
type MapStitchPreview struct {
	ImageDataURL     string     `json:"imageDataURL"`
	Bounds           StitchRect `json:"bounds"`
	NewCells         int        `json:"newCells"`
	UniqueTiles      int        `json:"uniqueTiles"`
	RequiredTilesets int        `json:"requiredTilesets"`
	CanApply         bool       `json:"canApply"`
	Warning          string     `json:"warning"`
}
type MapStitchFrames struct {
	Base   string `json:"base"`
	Mask   string `json:"mask"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func GetMapStitch(store *project.Store, mapID string) (*MapStitchWorkspace, error) {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	return getMapStitch(store, mapID)
}

func getMapStitch(store *project.Store, mapID string) (*MapStitchWorkspace, error) {
	if store == nil {
		return nil, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	var ws MapStitchWorkspace
	if err := project.ReadMapStitch(store.Root(), mapID, &ws); err != nil {
		if apperr.Is(err, "MAP_STITCH_NOT_FOUND") {
			return nil, nil
		}
		return nil, err
	}
	if ws.MapID != mapID {
		return nil, stitchInvalid("拼接工作区不匹配")
	}
	if err := validateWorkspace(&ws); err != nil {
		return nil, err
	}
	if !ws.Applied && ws.CommitVersion != "" {
		current, err := store.LoadMap(mapID)
		if err != nil {
			return nil, err
		}
		v, err := MapOutpaintSourceVersion(store, current)
		if err != nil {
			return nil, err
		}
		if v == ws.CommitVersion {
			ws.Applied = true
			ws.Revision++
			if err := project.WriteMapStitch(store.Root(), mapID, ws.ID, ws); err != nil {
				return nil, err
			}
		}
	}
	return &ws, nil
}

func loadWorkspace(store *project.Store, mapID, id string, revision int) (MapStitchWorkspace, error) {
	if !project.ValidID(mapID) || !project.ValidID(id) {
		return MapStitchWorkspace{}, stitchInvalid("拼接工作区 ID 不合法")
	}
	ws, err := getMapStitch(store, mapID)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	if ws == nil || ws.ID != id {
		return MapStitchWorkspace{}, apperr.New("MAP_STITCH_NOT_FOUND", "活动拼接工作区不存在或已重置")
	}
	if revision < 0 || ws.Revision != revision {
		return MapStitchWorkspace{}, apperr.New("MAP_STITCH_REVISION", "拼接工作区已变化，请刷新后重试")
	}
	return *ws, nil
}

func CreateMapStitch(store *project.Store, source project.GameMap, centerPNG string, split int, overlapX, overlapY float64) (MapStitchWorkspace, error) {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	if store == nil {
		return MapStitchWorkspace{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	if !project.ValidID(source.ID) {
		return MapStitchWorkspace{}, stitchInvalid("地图 ID 不合法")
	}
	if source.IsIsometric() {
		return MapStitchWorkspace{}, apperr.New("MAP_UNSUPPORTED_ORIENTATION", "等距地图暂不支持地图拼接").
			WithDetail("请改用正交地图，或使用「扩展画布」手动扩边。")
	}
	if err := validateStitchOptions(split, overlapX, overlapY); err != nil {
		return MapStitchWorkspace{}, err
	}
	old, err := getMapStitch(store, source.ID)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	if old != nil {
		return MapStitchWorkspace{}, apperr.New("MAP_STITCH_EXISTS", "已有拼接工作区，请明确重置后重新开始")
	}
	snapshot := deepCopyMap(source)
	if err := project.ValidateMap(&snapshot); err != nil {
		return MapStitchWorkspace{}, err
	}
	current, err := store.LoadMap(source.ID)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	actual, err := MapOutpaintSourceVersion(store, current)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	expected, err := MapOutpaintSourceVersion(store, snapshot)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	if actual != expected {
		return MapStitchWorkspace{}, stitchStale()
	}
	w, h := current.Width*current.TileSize, current.Height*current.TileSize
	if !stitchSizeOK(w, h) {
		return MapStitchWorkspace{}, stitchInvalid("中心图片范围超过拼接限制")
	}
	// 大图自动细分：用户选 4 块时，若整张地图超过 AI 侧单块上限，
	// 就按 8/12/16… 切分，而不是把「区块尺寸超限」丢给用户。
	split = fitStitchSplit(w, h, current.TileSize, split, overlapX, overlapY)
	raw, img, err := decodeStitchPNG(centerPNG, w, h)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	_ = img // Decode validates the complete PNG before any manifest is written.
	ws := MapStitchWorkspace{SchemaVersion: 1, ID: project.NewID(), MapID: current.ID, SourceVersion: actual, SourceMap: current, Split: split, OverlapX: overlapX, OverlapY: overlapY}
	ws.Blocks = initialStitchBlocks(ws)
	if err := validateWorkspace(&ws); err != nil {
		return MapStitchWorkspace{}, err
	}
	root := store.Root()
	if err := project.CheckMapStitchPath(root, ws.MapID, ws.ID); err != nil {
		return MapStitchWorkspace{}, err
	}
	if err := fsutil.WriteFileAtomic(stitchCenterPath(root, ws), raw, 0o644); err != nil {
		return MapStitchWorkspace{}, stitchIO("无法保存中心图片")
	}
	if err := project.WriteMapStitch(root, ws.MapID, ws.ID, ws); err != nil {
		return MapStitchWorkspace{}, err
	}
	return ws, nil
}

func UpdateMapStitch(store *project.Store, mapID, workspaceID string, expectedRevision int, u MapStitchUpdate) (MapStitchWorkspace, error) {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	ws, err := loadWorkspace(store, mapID, workspaceID, expectedRevision)
	if err != nil {
		return MapStitchWorkspace{}, err
	}
	if ws.Applied {
		return MapStitchWorkspace{}, stitchApplied()
	}
	b := findStitchBlock(&ws, u.BlockID)
	pending := pendingStitchJob(ws)
	if pending != nil {
		if (u.Action != "upload" && u.Action != "unbindJob") || b == nil || b.ID != pending.ID || u.JobID != pending.JobID || u.JobRevision != pending.JobRevision {
			return MapStitchWorkspace{}, apperr.New("MAP_STITCH_JOB", "生成任务进行中，须等待结果或解除对应任务")
		}
	} else if u.JobID != "" && u.Action != "bindJob" {
		return MapStitchWorkspace{}, apperr.New("MAP_STITCH_JOB", "生成任务已失效，不能覆盖当前区块")
	}
	if u.Action != "layout" && u.Action != "expand" && b == nil {
		return MapStitchWorkspace{}, stitchInvalid("区块不存在")
	}
	switch u.Action {
	case "layout":
		for _, block := range ws.Blocks {
			if block.HasImage || block.HasCandidate {
				return MapStitchWorkspace{}, apperr.New("MAP_STITCH_LAYOUT", "已有图片或候选的区块不能重新布局")
			}
		}
		if u.Split == 0 {
			u.Split = ws.Split
		}
		if err := validateStitchOptions(u.Split, u.OverlapX, u.OverlapY); err != nil {
			return MapStitchWorkspace{}, err
		}
		cw, ch := ws.SourceMap.Width*ws.SourceMap.TileSize, ws.SourceMap.Height*ws.SourceMap.TileSize
		ws.Split = fitStitchSplit(cw, ch, ws.SourceMap.TileSize, u.Split, u.OverlapX, u.OverlapY)
		ws.OverlapX, ws.OverlapY = u.OverlapX, u.OverlapY
		ws.Blocks = initialStitchBlocks(ws)
	case "expand":
		if err := expandStitchBlocks(&ws, u.BlockID); err != nil {
			return MapStitchWorkspace{}, err
		}
	case "upload":
		raw, _, err := decodeStitchPNG(u.ImageDataURL, b.Width, b.Height)
		if err != nil {
			return MapStitchWorkspace{}, err
		}
		sum := sha256.Sum256(raw)
		id := hex.EncodeToString(sum[:])
		if err := fsutil.WriteFileAtomic(stitchBlobPath(store.Root(), ws, id), raw, 0o644); err != nil {
			return MapStitchWorkspace{}, stitchIO("无法保存候选图片")
		}
		b.CandidateID, b.HasCandidate = id, true
		b.JobID, b.JobRevision = "", 0
	case "confirm":
		if !b.HasCandidate {
			return MapStitchWorkspace{}, apperr.New("MAP_STITCH_CANDIDATE", "没有待确认的候选图片")
		}
		// Confirm is just an atomic reference change; the previous accepted blob
		// remains durable until and after this manifest has committed.
		if _, err := readStitchImage(stitchBlobPath(store.Root(), ws, b.CandidateID), b.Width, b.Height); err != nil {
			return MapStitchWorkspace{}, err
		}
		b.ImageID, b.HasImage = b.CandidateID, true
		b.CandidateID, b.HasCandidate = "", false
	case "discardCandidate":
		b.CandidateID, b.HasCandidate = "", false
	case "remove":
		b.ImageID, b.CandidateID, b.HasImage, b.HasCandidate = "", "", false, false
	case "feather":
		if err := validateFeather(u.Feather); err != nil {
			return MapStitchWorkspace{}, err
		}
		b.Feather = u.Feather
	case "bindJob":
		if !project.ValidID(u.JobID) || u.JobRevision != expectedRevision {
			return MapStitchWorkspace{}, apperr.New("MAP_STITCH_JOB", "生成任务或模板版本无效")
		}
		if b.Width < 64 || b.Height < 64 || b.Width > 2048 || b.Height > 2048 {
			return MapStitchWorkspace{}, stitchInvalid("AI 区块尺寸必须在 64 到 2048 像素之间")
		}
		b.JobID, b.JobRevision = u.JobID, u.JobRevision
	case "unbindJob":
		if pending == nil {
			return MapStitchWorkspace{}, apperr.New("MAP_STITCH_JOB", "没有匹配的待处理任务")
		}
		b.JobID, b.JobRevision = "", 0
	default:
		return MapStitchWorkspace{}, stitchInvalid("未知的拼接操作")
	}
	if err := validateWorkspace(&ws); err != nil {
		return MapStitchWorkspace{}, err
	}
	ws.Revision++
	ws.CommitVersion = ""
	if err := project.WriteMapStitch(store.Root(), mapID, workspaceID, ws); err != nil {
		return MapStitchWorkspace{}, err
	}
	return ws, nil
}

func PreviewMapStitch(store *project.Store, mapID, workspaceID string, expectedRevision int, candidateBlockID string) (MapStitchPreview, error) {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	ws, err := loadWorkspace(store, mapID, workspaceID, expectedRevision)
	if err != nil {
		return MapStitchPreview{}, err
	}
	comp, bounds, err := composeWorkspace(store, ws, candidateBlockID, "")
	if err != nil {
		return MapStitchPreview{}, err
	}
	packed, cells := packStitchCells(ws.SourceMap, comp, bounds)
	can, warning := stitchCapacity(ws, packed, cells, bounds)
	if ws.Applied {
		can, warning = false, "拼接工作区已应用，请重置后重新开始"
	}
	if pendingStitchJob(ws) != nil {
		can, warning = false, "尚有区块正在生成"
	}
	if can {
		m, e := store.LoadMap(mapID)
		if e != nil {
			return MapStitchPreview{}, e
		}
		v, e := MapOutpaintSourceVersion(store, m)
		if e != nil {
			return MapStitchPreview{}, e
		}
		if v != ws.SourceVersion {
			can, warning = false, "地图或图集已变化，请重置后重新开始"
		}
	}
	raw, err := encodeStitchPNG(comp)
	if err != nil {
		return MapStitchPreview{}, err
	}
	return MapStitchPreview{ImageDataURL: stitchDataURL(raw), Bounds: bounds, NewCells: cells, UniqueTiles: packed.unique, RequiredTilesets: (packed.unique + 4095) / 4096, CanApply: can, Warning: warning}, nil
}

func GetMapStitchTemplate(store *project.Store, mapID, workspaceID string, expectedRevision int, blockID string) (MapStitchFrames, error) {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	ws, err := loadWorkspace(store, mapID, workspaceID, expectedRevision)
	if err != nil {
		return MapStitchFrames{}, err
	}
	if ws.Applied {
		return MapStitchFrames{}, stitchApplied()
	}
	b := findStitchBlock(&ws, blockID)
	if b == nil {
		return MapStitchFrames{}, stitchInvalid("区块不存在")
	}
	if b.Width < 64 || b.Height < 64 || b.Width > 2048 || b.Height > 2048 {
		return MapStitchFrames{}, stitchInvalid("AI 区块尺寸必须在 64 到 2048 像素之间")
	}
	comp, bounds, err := composeWorkspace(store, ws, "", blockID)
	if err != nil {
		return MapStitchFrames{}, err
	}
	base := image.NewNRGBA(image.Rect(0, 0, b.Width, b.Height))
	mask := image.NewGray(base.Bounds())
	for y := 0; y < b.Height; y++ {
		for x := 0; x < b.Width; x++ {
			ix, iy := b.X+x-bounds.X, b.Y+y-bounds.Y
			c := comp.NRGBAAt(ix, iy)
			if c.A != 0 {
				base.SetNRGBA(x, y, c)
			} else {
				mask.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	bb, err := encodeStitchPNG(base)
	if err != nil {
		return MapStitchFrames{}, err
	}
	mb, err := encodeStitchPNG(mask)
	if err != nil {
		return MapStitchFrames{}, err
	}
	return MapStitchFrames{Base: stitchDataURL(bb), Mask: stitchDataURL(mb), Width: b.Width, Height: b.Height}, nil
}

func ApplyMapStitch(store *project.Store, mapID, workspaceID string, expectedRevision int) (project.GameMap, error) {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	ws, err := loadWorkspace(store, mapID, workspaceID, expectedRevision)
	if err != nil {
		return project.GameMap{}, err
	}
	if ws.Applied {
		return project.GameMap{}, stitchApplied()
	}
	if pendingStitchJob(ws) != nil {
		return project.GameMap{}, apperr.New("MAP_STITCH_JOB", "尚有区块正在生成")
	}
	current, err := store.LoadMap(mapID)
	if err != nil {
		return project.GameMap{}, err
	}
	if current.IsIsometric() {
		return project.GameMap{}, apperr.New("MAP_UNSUPPORTED_ORIENTATION", "等距地图暂不支持地图拼接").
			WithDetail("请改用正交地图，或使用「扩展画布」手动扩边。")
	}
	v, err := MapOutpaintSourceVersion(store, current)
	if err != nil {
		return project.GameMap{}, err
	}
	if v != ws.SourceVersion {
		return project.GameMap{}, stitchStale()
	}
	comp, bounds, err := composeWorkspace(store, ws, "", "")
	if err != nil {
		return project.GameMap{}, err
	}
	packed, cells := packStitchCells(current, comp, bounds)
	if ok, warning := stitchCapacity(ws, packed, cells, bounds); !ok {
		return project.GameMap{}, stitchInvalid(warning)
	}
	updated := deepCopyMap(current)
	left, top, right, bottom := expansionForBounds(current, bounds)
	if err := expandStitchMap(&updated, top, right, bottom, left); err != nil {
		return project.GameMap{}, err
	}
	setBase := len(updated.Tilesets)
	staging, err := project.MapStitchStagingStore(store.Root(), mapID, workspaceID)
	if err != nil {
		return project.GameMap{}, err
	}
	var publishIDs []string
	// Atlases are immutable and complete before the guarded map publication.
	// No user asset or existing version is changed, even on a failed guard.
	for first := 0; first < packed.unique; first += 4096 {
		last := first + 4096
		if last > packed.unique {
			last = packed.unique
		}
		atlas, columns := stitchAtlasSlice(packed, first, last, current.TileSize)
		raw, e := encodeStitchPNG(atlas)
		if e != nil {
			return project.GameMap{}, e
		}
		a, e := CreateGeneratedAsset(staging, GeneratedInput{Name: current.Name + " 拼接图集", Type: project.AssetTile, Width: atlas.Bounds().Dx(), Height: atlas.Bounds().Dy(), PNG: raw, Generator: "map-stitch", Provider: "local", Pivot: project.Point{X: current.TileSize / 2, Y: current.TileSize - 1}, Collision: AnimationRect{W: current.TileSize, H: current.TileSize}})
		if e != nil {
			return project.GameMap{}, e
		}
		publishIDs = append(publishIDs, a.ID)
		updated.Tilesets = append(updated.Tilesets, project.MapTileset{ID: project.NewID(), AssetID: a.ID, TileSize: current.TileSize, Columns: columns, TileCount: last - first})
	}
	cols := bounds.Width / current.TileSize
	tiles := make([]project.MapTile, 0, cells)
	for i, t := range packed.index {
		if t >= 0 {
			tiles = append(tiles, project.MapTile{X: i % cols, Y: i / cols, Set: setBase + t/4096, Tile: t % 4096})
		}
	}
	layerIndex := stitchLayerIndex(updated)
	if layerIndex >= 0 {
		updated.Layers[layerIndex].Tiles = append(updated.Layers[layerIndex].Tiles, tiles...)
	} else {
		id := stitchLayerID
		for _, l := range updated.Layers {
			if l.ID == stitchLayerID {
				id = stitchLayerID + "-" + project.NewID()
				break
			}
		}
		layer := project.MapLayer{ID: id, Name: "地图拼接", Type: project.MapDecoration, Visible: true, Opacity: 1, Tiles: tiles}
		insert := len(updated.Layers)
		for i, l := range updated.Layers {
			if l.Type == project.MapBuilding || l.Type == project.MapRoof || l.Type == project.MapLayerObject {
				insert = i
				break
			}
		}
		updated.Layers = append(updated.Layers, project.MapLayer{})
		copy(updated.Layers[insert+1:], updated.Layers[insert:])
		updated.Layers[insert] = layer
	}
	// Normalize before computing the recovery fingerprint, just as the Store
	// will normalize before saving. Only the new layer/sets need normalization.
	if err := project.ValidateMap(&updated); err != nil {
		return project.GameMap{}, err
	}
	snapshot := readTilesetByteSnapshot(store.Root(), current)
	snapshot = append(snapshot, readTilesetByteSnapshot(staging.Root(), updated)...)
	ws.CommitVersion, err = fingerprintFromSnapshot(updated, snapshot)
	if err != nil {
		return project.GameMap{}, err
	}
	if err := project.WriteMapStitch(store.Root(), mapID, workspaceID, ws); err != nil {
		return project.GameMap{}, err
	}
	result, err := store.SaveMapIfContentMatches(mapID, ws.SourceVersion,
		func(m project.GameMap, root string) (string, error) { return mapOutpaintFingerprint(root, m) },
		func(m project.GameMap, root string) (project.GameMap, error) {
			if err := project.PublishMapStitchAssets(root, mapID, workspaceID, publishIDs); err != nil {
				return project.GameMap{}, err
			}
			return updated, nil
		})
	if err != nil {
		if apperr.Is(err, "MAP_OUTPAINT_STALE") {
			return project.GameMap{}, stitchStale()
		}
		return project.GameMap{}, err
	}
	ws.Applied = true
	ws.Revision++
	if err := project.WriteMapStitch(store.Root(), mapID, workspaceID, ws); err != nil {
		return project.GameMap{}, err
	}
	return result, nil
}

func ResetMapStitch(store *project.Store, mapID, workspaceID string, expectedRevision int) error {
	stitchMu.Lock()
	defer stitchMu.Unlock()
	_, err := loadWorkspace(store, mapID, workspaceID, expectedRevision)
	if err != nil {
		return err
	}
	return project.ArchiveMapStitch(store.Root(), mapID, workspaceID)
}

// composeWorkspace is shared by template, comparison preview and Apply. Images
// are drawn in slot order, then the original rectangle is restored with Src,
// including its fully transparent pixels. Confirming never changes the result.
// A non-empty candidate selects one block for comparison; otherwise every
// staged candidate is composited, so the preview always shows what a later
// confirm would produce.
func composeWorkspace(store *project.Store, ws MapStitchWorkspace, candidate, skip string) (*image.NRGBA, StitchRect, error) {
	only := candidate
	if only != "" {
		b := findStitchBlock(&ws, only)
		if b == nil || !b.HasCandidate {
			return nil, StitchRect{}, apperr.New("MAP_STITCH_CANDIDATE", "没有待比较的候选图片")
		}
	}
	tile := ws.SourceMap.TileSize
	old := image.Rect(0, 0, ws.SourceMap.Width*tile, ws.SourceMap.Height*tile)
	bounds := old
	for _, b := range ws.Blocks {
		if b.ID == skip {
			continue
		}
		useCandidate := b.HasCandidate && (only == "" || b.ID == only)
		if !b.HasImage && !useCandidate {
			continue
		}
		bounds = bounds.Union(stitchImageRect(b.StitchRect))
	}
	if !stitchSizeOK(bounds.Dx(), bounds.Dy()) {
		return nil, StitchRect{}, stitchInvalid("拼接合成范围超过 8192 边长或 16M 像素限制")
	}
	center, err := readStitchImage(stitchCenterPath(store.Root(), ws), old.Dx(), old.Dy())
	if err != nil {
		return nil, StitchRect{}, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(out, old.Sub(bounds.Min), center, image.Point{}, draw.Src)
	for _, b := range ws.Blocks {
		if b.ID == skip {
			continue
		}
		id := b.ImageID
		if b.HasCandidate && (only == "" || b.ID == only) {
			id = b.CandidateID
		}
		if id == "" {
			continue
		}
		img, err := readStitchImage(stitchBlobPath(store.Root(), ws, id), b.Width, b.Height)
		if err != nil {
			return nil, StitchRect{}, err
		}
		drawStitchImage(out, img, b.X-bounds.Min.X, b.Y-bounds.Min.Y, b.Feather)
	}
	draw.Draw(out, old.Sub(bounds.Min), center, image.Point{}, draw.Src)
	return out, StitchRect{X: bounds.Min.X, Y: bounds.Min.Y, Width: bounds.Dx(), Height: bounds.Dy()}, nil
}

func drawStitchImage(dst, src *image.NRGBA, ox, oy int, f StitchFeather) {
	for y := 0; y < src.Bounds().Dy(); y++ {
		for x := 0; x < src.Bounds().Dx(); x++ {
			s := src.NRGBAAt(x, y)
			if s.A == 0 {
				continue
			}
			dx, dy := ox+x, oy+y
			d := dst.NRGBAAt(dx, dy)
			if d.A == 0 {
				dst.SetNRGBA(dx, dy, s)
				continue
			}
			weight := stitchEdgeFade(x, y, src.Bounds().Dx(), src.Bounds().Dy(), f)
			sa := float64(s.A) / 255 * weight
			da := float64(d.A) / 255
			a := sa + da*(1-sa)
			if sa == 0 {
				continue
			}
			mix := func(sc, dc uint8) uint8 { return uint8(math.Round((float64(sc)*sa + float64(dc)*da*(1-sa)) / a)) }
			dst.SetNRGBA(dx, dy, color.NRGBA{R: mix(s.R, d.R), G: mix(s.G, d.G), B: mix(s.B, d.B), A: uint8(math.Round(a * 255))})
		}
	}
}
func stitchEdgeFade(x, y, w, h int, f StitchFeather) float64 {
	v := 1.0
	for _, s := range []struct {
		distance int
		span     int
		percent  float64
	}{{x, w, f.Left}, {w - 1 - x, w, f.Right}, {y, h, f.Top}, {h - 1 - y, h, f.Bottom}} {
		if s.percent > 0 {
			v = math.Min(v, float64(s.distance)/(float64(s.span)*s.percent/100))
		}
	}
	return math.Max(0, v)
}

func packStitchCells(m project.GameMap, img *image.NRGBA, b StitchRect) (packedCells, int) {
	newPixels := image.NewNRGBA(img.Bounds())
	copy(newPixels.Pix, img.Pix)
	t := m.TileSize
	old := image.Rect(-b.X, -b.Y, m.Width*t-b.X, m.Height*t-b.Y)
	draw.Draw(newPixels, old, image.Transparent, image.Point{}, draw.Src)
	packed := packMapCells(newPixels, t)
	cells := 0
	for _, i := range packed.index {
		if i >= 0 {
			cells++
		}
	}
	return packed, cells
}
func stitchCapacity(ws MapStitchWorkspace, p packedCells, cells int, b StitchRect) (bool, string) {
	left, top, right, bottom := expansionForBounds(ws.SourceMap, b)
	if ws.SourceMap.Width+left+right > 1024 || ws.SourceMap.Height+top+bottom > 1024 {
		return false, "扩展后地图不能超过 1024 格边长"
	}
	if len(ws.SourceMap.Tilesets)+(p.unique+4095)/4096 > 32 {
		return false, "新增图集会超过 32 个瓦片集上限"
	}
	if len(ws.SourceMap.Layers) >= 32 && stitchLayerIndex(ws.SourceMap) < 0 {
		return false, "新增图层会超过 32 个图层上限"
	}
	if cells == 0 {
		return false, "没有新的非透明地图格子"
	}
	return true, ""
}
func stitchLayerIndex(m project.GameMap) int {
	for i, l := range m.Layers {
		if l.Type == project.MapBuilding || l.Type == project.MapRoof || l.Type == project.MapLayerObject {
			break
		}
		dedicated := l.ID == stitchLayerID || (strings.HasPrefix(l.ID, stitchLayerID+"-") && l.Name == "地图拼接")
		if dedicated && l.Type == project.MapDecoration && l.Visible && l.Opacity == 1 && l.Elevation == 0 {
			return i
		}
	}
	return -1
}
func stitchAtlasSlice(p packedCells, first, last, tile int) (*image.NRGBA, int) {
	columns := 64
	if last-first < columns {
		columns = last - first
	}
	out := image.NewNRGBA(image.Rect(0, 0, columns*tile, ((last-first+columns-1)/columns)*tile))
	for i := first; i < last; i++ {
		dest := image.Rect(((i-first)%columns)*tile, ((i-first)/columns)*tile, ((i-first)%columns+1)*tile, ((i-first)/columns+1)*tile)
		draw.Draw(out, dest, p.atlas, image.Pt(i%p.columns*tile, i/p.columns*tile), draw.Src)
	}
	return out, columns
}
func expansionForBounds(m project.GameMap, b StitchRect) (left, top, right, bottom int) {
	t := m.TileSize
	left, top = max(0, -b.X/t), max(0, -b.Y/t)
	right, bottom = max(0, (b.X+b.Width)/t-m.Width), max(0, (b.Y+b.Height)/t-m.Height)
	return
}
func expandStitchMap(m *project.GameMap, top, right, bottom, left int) error {
	// ExpandMap intentionally limits each UI operation to 256 cells. A stitched
	// workspace can extend farther while still obeying the 1024-cell map limit.
	for top+right+bottom+left > 0 {
		t, r, b, l := min(top, 256), min(right, 256), min(bottom, 256), min(left, 256)
		if err := project.ExpandMap(m, t, r, b, l); err != nil {
			return err
		}
		top, right, bottom, left = top-t, right-r, bottom-b, left-l
	}
	return nil
}

func initialStitchBlocks(ws MapStitchWorkspace) []MapStitchBlock {
	w, h, t := ws.SourceMap.Width*ws.SourceMap.TileSize, ws.SourceMap.Height*ws.SourceMap.TileSize, ws.SourceMap.TileSize
	n := ws.Split / 4
	// Shared integer tile boundaries partition each side exactly, including
	// rectangular centers whose edge cell counts are not divisible by n.
	bw, bh := ((ws.SourceMap.Width+n-1)/n)*t, ((ws.SourceMap.Height+n-1)/n)*t
	cores := make([]StitchRect, 0, ws.Split)
	for side := 0; side < 4; side++ {
		for i := 0; i < n; i++ {
			x0, x1 := i*ws.SourceMap.Width/n*t, (i+1)*ws.SourceMap.Width/n*t
			y0, y1 := i*ws.SourceMap.Height/n*t, (i+1)*ws.SourceMap.Height/n*t
			switch side {
			case 0:
				cores = append(cores, StitchRect{x0, -bh, x1 - x0, bh})
			case 1:
				cores = append(cores, StitchRect{w, y0, bw, y1 - y0})
			case 2:
				cores = append(cores, StitchRect{x0, h, x1 - x0, bh})
			case 3:
				cores = append(cores, StitchRect{-bw, y0, bw, y1 - y0})
			}
		}
	}
	out := make([]MapStitchBlock, 0, len(cores))
	for _, core := range cores {
		out = append(out, newStitchBlock(ws, core))
	}
	return out
}
func newStitchBlock(ws MapStitchWorkspace, core StitchRect) MapStitchBlock {
	t := ws.SourceMap.TileSize
	w, h := ws.SourceMap.Width*t, ws.SourceMap.Height*t
	ox := int(math.Round(float64(core.Width)/float64(t)*ws.OverlapX/100)) * t
	oy := int(math.Round(float64(core.Height)/float64(t)*ws.OverlapY/100)) * t
	r := core
	if core.X >= w {
		r.X -= ox
		r.Width += ox
	}
	if core.X+core.Width <= 0 {
		r.Width += ox
	}
	if core.Y >= h {
		r.Y -= oy
		r.Height += oy
	}
	if core.Y+core.Height <= 0 {
		r.Height += oy
	}
	// Adjacent segments carry each other's confirmed pixels as context too.
	if core.Y < 0 || core.Y >= h {
		if core.X > 0 {
			r.X -= ox
			r.Width += ox
		}
		if core.X+core.Width < w {
			r.Width += ox
		}
	}
	if core.X < 0 || core.X >= w {
		if core.Y > 0 {
			r.Y -= oy
			r.Height += oy
		}
		if core.Y+core.Height < h {
			r.Height += oy
		}
	}
	minimum := ((64 + t - 1) / t) * t
	if r.Width < minimum {
		if core.X < 0 {
			r.X -= minimum - r.Width
		}
		r.Width = minimum
	}
	if r.Height < minimum {
		if core.Y < 0 {
			r.Y -= minimum - r.Height
		}
		r.Height = minimum
	}
	return MapStitchBlock{StitchRect: r, Core: core, ID: project.NewID(), Feather: StitchFeather{Top: 10, Right: 10, Bottom: 10, Left: 10}}
}
func expandStitchBlocks(ws *MapStitchWorkspace, id string) error {
	var cores []StitchRect
	if id == "center" {
		for _, b := range initialStitchBlocks(*ws) {
			cores = append(cores, b.Core)
		}
	} else {
		b := findStitchBlock(ws, id)
		if b == nil || !b.HasImage {
			return apperr.New("MAP_STITCH_EXPAND", "只能从中心或已确认的区块向外扩展")
		}
		r := b.Core
		w, h := ws.SourceMap.Width*ws.SourceMap.TileSize, ws.SourceMap.Height*ws.SourceMap.TileSize
		if r.Y < 0 {
			cores = append(cores, StitchRect{r.X, r.Y - r.Height, r.Width, r.Height})
		}
		if r.X >= w {
			cores = append(cores, StitchRect{r.X + r.Width, r.Y, r.Width, r.Height})
		}
		if r.Y >= h {
			cores = append(cores, StitchRect{r.X, r.Y + r.Height, r.Width, r.Height})
		}
		if r.X < 0 {
			cores = append(cores, StitchRect{r.X - r.Width, r.Y, r.Width, r.Height})
		}
	}
	// 继续向外时新块可能超过 AI 侧上限；按瓦片网格再切分，而不是报错。
	limit := maxStitchBlockSide
	if p := 1 + math.Max(ws.OverlapX, ws.OverlapY)/100; p > 1 {
		limit = int(float64(maxStitchBlockSide) / p)
	}
	split := make([]StitchRect, 0, len(cores))
	for _, r := range cores {
		split = append(split, subdivideStitchCore(r, ws.SourceMap.TileSize, limit)...)
	}
	cores = split

	added := 0
	for _, r := range cores {
		exists := false
		for _, b := range ws.Blocks {
			if b.Core == r {
				exists = true
				break
			}
		}
		if !exists {
			ws.Blocks = append(ws.Blocks, newStitchBlock(*ws, r))
			added++
		}
	}
	if added == 0 {
		return apperr.New("MAP_STITCH_EXPAND", "这些方向已有区块，请从外侧已完成区块继续扩展")
	}
	return nil
}
func findStitchBlock(ws *MapStitchWorkspace, id string) *MapStitchBlock {
	for i := range ws.Blocks {
		if ws.Blocks[i].ID == id {
			return &ws.Blocks[i]
		}
	}
	return nil
}
func pendingStitchJob(ws MapStitchWorkspace) *MapStitchBlock {
	for i := range ws.Blocks {
		if ws.Blocks[i].JobID != "" {
			return &ws.Blocks[i]
		}
	}
	return nil
}
func validateWorkspace(ws *MapStitchWorkspace) error {
	if ws.SchemaVersion != 1 || !project.ValidID(ws.ID) || !project.ValidID(ws.MapID) || ws.MapID != ws.SourceMap.ID || ws.Revision < 0 || !stitchHashOK(ws.SourceVersion) {
		return stitchInvalid("拼接工作区清单无效")
	}
	if ws.CommitVersion != "" && !stitchHashOK(ws.CommitVersion) {
		return stitchInvalid("拼接提交标记无效")
	}
	if err := project.ValidateMap(&ws.SourceMap); err != nil {
		return err
	}
	if !stitchSizeOK(ws.SourceMap.Width*ws.SourceMap.TileSize, ws.SourceMap.Height*ws.SourceMap.TileSize) {
		return stitchInvalid("来源地图超过拼接限制")
	}
	if err := validateStitchOptions(ws.Split, ws.OverlapX, ws.OverlapY); err != nil {
		return err
	}
	if len(ws.Blocks) > maxStitchBlocks {
		return stitchInvalid("拼接区块不能超过 128 个")
	}
	seen := map[string]bool{}
	pending := 0
	t := ws.SourceMap.TileSize
	for _, b := range ws.Blocks {
		if !project.ValidID(b.ID) || seen[b.ID] {
			return stitchInvalid("拼接区块 ID 无效或重复")
		}
		seen[b.ID] = true
		for _, r := range []StitchRect{b.StitchRect, b.Core} {
			if !stitchSizeOK(r.Width, r.Height) || r.X%t != 0 || r.Y%t != 0 || r.Width%t != 0 || r.Height%t != 0 || r.X < -maxStitchSide || r.Y < -maxStitchSide || r.X > maxStitchSide-r.Width || r.Y > maxStitchSide-r.Height {
				return stitchInvalid("拼接区块尺寸或位置超出限制")
			}
		}
		if !stitchImageRect(b.Core).In(stitchImageRect(b.StitchRect)) {
			return stitchInvalid("拼接区块范围无效")
		}
		if b.HasImage != (b.ImageID != "") || b.HasCandidate != (b.CandidateID != "") || (b.ImageID != "" && !stitchHashOK(b.ImageID)) || (b.CandidateID != "" && !stitchHashOK(b.CandidateID)) {
			return stitchInvalid("拼接图片引用无效")
		}
		if err := validateFeather(b.Feather); err != nil {
			return err
		}
		if b.JobID != "" {
			if !project.ValidID(b.JobID) || b.JobRevision < 0 || b.JobRevision >= ws.Revision+1 {
				return stitchInvalid("生成任务引用无效")
			}
			pending++
		}
	}
	if pending > 1 {
		return stitchInvalid("同一工作区只能有一个待处理的生成任务")
	}
	return nil
}

// fitStitchSplit 把用户选的 4/8/12 块布局放大到 AI 侧能处理的粒度：
// 每块（含外扩的重叠区）不超过 maxStitchBlockSide 像素。
// 返回 4 的倍数；地图不大时保持用户的选择。
func fitStitchSplit(mapW, mapH, tile, split int, overlapX, overlapY float64) int {
	if split < 4 {
		split = 4
	}
	n := split / 4
	if n < 1 {
		n = 1
	}
	for n < maxStitchSplitN {
		// mapW/mapH 已是像素；按瓦片向上取整，与 initialStitchBlocks 的切法一致。
		bw := float64(((mapW + n*tile - 1) / (n * tile)) * tile)
		bh := float64(((mapH + n*tile - 1) / (n * tile)) * tile)
		// 外扩块在核心尺寸上再叠加重叠区，按百分比预留。
		if bw*(1+overlapX/100) <= maxStitchBlockSide && bh*(1+overlapY/100) <= maxStitchBlockSide {
			break
		}
		n++
	}
	return n * 4
}

// subdivideStitchCore 把一个过大的核心矩形按瓦片网格切成若干块，
// 用于「从此块继续向外」：新块落在空白区，切分不会与已有内容冲突。
func subdivideStitchCore(r StitchRect, tile, maxBlock int) []StitchRect {
	if r.Width <= maxBlock && r.Height <= maxBlock {
		return []StitchRect{r}
	}
	kx := (r.Width + maxBlock - 1) / maxBlock
	ky := (r.Height + maxBlock - 1) / maxBlock
	if kx < 1 {
		kx = 1
	}
	if ky < 1 {
		ky = 1
	}
	cw := (r.Width/tile + kx - 1) / kx * tile
	ch := (r.Height/tile + ky - 1) / ky * tile
	out := make([]StitchRect, 0, kx*ky)
	for iy := 0; iy < ky; iy++ {
		for ix := 0; ix < kx; ix++ {
			x := r.X + ix*cw
			y := r.Y + iy*ch
			w, h := cw, ch
			if x+w > r.X+r.Width {
				w = r.X + r.Width - x
			}
			if y+h > r.Y+r.Height {
				h = r.Y + r.Height - y
			}
			if w <= 0 || h <= 0 {
				continue
			}
			out = append(out, StitchRect{x, y, w, h})
		}
	}
	return out
}

func validateStitchOptions(split int, x, y float64) error {
	if split < 4 || split > maxStitchBlocks || split%4 != 0 {
		return stitchInvalid("区块布局必须是 4 的倍数，最多 128 块")
	}
	if !stitchPercentOK(x) || !stitchPercentOK(y) {
		return stitchInvalid("重叠比例必须在 0 到 50 之间")
	}
	return nil
}
func validateFeather(f StitchFeather) error {
	for _, p := range []float64{f.Top, f.Right, f.Bottom, f.Left} {
		if !stitchPercentOK(p) {
			return stitchInvalid("羽化比例必须在 0 到 50 之间")
		}
	}
	return nil
}
func stitchPercentOK(p float64) bool { return !math.IsNaN(p) && !math.IsInf(p, 0) && p >= 0 && p <= 50 }
func stitchSizeOK(w, h int) bool {
	return w > 0 && h > 0 && w <= maxStitchSide && h <= maxStitchSide && w <= maxStitchPixels/h
}
func stitchHashOK(id string) bool {
	if len(id) != 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func stitchImageRect(r StitchRect) image.Rectangle {
	return image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
}
func stitchCenterPath(root string, ws MapStitchWorkspace) string {
	return filepath.Join(project.MapStitchWorkspaceDir(root, ws.MapID, ws.ID), "center.png")
}
func stitchBlobPath(root string, ws MapStitchWorkspace, id string) string {
	return filepath.Join(project.MapStitchWorkspaceDir(root, ws.MapID, ws.ID), "images", id+".png")
}
func stitchInvalid(message string) error { return apperr.New("INVALID_MAP_STITCH", message) }
func stitchIO(message string) error      { return apperr.New("IO", message) }
func stitchStale() error {
	return apperr.New("MAP_STITCH_STALE", "地图或图集已变化，请重置工作区后重新开始")
}
func stitchApplied() error {
	return apperr.New("MAP_STITCH_APPLIED", "拼接工作区已应用，请重置后重新开始")
}

func decodeStitchPNG(dataURL string, w, h int) ([]byte, *image.NRGBA, error) {
	// Reject encoded budgets before allocating the decoded buffer.
	if len(dataURL) > ((maxStitchUploadBytes+2)/3)*4+128 {
		return nil, nil, stitchInvalid("图片数据超过 32 MB")
	}
	s := strings.TrimSpace(dataURL)
	if strings.HasPrefix(s, "data:") {
		if !strings.HasPrefix(s, "data:image/png;base64,") {
			return nil, nil, stitchInvalid("拼接图片必须是 PNG")
		}
		s = strings.TrimPrefix(s, "data:image/png;base64,")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(raw) == 0 || len(raw) > maxStitchUploadBytes {
		return nil, nil, stitchInvalid("PNG 图片数据无效或过大")
	}
	img, err := decodeStitchPNGBytes(raw, w, h)
	return raw, img, err
}
func decodeStitchPNGBytes(raw []byte, w, h int) (*image.NRGBA, error) {
	if len(raw) == 0 || len(raw) > maxStitchUploadBytes {
		return nil, stitchInvalid("PNG 图片数据无效或过大")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || !stitchSizeOK(cfg.Width, cfg.Height) {
		return nil, stitchInvalid("PNG 图片尺寸超过拼接限制")
	}
	if (w > 0 && cfg.Width != w) || (h > 0 && cfg.Height != h) {
		return nil, stitchInvalid("PNG 图片尺寸必须与区块或来源地图精确一致，不会自动缩放")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, stitchInvalid("PNG 图片内容无效")
	}
	// The PNG decoder preserves NRGBA bytes (including RGB under alpha=0).
	if n, ok := img.(*image.NRGBA); ok {
		return n, nil
	}
	return toNRGBA(img), nil
}
func readStitchImage(path string, w, h int) (*image.NRGBA, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxStitchUploadBytes {
		return nil, stitchIO("无法读取受管的拼接图片")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, stitchIO("无法读取拼接图片")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxStitchUploadBytes+1))
	if err != nil {
		return nil, stitchIO("无法读取拼接图片")
	}
	return decodeStitchPNGBytes(raw, w, h)
}
func encodeStitchPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, stitchIO("无法编码拼接图片")
	}
	return buf.Bytes(), nil
}
func stitchDataURL(raw []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
}
