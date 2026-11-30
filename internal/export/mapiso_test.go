package export

import (
	"strings"
	"testing"

	"pixelbench/internal/project"
)

func isoExportMap() project.GameMap {
	return project.GameMap{
		SchemaVersion: project.SchemaVersion,
		ID:            "iso-map",
		Name:          "等距测试",
		TileSize:      32,
		Width:         4,
		Height:        4,
		Orientation:   project.MapOrientationIsometric,
		Heights:       []project.MapHeight{{X: 1, Y: 1, Level: 2}},
		Tilesets: []project.MapTileset{{
			ID: "set", AssetID: "asset-1", TileSize: 32, Columns: 2, TileCount: 4,
			TileWidth: 64, TileHeight: 32,
		}},
		Layers: []project.MapLayer{
			{ID: "ground", Name: "地面", Type: project.MapGround, Visible: true, Opacity: 1, Tiles: []project.MapTile{
				{X: 0, Y: 0, Set: 0, Tile: 0},
				{X: 1, Y: 1, Set: 0, Tile: 1},
			}},
		},
		Objects: []project.MapObject{{
			ID: "chest", Name: "宝箱", Kind: project.MapObjectChest, X: 1, Y: 1, W: 1, H: 1,
		}},
		Settings: project.MapSettings{YSort: true, RoofFade: true, HeightStep: 16, Ambient: "#8090a0"},
	}
}

func isoInfos() []tilesetInfo {
	return []tilesetInfo{{
		firstGID: 1,
		asset:    project.Asset{Name: "图集", Dimensions: project.Dimensions{W: 128, H: 64}},
		image:    "set.png",
		tsx:      "set.tsx",
	}}
}

func TestTiledIsometricExport(t *testing.T) {
	m := isoExportMap()
	xml := tmxXML(m, isoInfos())
	for _, want := range []string{
		`orientation="isometric"`,
		`tilewidth="64"`,
		`tileheight="32"`,
		`pixelbench.orientation" type="string" value="isometric"`,
		`name="heights"`,
		`<property name="level" type="int" value="2"/>`,
		`terrainLevel" type="int" value="2"`,
		`offsety="-32"`,
	} {
		if !strings.Contains(xml, want) {
			t.Fatalf("TMX missing %q:\n%s", want, xml)
		}
	}
	if strings.Count(xml, `<layer `) != 2 {
		t.Fatalf("expected two derived layers (z0, z2):\n%s", xml)
	}
	tsx := tilesetXML(m.Tilesets[0], isoInfos()[0].asset, "set.png")
	if !strings.Contains(tsx, `tilewidth="64"`) || !strings.Contains(tsx, `tileheight="32"`) {
		t.Fatalf("TSX cell size wrong:\n%s", tsx)
	}
}

func TestGodotIsometricExport(t *testing.T) {
	m := isoExportMap()
	tres := tilesetTres(m, []tilesetGodotInfo{{image: "set.png"}})
	for _, want := range []string{"tile_shape = 1", "tile_size = Vector2i(64, 32)", "texture_region_size = Vector2i(64, 32)"} {
		if !strings.Contains(tres, want) {
			t.Fatalf("TileSet missing %q:\n%s", want, tres)
		}
	}
	scene := mapTscn(m, "iso.json", "iso.tres")
	for _, want := range []string{
		`position = Vector2(0, -32)`,
		`z_index = -18`,
		`metadata/pb_terrain_height = 2`,
	} {
		if !strings.Contains(scene, want) {
			t.Fatalf("scene missing %q:\n%s", want, scene)
		}
	}
}

func TestOrthogonalExportStaysFlat(t *testing.T) {
	m := isoExportMap()
	m.Orientation = ""
	m.Heights = nil
	xml := tmxXML(m, isoInfos())
	if !strings.Contains(xml, `orientation="orthogonal"`) || strings.Contains(xml, "heights") ||
		strings.Contains(xml, "offsety") || strings.Contains(xml, "pixelbench.orientation") {
		t.Fatalf("orthogonal export changed:\n%s", xml)
	}
	tres := tilesetTres(m, []tilesetGodotInfo{{image: "set.png"}})
	if strings.Contains(tres, "tile_shape") {
		t.Fatalf("orthogonal TileSet must not set tile_shape:\n%s", tres)
	}
}
