package assets

import (
	"image"
	"testing"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

func isometricMap() project.GameMap {
	side := 3
	return project.GameMap{
		ID:          "iso-map",
		Name:        "等距测试",
		TileSize:    32,
		Width:       8,
		Height:      6,
		Orientation: project.MapOrientationIsometric,
		Tilesets: []project.MapTileset{{
			ID: "set", AssetID: "asset-1", TileSize: 32, Columns: 4, TileCount: 16,
			SideTile: &side, TileWidth: 64, TileHeight: 32,
		}},
		Layers:  []project.MapLayer{{ID: "ground", Name: "地面", Type: project.MapGround, Visible: true, Opacity: 1}},
		Heights: []project.MapHeight{{X: 1, Y: 2, Level: 2}},
	}
}

func TestPreviewMapOutpaintRejectsIsometric(t *testing.T) {
	result := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	_, err := PreviewMapOutpaint(nil, isometricMap(), result, MapOutpaintOptions{})
	if !apperr.Is(err, "MAP_UNSUPPORTED_ORIENTATION") {
		t.Fatalf("isometric outpaint must be rejected, got %v", err)
	}
}

func TestCreateMapStitchRejectsIsometric(t *testing.T) {
	store, source := stitchTestMap(t, 8, 6, 16)
	source.Orientation = project.MapOrientationIsometric
	if _, err := store.SaveMap(source); err != nil {
		t.Fatal(err)
	}
	_, err := CreateMapStitch(store, source, "", 4, 0, 0)
	if !apperr.Is(err, "MAP_UNSUPPORTED_ORIENTATION") {
		t.Fatalf("isometric stitch must be rejected, got %v", err)
	}
}

func TestDeepCopyMapClonesHeightsAndSideTile(t *testing.T) {
	original := isometricMap()
	copied := deepCopyMap(original)
	copied.Heights[0].Level = 9
	*copied.Tilesets[0].SideTile = 7
	if original.Heights[0].Level != 2 {
		t.Fatalf("heights slice was not deep copied: %+v", original.Heights)
	}
	if *original.Tilesets[0].SideTile != 3 {
		t.Fatalf("side tile pointer was not deep copied: %v", *original.Tilesets[0].SideTile)
	}
}
