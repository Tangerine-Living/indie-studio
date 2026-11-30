package assets

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
)

func TestApplyMapOutpaintFillsNewBorder(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas, result := list[0], list[1]
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, 16, 16, red)); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveVersion(store, result.ID, encodePNG(t, 64, 64, red)); err != nil {
		t.Fatal(err)
	}
	m := project.GameMap{
		ID:       project.NewID(),
		Name:     "扩边测试",
		TileSize: 16,
		Width:    2,
		Height:   2,
		Tilesets: []project.MapTileset{{
			ID: project.NewID(), AssetID: atlas.ID, TileSize: 16, Columns: 1, TileCount: 1,
		}},
		Layers: []project.MapLayer{{
			ID: project.NewID(), Name: "地面", Type: project.MapGround, Visible: true, Opacity: 1,
		}},
		Settings: project.MapSettings{YSort: true, RoofFade: true, HeightStep: 8, Ambient: "#8090a0"},
	}
	saved, err := store.SaveMap(m)
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := ApplyMapOutpaint(store, saved.ID, result.ID, MapOutpaintOptions{
		Top: 1, Right: 1, Bottom: 1, Left: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if expanded.Width != 4 || expanded.Height != 4 {
		t.Fatalf("size = %d×%d", expanded.Width, expanded.Height)
	}
	var layer *project.MapLayer
	for i := range expanded.Layers {
		if expanded.Layers[i].Name == "AI 扩边" {
			layer = &expanded.Layers[i]
		}
	}
	if layer == nil {
		t.Fatal("AI 扩边 layer missing")
	}
	if len(layer.Tiles) != 12 {
		t.Fatalf("new cells = %d, want 12", len(layer.Tiles))
	}
	for _, tile := range layer.Tiles {
		if tile.Set != 0 || tile.Tile != 0 {
			t.Fatalf("tile = %+v", tile)
		}
	}
}

// --- helpers ---

func solidImage(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func fillRegion(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

// cellRegionImage 把结果图按 cols×rows 个格子区域填充，每个区域用
// colorAt(cx, cy) 指定的颜色。区域划分与修正后的格子→像素映射一致。
func cellRegionImage(w, h, cols, rows int, colorAt func(cx, cy int) color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cx := x * cols / w
			cy := y * rows / h
			img.SetNRGBA(x, y, colorAt(cx, cy))
		}
	}
	return img
}

// twoTileAtlasPNG 生成一张两列单行、左右两半分别为 c0/c1 的图集 PNG。
func twoTileAtlasPNG(t *testing.T, tileSize int, c0, c1 color.NRGBA) []byte {
	t.Helper()
	w, h := 2*tileSize, tileSize
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < tileSize {
				img.SetNRGBA(x, y, c0)
			} else {
				img.SetNRGBA(x, y, c1)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode atlas: %v", err)
	}
	return buf.Bytes()
}

// newOutpaintMap 创建并保存一张 1×1 地图，图集指向 atlasAssetID。
func newOutpaintMap(t *testing.T, store *project.Store, atlasAssetID string, tileSize, columns, tileCount int) project.GameMap {
	t.Helper()
	m := project.GameMap{
		ID:       project.NewID(),
		Name:     "扩边测试",
		TileSize: tileSize,
		Width:    1,
		Height:   1,
		Tilesets: []project.MapTileset{{
			ID: project.NewID(), AssetID: atlasAssetID, TileSize: tileSize, Columns: columns, TileCount: tileCount,
		}},
		Layers: []project.MapLayer{{
			ID: project.NewID(), Name: "地面", Type: project.MapGround, Visible: true, Opacity: 1,
		}},
		Settings: project.MapSettings{YSort: true, RoofFade: true, HeightStep: 8, Ambient: "#8090a0"},
	}
	saved, err := store.SaveMap(m)
	if err != nil {
		t.Fatalf("save base map: %v", err)
	}
	return saved
}

func outpaintLayer(m project.GameMap) (project.MapLayer, bool) {
	for _, l := range m.Layers {
		if l.Name == "AI 扩边" {
			return l, true
		}
	}
	return project.MapLayer{}, false
}

// --- sampling ---

// TestPreviewMapOutpaintSamplingNativeAndNonNative 验证格子→像素采样
// 用地图宽度（格子数）而非像素宽度作除数，对原生与非原生尺寸都成立。
func TestPreviewMapOutpaintSamplingNativeAndNonNative(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	blue := color.NRGBA{R: 0x20, G: 0x20, B: 0xc0, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, twoTileAtlasPNG(t, tileSize, red, blue)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 2, 2)

	colorAt := func(cx, cy int) color.NRGBA {
		if cx == 0 {
			return red
		}
		return blue
	}
	opts := MapOutpaintOptions{Right: 1, Bottom: 1}
	// 扩展后 2×2，原格 (0,0) 保留，新增 (1,0)/(0,1)/(1,1)。
	expected := map[string]project.MapTile{
		"1,0": {X: 1, Y: 0, Set: 0, Tile: 1},
		"0,1": {X: 0, Y: 1, Set: 0, Tile: 0},
		"1,1": {X: 1, Y: 1, Set: 0, Tile: 1},
	}

	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"native", 2 * tileSize, 2 * tileSize},
		{"non-native", tileSize, tileSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := cellRegionImage(tc.w, tc.h, 2, 2, colorAt)
			preview, err := PreviewMapOutpaint(store, m, img, opts)
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			layer, ok := outpaintLayer(preview.Map)
			if !ok {
				t.Fatal("AI 扩边 layer missing")
			}
			if len(layer.Tiles) != 3 {
				t.Fatalf("tiles = %d, want 3", len(layer.Tiles))
			}
			got := map[string]project.MapTile{}
			for _, tile := range layer.Tiles {
				got[fmt.Sprintf("%d,%d", tile.X, tile.Y)] = tile
			}
			for key, want := range expected {
				if got[key] != want {
					t.Fatalf("cell %s = %+v, want %+v", key, got[key], want)
				}
			}
		})
	}
}

