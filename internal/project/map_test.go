package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validMap() GameMap {
	return GameMap{
		ID:       "test-map",
		Name:     "测试地图",
		TileSize: 32,
		Width:    8,
		Height:   6,
		Tilesets: []MapTileset{{
			ID: "set", AssetID: "asset-1", TileSize: 32, Columns: 4, TileCount: 16,
		}},
		Layers: []MapLayer{
			{ID: "ground", Name: "地面", Type: MapGround, Visible: true, Opacity: 1, Tiles: []MapTile{
				{X: 0, Y: 0, Set: 0, Tile: 1},
				{X: 0, Y: 0, Set: 0, Tile: 2}, // 重复：后写者胜出
				{X: -1, Y: 0, Set: 0, Tile: 1},
				{X: 99, Y: 0, Set: 0, Tile: 1},
				{X: 1, Y: 0, Set: 3, Tile: 1},
				{X: 2, Y: 0, Set: 0, Tile: 99},
			}},
			{ID: "objects", Name: "对象", Type: MapLayerObject, Visible: true, Opacity: 1},
		},
		Objects: []MapObject{{
			ID: "spawn", Name: "出生点", Kind: MapObjectSpawn, X: 2, Y: 3, W: 1, H: 1,
			YSort: true, Color: "#ffffff",
		}},
		Settings: MapSettings{YSort: true, RoofFade: true, HeightStep: 16, Ambient: "#8090a0"},
	}
}

func TestValidateMapNormalizesSparseTiles(t *testing.T) {
	m := validMap()
	if err := ValidateMap(&m); err != nil {
		t.Fatal(err)
	}
	if m.SchemaVersion != SchemaVersion {
		t.Fatalf("schema = %d", m.SchemaVersion)
	}
	if len(m.Layers[0].Tiles) != 1 || m.Layers[0].Tiles[0].Tile != 2 {
		t.Fatalf("tiles = %+v, want one deduplicated cell", m.Layers[0].Tiles)
	}
	if m.Settings.RoofFade != true || m.Settings.HeightStep != 16 {
		t.Fatalf("settings = %+v", m.Settings)
	}
}

func TestExpandMapShiftsContent(t *testing.T) {
	m := validMap()
	if err := ValidateMap(&m); err != nil {
		t.Fatal(err)
	}
	if err := ExpandMap(&m, 2, 3, 0, 1); err != nil {
		t.Fatalf("ExpandMap: %v", err)
	}
	if m.Width != 12 || m.Height != 8 {
		t.Fatalf("size = %d×%d, want 12×8", m.Width, m.Height)
	}
	if len(m.Layers[0].Tiles) != 1 {
		t.Fatalf("tiles = %+v", m.Layers[0].Tiles)
	}
	if tile := m.Layers[0].Tiles[0]; tile.X != 1 || tile.Y != 2 {
		t.Fatalf("tile = %+v, want shifted to 1,2", tile)
	}
	if m.Objects[0].X != 3 || m.Objects[0].Y != 5 {
		t.Fatalf("object = %+v, want shifted to 3,5", m.Objects[0])
	}
	if err := ExpandMap(&m, 0, 0, 0, 0); err == nil {
		t.Fatal("expected zero expansion to be rejected")
	}
	if err := ExpandMap(&m, 0, 5000, 0, 0); err == nil {
		t.Fatal("expected oversized expansion to be rejected")
	}
}

