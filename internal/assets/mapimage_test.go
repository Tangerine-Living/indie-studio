package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"pixelbench/internal/project"
)

// designPNG 绘制一个 4×3、每格 16px 且两种颜色交替的网格，因此
// 打包器必须将 12 个格子合并为 2 个图集瓦片。
func designPNG(t *testing.T) []byte {
	t.Helper()
	grass := color.NRGBA{R: 0x5a, G: 0xa8, B: 0x48, A: 0xff}
	stone := color.NRGBA{R: 0x9a, G: 0x9a, B: 0x8a, A: 0xff}
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			cellX, cellY := x/16, y/16
			if (cellX+cellY)%2 == 0 {
				img.SetNRGBA(x, y, grass)
			} else {
				img.SetNRGBA(x, y, stone)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode design: %v", err)
	}
	return buf.Bytes()
}

func TestApplyMapFromImagePacksAndPaintsGround(t *testing.T) {
	store := newProject(t)
	asset := seededAsset(t, store)
	design, err := SaveVersion(store, asset.ID, designPNG(t))
	if err != nil {
		t.Fatal(err)
	}
	m := project.GameMap{
		ID:       project.NewID(),
		Name:     "整图测试",
		TileSize: 16,
		Width:    4,
		Height:   3,
		Tilesets: []project.MapTileset{},
		Layers: []project.MapLayer{{
			ID: project.NewID(), Name: "地面", Type: project.MapGround, Visible: true, Opacity: 1,
		}},
		Settings: project.MapSettings{YSort: true, RoofFade: true, HeightStep: 8, Ambient: "#8090a0"},
	}
	saved, err := store.SaveMap(m)
	if err != nil {
		t.Fatal(err)
	}

	built, err := ApplyMapFromImage(store, saved.ID, design.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Tilesets) != 1 {
		t.Fatalf("tilesets = %d, want 1", len(built.Tilesets))
	}
	set := built.Tilesets[0]
	if set.TileSize != 16 || set.Columns != 2 || set.TileCount != 2 {
		t.Fatalf("tileset = %+v", set)
	}
	var ground *project.MapLayer
	for i := range built.Layers {
		if built.Layers[i].Type == project.MapGround {
			ground = &built.Layers[i]
			break
		}
	}
	if ground == nil {
		t.Fatal("ground layer missing")
	}
	if len(ground.Tiles) != 12 {
		t.Fatalf("painted cells = %d, want 12", len(ground.Tiles))
	}
	// 设计图从 (0,0) 的草地开始，并按格子奇偶性交替。
	for _, tile := range ground.Tiles {
		want := 0
		if (tile.X+tile.Y)%2 != 0 {
			want = 1
		}
		if tile.Tile != want {
			t.Fatalf("cell (%d,%d) tile = %d, want %d", tile.X, tile.Y, tile.Tile, want)
		}
		if tile.Set != 0 {
			t.Fatalf("cell (%d,%d) set = %d", tile.X, tile.Y, tile.Set)
		}
	}
	atlas, _, err := LoadAssetImage(store, set.AssetID)
	if err != nil {
		t.Fatal(err)
	}
	if atlas.Bounds().Dx() != 32 || atlas.Bounds().Dy() != 16 {
		t.Fatalf("atlas size = %d×%d, want 32×16", atlas.Bounds().Dx(), atlas.Bounds().Dy())
	}
}

func TestApplyMapFromImageSkipsEmptyCells(t *testing.T) {
	store := newProject(t)
	asset := seededAsset(t, store)
	// 2×1 个格子：右半部分是透明的。
	img := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	green := color.NRGBA{R: 0x40, G: 0x90, B: 0x40, A: 0xff}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, green)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	design, err := SaveVersion(store, asset.ID, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	m := project.GameMap{
		ID:       project.NewID(),
		Name:     "空检测试",
		TileSize: 16,
		Width:    2,
		Height:   1,
		Tilesets: []project.MapTileset{},
		Layers: []project.MapLayer{{
			ID: project.NewID(), Name: "地面", Type: project.MapGround, Visible: true, Opacity: 1,
		}},
		Settings: project.MapSettings{YSort: true, RoofFade: true, HeightStep: 8, Ambient: "#8090a0"},
	}
	saved, err := store.SaveMap(m)
	if err != nil {
		t.Fatal(err)
	}
	built, err := ApplyMapFromImage(store, saved.ID, design.ID)
	if err != nil {
		t.Fatal(err)
	}
	if built.Tilesets[0].TileCount != 1 {
		t.Fatalf("tile count = %d, want 1", built.Tilesets[0].TileCount)
	}
	if len(built.Layers[0].Tiles) != 1 || built.Layers[0].Tiles[0].X != 0 {
		t.Fatalf("tiles = %+v", built.Layers[0].Tiles)
	}
}