// TestPreviewMapOutpaintAllFourDirections 验证四个方向同时扩展时新格全部填充。
func TestPreviewMapOutpaintAllFourDirections(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
	result := solidImage(3*tileSize, 3*tileSize, red)

	preview, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Map.Width != 3 || preview.Map.Height != 3 {
		t.Fatalf("size = %d×%d", preview.Map.Width, preview.Map.Height)
	}
	layer, ok := outpaintLayer(preview.Map)
	if !ok {
		t.Fatal("AI 扩边 layer missing")
	}
	if len(layer.Tiles) != 8 {
		t.Fatalf("new cells = %d, want 8", len(layer.Tiles))
	}
	// 原格平移到 (1,1)，其余 8 格为新增。
	seen := map[[2]int]bool{}
	for _, tile := range layer.Tiles {
		if tile.Set != 0 || tile.Tile != 0 {
			t.Fatalf("tile = %+v", tile)
		}
		seen[[2]int{tile.X, tile.Y}] = true
	}
	for x := 0; x < 3; x++ {
		for y := 0; y < 3; y++ {
			if x == 1 && y == 1 {
				continue
			}
			if !seen[[2]int{x, y}] {
				t.Fatalf("missing cell %d,%d", x, y)
			}
		}
	}
}

// --- purity / non-persistence ---

func TestPreviewMapOutpaintPurityAndNonPersistence(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
	result := solidImage(3*tileSize, 3*tileSize, red)

	preview, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}

	// 调用方的源地图不被改动。
	if m.Width != 1 || m.Height != 1 {
		t.Fatalf("source mutated: %d×%d", m.Width, m.Height)
	}
	if _, ok := outpaintLayer(m); ok {
		t.Fatal("source got AI 扩边 layer")
	}
	// 预览不写盘。
	reloaded, err := store.LoadMap(m.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Width != 1 || reloaded.Height != 1 {
		t.Fatalf("map persisted: %d×%d", reloaded.Width, reloaded.Height)
	}
	if _, ok := outpaintLayer(reloaded); ok {
		t.Fatal("map persisted AI 扩边 layer")
	}
	// 预览结果本身是扩展后的地图（仅内存）。
	if preview.Map.Width != 3 || preview.Map.Height != 3 {
		t.Fatalf("preview not expanded: %d×%d", preview.Map.Width, preview.Map.Height)
	}
}

// --- source version ---

func TestPreviewSourceVersionMatchesGetMapOutpaintVersion(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)

	version, err := MapOutpaintSourceVersion(store, m)
	if err != nil {
		t.Fatalf("source version: %v", err)
	}
	if version == "" {
		t.Fatal("empty source version")
	}
	// 指纹稳定。
	version2, err := MapOutpaintSourceVersion(store, m)
	if err != nil || version2 != version {
		t.Fatalf("source version not stable: %q vs %q (%v)", version2, version, err)
	}
	result := solidImage(3*tileSize, 3*tileSize, red)
	preview, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.SourceVersion != version {
		t.Fatalf("preview.SourceVersion = %q, want %q", preview.SourceVersion, version)
	}
}