func TestValidateMapOrientationHeightsAndTilesetCells(t *testing.T) {
	m := validMap()
	m.Orientation = "isometric"
	m.Heights = []MapHeight{
		{X: 0, Y: 0, Level: 2},
		{X: 0, Y: 0, Level: 3}, // 同格后写者胜
		{X: -1, Y: 0, Level: 4},
		{X: 99, Y: 0, Level: 1},
		{X: 1, Y: 1, Level: 0},
		{X: 1, Y: 2, Level: 99},
	}
	side := 5
	m.Tilesets[0].SideTile = &side
	m.Tilesets[0].TileWidth = 64
	m.Tilesets[0].TileHeight = 32
	if err := ValidateMap(&m); err != nil {
		t.Fatal(err)
	}
	if m.Orientation != MapOrientationIsometric {
		t.Fatalf("orientation = %q", m.Orientation)
	}
	if len(m.Heights) != 2 {
		t.Fatalf("heights = %+v, want two normalized cells", m.Heights)
	}
	if m.Heights[0] != (MapHeight{X: 0, Y: 0, Level: 3}) || m.Heights[1] != (MapHeight{X: 1, Y: 2, Level: 16}) {
		t.Fatalf("heights = %+v", m.Heights)
	}
	if m.Tilesets[0].TileWidth != 64 || m.Tilesets[0].TileHeight != 32 {
		t.Fatalf("tileset cell = %d×%d, want 64×32", m.Tilesets[0].TileWidth, m.Tilesets[0].TileHeight)
	}
	if m.Tilesets[0].SideTile == nil || *m.Tilesets[0].SideTile != 5 {
		t.Fatalf("side tile = %v", m.Tilesets[0].SideTile)
	}

	// 方形图集在等距地图上保持 tileWidth=0，由渲染按 tileSize 切片。
	square := validMap()
	square.Orientation = MapOrientationIsometric
	if err := ValidateMap(&square); err != nil {
		t.Fatal(err)
	}
	if square.Tilesets[0].TileWidth != 0 || square.Tilesets[0].TileHeight != 0 {
		t.Fatalf("square atlas must stay unsliced: %d×%d", square.Tilesets[0].TileWidth, square.Tilesets[0].TileHeight)
	}

	// 未知方向回退正交；旧地图不写 orientation；无效侧壁序号清空。
	legacy := validMap()
	badSide := 99
	legacy.Tilesets[0].SideTile = &badSide
	legacy.Orientation = "hex"
	if err := ValidateMap(&legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Orientation != "" || legacy.Tilesets[0].TileWidth != 0 || legacy.Tilesets[0].SideTile != nil {
		t.Fatalf("legacy map normalized incorrectly: orientation=%q width=%d side=%v",
			legacy.Orientation, legacy.Tilesets[0].TileWidth, legacy.Tilesets[0].SideTile)
	}
}

func TestExpandMapShiftsHeights(t *testing.T) {
	m := validMap()
	m.Orientation = MapOrientationIsometric
	m.Heights = []MapHeight{{X: 1, Y: 2, Level: 2}}
	if err := ValidateMap(&m); err != nil {
		t.Fatal(err)
	}
	if err := ExpandMap(&m, 2, 0, 0, 3); err != nil {
		t.Fatal(err)
	}
	if len(m.Heights) != 1 || m.Heights[0] != (MapHeight{X: 4, Y: 4, Level: 2}) {
		t.Fatalf("heights after expand = %+v", m.Heights)
	}
}

func TestGameMapJSONOmitsLegacyFields(t *testing.T) {
	m := validMap()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"orientation", "heights", "sideTile", "tileWidth"} {
		if strings.Contains(string(raw), field) {
			t.Errorf("legacy default map should omit %q: %s", field, raw)
		}
	}
}

func TestValidateMapRejectsBadStructure(t *testing.T) {
	badLayer := validMap()
	badLayer.Layers[0].Type = "magic"
	if err := ValidateMap(&badLayer); err == nil {
		t.Fatal("expected invalid layer type")
	}

	badObject := validMap()
	badObject.Objects[0].Kind = "dragon"
	if err := ValidateMap(&badObject); err == nil {
		t.Fatal("expected invalid object kind")
	}

	tooBig := validMap()
	tooBig.Width = 2048
	if err := ValidateMap(&tooBig); err == nil {
		t.Fatal("expected map size error")
	}
}

func TestMapSaveLoadDeleteRoundTrip(t *testing.T) {
	store := newTestStore(t, "地图项目")
	m := validMap()
	if err := ValidateMap(&m); err != nil {
		t.Fatal(err)
	}
	saved, err := store.SaveMap(m)
	if err != nil {
		t.Fatal(err)
	}
	if saved.UpdatedAt.IsZero() {
		t.Fatal("save did not stamp updatedAt")
	}
	if _, err := os.Stat(MapPath(store.Root(), m.ID)); err != nil {
		t.Fatalf("map file missing: %v", err)
	}
	loaded, err := store.LoadMap(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != m.Name || len(loaded.Layers[0].Tiles) != 1 {
		t.Fatalf("loaded = %+v", loaded)
	}
	if err := store.DeleteMap(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadMap(m.ID); err == nil {
		t.Fatal("deleted map still loads")
	}
	if _, err := os.Stat(filepath.Join(WorkbenchDir(store.Root()), "trash", "maps")); err != nil {
		t.Fatalf("trash folder missing: %v", err)
	}
}