func TestPreviewSourceVersionTracksTilesetBytes(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	dark := color.NRGBA{R: 0x10, G: 0x10, B: 0x10, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
	result := solidImage(3*tileSize, 3*tileSize, red)
	opts := MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1}

	v1, err := MapOutpaintSourceVersion(store, m)
	if err != nil {
		t.Fatalf("source version: %v", err)
	}
	p1, err := PreviewMapOutpaint(store, m, result, opts)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if p1.SourceVersion != v1 {
		t.Fatalf("preview.SourceVersion = %q, want %q", p1.SourceVersion, v1)
	}

	// 改变图集图片字节后，预览的指纹必须跟踪到实际采样字节。
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, dark)); err != nil {
		t.Fatalf("edit atlas: %v", err)
	}
	v2, err := MapOutpaintSourceVersion(store, m)
	if err != nil {
		t.Fatalf("source version 2: %v", err)
	}
	if v2 == v1 {
		t.Fatal("fingerprint did not change after tileset byte change")
	}
	p2, err := PreviewMapOutpaint(store, m, result, opts)
	if err != nil {
		t.Fatalf("preview 2: %v", err)
	}
	if p2.SourceVersion != v2 {
		t.Fatalf("preview.SourceVersion = %q, want %q", p2.SourceVersion, v2)
	}
	if p2.SourceVersion == p1.SourceVersion {
		t.Fatal("preview source version did not track tileset byte change")
	}
}

func TestMapOutpaintSourceVersionIgnoresTimestamps(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)

	t1 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2030, 6, 6, 0, 0, 0, 0, time.UTC)

	a := m
	a.UpdatedAt = t1
	b := m
	b.UpdatedAt = t2
	vA, err := MapOutpaintSourceVersion(store, a)
	if err != nil {
		t.Fatalf("version A: %v", err)
	}
	vB, err := MapOutpaintSourceVersion(store, b)
	if err != nil {
		t.Fatalf("version B: %v", err)
	}
	if vA != vB {
		t.Fatalf("fingerprint depends on timestamp: %q != %q", vA, vB)
	}

	// 相同时间戳、不同内容 → 指纹必须变化。
	c := deepCopyMap(m)
	c.UpdatedAt = t1
	c.Layers[0].Name = "另一名字"
	vC, err := MapOutpaintSourceVersion(store, c)
	if err != nil {
		t.Fatalf("version C: %v", err)
	}
	if vC == vA {
		t.Fatal("fingerprint did not detect content change at same timestamp")
	}
}

// --- preview tiles == adoption tiles ---

func TestPreviewTilesMatchAdoptionTiles(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas, resultAsset := list[0], list[1]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	blue := color.NRGBA{R: 0x20, G: 0x20, B: 0xc0, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, twoTileAtlasPNG(t, tileSize, red, blue)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 2, 2)
	version, err := MapOutpaintSourceVersion(store, m)
	if err != nil {
		t.Fatalf("source version: %v", err)
	}

	colorAt := func(cx, cy int) color.NRGBA {
		if cx == 0 {
			return red
		}
		return blue
	}
	resultImg := cellRegionImage(2*tileSize, 2*tileSize, 2, 2, colorAt)
	var buf bytes.Buffer
	if err := png.Encode(&buf, resultImg); err != nil {
		t.Fatalf("encode result: %v", err)
	}
	if _, err := SaveVersion(store, resultAsset.ID, buf.Bytes()); err != nil {
		t.Fatalf("save result: %v", err)
	}

	opts := MapOutpaintOptions{Right: 1, Bottom: 1}
	preview, err := PreviewMapOutpaint(store, m, resultImg, opts)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	previewLayer, ok := outpaintLayer(preview.Map)
	if !ok {
		t.Fatal("preview AI 扩边 layer missing")
	}

	adopted, err := ApplyMapOutpaintAtVersion(store, m.ID, resultAsset.ID, opts, version)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	adoptedLayer, ok := outpaintLayer(adopted)
	if !ok {
		t.Fatal("adopted AI 扩边 layer missing")
	}
	if len(previewLayer.Tiles) != len(adoptedLayer.Tiles) {
		t.Fatalf("tile count mismatch: preview=%d adopted=%d", len(previewLayer.Tiles), len(adoptedLayer.Tiles))
	}
	for i := range previewLayer.Tiles {
		if previewLayer.Tiles[i] != adoptedLayer.Tiles[i] {
			t.Fatalf("tile %d mismatch: preview=%+v adopted=%+v", i, previewLayer.Tiles[i], adoptedLayer.Tiles[i])
		}
	}
	if adopted.Width != 2 || adopted.Height != 2 {
		t.Fatalf("adopted size = %d×%d", adopted.Width, adopted.Height)
	}
}

// --- AtVersion accept / reject ---

func TestApplyMapOutpaintAtVersionAcceptsMatchingDigest(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas, resultAsset := list[0], list[1]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
	if _, err := SaveVersion(store, resultAsset.ID, encodePNG(t, 3*tileSize, 3*tileSize, red)); err != nil {
		t.Fatalf("save result: %v", err)
	}
	version, err := MapOutpaintSourceVersion(store, m)
	if err != nil {
		t.Fatalf("source version: %v", err)
	}
	opts := MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1}
	expanded, err := ApplyMapOutpaintAtVersion(store, m.ID, resultAsset.ID, opts, version)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if expanded.Width != 3 || expanded.Height != 3 {
		t.Fatalf("size = %d×%d", expanded.Width, expanded.Height)
	}
	layer, ok := outpaintLayer(expanded)
	if !ok {
		t.Fatal("AI 扩边 layer missing")
	}
	if len(layer.Tiles) != 8 {
		t.Fatalf("tiles = %d, want 8", len(layer.Tiles))
	}
	reloaded, err := store.LoadMap(m.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Width != 3 || reloaded.Height != 3 {
		t.Fatalf("not persisted: %d×%d", reloaded.Width, reloaded.Height)
	}
}

func TestApplyMapOutpaintAtVersionRejectsEmptyDigest(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas, resultAsset := list[0], list[1]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
	if _, err := SaveVersion(store, resultAsset.ID, encodePNG(t, 3*tileSize, 3*tileSize, red)); err != nil {
		t.Fatalf("save result: %v", err)
	}
	_, err = ApplyMapOutpaintAtVersion(store, m.ID, resultAsset.ID, MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1}, "")
	if err == nil {
		t.Fatal("expected error for empty digest")
	}
	if !apperr.Is(err, "MAP_OUTPAINT_STALE") {
		t.Fatalf("error = %v, want MAP_OUTPAINT_STALE", err)
	}
}

func TestApplyMapOutpaintAtVersionStaleRejects(t *testing.T) {
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	opts := MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1}

	setup := func(t *testing.T) (*project.Store, project.GameMap, string, string) {
		t.Helper()
		store := newProject(t)
		list, err := store.ListAssets()
		if err != nil || len(list) < 2 {
			t.Fatalf("need two seeded assets: %v", err)
		}
		atlas, resultAsset := list[0], list[1]
		if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
			t.Fatalf("save atlas: %v", err)
		}
		m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
		if _, err := SaveVersion(store, resultAsset.ID, encodePNG(t, 3*tileSize, 3*tileSize, red)); err != nil {
			t.Fatalf("save result: %v", err)
		}
		version, err := MapOutpaintSourceVersion(store, m)
		if err != nil {
			t.Fatalf("source version: %v", err)
		}
		return store, m, version, resultAsset.ID
	}

	assertStale := func(t *testing.T, store *project.Store, mapID, resultID, version, label string) {
		t.Helper()
		_, err := ApplyMapOutpaintAtVersion(store, mapID, resultID, opts, version)
		if err == nil {
			t.Fatalf("%s: expected stale error", label)
		}
		if !apperr.Is(err, "MAP_OUTPAINT_STALE") {
			t.Fatalf("%s: error = %v, want MAP_OUTPAINT_STALE", label, err)
		}
		// 过期请求不得写回任何扩边图层。
		cur, err := store.LoadMap(mapID)
		if err != nil {
			t.Fatalf("%s: reload: %v", label, err)
		}
		if _, ok := outpaintLayer(cur); ok {
			t.Fatalf("%s: AI 扩边 layer was written despite stale reject", label)
		}
	}

	t.Run("content", func(t *testing.T) {
		store, m, version, resultID := setup(t)
		cur, err := store.LoadMap(m.ID)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		cur.Layers[0].Name = "改过的地面"
		if _, err := store.SaveMap(cur); err != nil {
			t.Fatalf("edit content: %v", err)
		}
		assertStale(t, store, m.ID, resultID, version, "content")
	})

	t.Run("dim", func(t *testing.T) {
		store, m, version, resultID := setup(t)
		cur, err := store.LoadMap(m.ID)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		cur.Width = 2
		if _, err := store.SaveMap(cur); err != nil {
			t.Fatalf("edit dim: %v", err)
		}
		assertStale(t, store, m.ID, resultID, version, "dim")
	})

	t.Run("tileset", func(t *testing.T) {
		store, m, version, resultID := setup(t)
		// 改变地图图集实际引用的素材图片字节。
		atlasID := m.Tilesets[0].AssetID
		if _, err := SaveVersion(store, atlasID, encodePNG(t, tileSize, tileSize, color.NRGBA{R: 0x10, G: 0x10, B: 0x10, A: 0xff})); err != nil {
			t.Fatalf("edit tileset: %v", err)
		}
		assertStale(t, store, m.ID, resultID, version, "tileset")
	})

	t.Run("same-timestamp-edit", func(t *testing.T) {
		store, m, version, resultID := setup(t)
		cur, err := store.LoadMap(m.ID)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		cur.Layers[0].Name = "同时间戳编辑"
		// 保持 UpdatedAt 不变，直接写盘，模拟内容变化但时间戳未动。
		cur.UpdatedAt = m.UpdatedAt
		if err := fsutil.WriteJSONAtomic(project.MapPath(store.Root(), m.ID), cur, 0o644); err != nil {
			t.Fatalf("write same-timestamp edit: %v", err)
		}
		assertStale(t, store, m.ID, resultID, version, "same-timestamp-edit")
	})
}

// --- diagnostics ---

func TestPreviewMapOutpaintDiagnostics(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	green := color.NRGBA{R: 0x20, G: 0xc0, B: 0x20, A: 0xff}
	transparent := color.NRGBA{R: 0, G: 0, B: 0, A: 0}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)

	// 2×2 扩展，新增 (1,0)/(0,1)/(1,1)。
	result := image.NewNRGBA(image.Rect(0, 0, 2*tileSize, 2*tileSize))
	fillRegion(result, image.Rect(tileSize, 0, 2*tileSize, tileSize), red)            // (1,0) 匹配、低差异
	fillRegion(result, image.Rect(0, tileSize, tileSize, 2*tileSize), transparent)    // (0,1) 透明
	fillRegion(result, image.Rect(tileSize, tileSize, 2*tileSize, 2*tileSize), green) // (1,1) 匹配、高差异

	preview, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Right: 1, Bottom: 1})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.NewCells != 3 {
		t.Fatalf("newCells = %d, want 3", preview.NewCells)
	}
	if preview.TransparentCells != 1 {
		t.Fatalf("transparentCells = %d, want 1", preview.TransparentCells)
	}
	if preview.MatchedCells != 2 {
		t.Fatalf("matchedCells = %d, want 2", preview.MatchedCells)
	}
	if preview.HighDifferenceCells != 1 {
		t.Fatalf("highDifferenceCells = %d, want 1", preview.HighDifferenceCells)
	}
	if preview.AverageDifference <= 0 {
		t.Fatalf("averageDifference = %f, want > 0", preview.AverageDifference)
	}
}

// --- bad source / edges ---

func TestPreviewMapOutpaintBadSourceAndEdges(t *testing.T) {
	store := newProject(t)
	list, err := store.ListAssets()
	if err != nil || len(list) < 2 {
		t.Fatalf("need two seeded assets: %v", err)
	}
	atlas := list[0]
	const tileSize = 16
	red := color.NRGBA{R: 0xc0, G: 0x20, B: 0x20, A: 0xff}
	if _, err := SaveVersion(store, atlas.ID, encodePNG(t, tileSize, tileSize, red)); err != nil {
		t.Fatalf("save atlas: %v", err)
	}
	m := newOutpaintMap(t, store, atlas.ID, tileSize, 1, 1)
	result := solidImage(3*tileSize, 3*tileSize, red)

	t.Run("negative-edge", func(t *testing.T) {
		_, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Top: -1, Right: 2, Bottom: 0, Left: 0})
		if err == nil {
			t.Fatal("expected error for negative edge")
		}
	})
	t.Run("oversize-edge", func(t *testing.T) {
		_, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Top: 257, Right: 0, Bottom: 0, Left: 0})
		if err == nil {
			t.Fatal("expected error for oversize edge")
		}
	})
	t.Run("zero-expansion", func(t *testing.T) {
		_, err := PreviewMapOutpaint(store, m, result, MapOutpaintOptions{Top: 0, Right: 0, Bottom: 0, Left: 0})
		if err == nil {
			t.Fatal("expected error for zero expansion")
		}
	})
	t.Run("bad-source", func(t *testing.T) {
		bad := m
		bad.Name = ""
		_, err := PreviewMapOutpaint(store, bad, result, MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1})
		if err == nil {
			t.Fatal("expected error for bad source")
		}
	})
	t.Run("nil-result", func(t *testing.T) {
		_, err := PreviewMapOutpaint(store, m, nil, MapOutpaintOptions{Top: 1, Right: 1, Bottom: 1, Left: 1})
		if err == nil {
			t.Fatal("expected error for nil result")
		}
	})
}
