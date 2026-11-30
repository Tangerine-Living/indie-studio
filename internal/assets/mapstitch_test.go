package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

func stitchTestMap(t *testing.T, w, h, tile int) (*project.Store, project.GameMap) {
	t.Helper()
	store := newProject(t)
	asset := seededAsset(t, store)
	if _, err := SaveVersion(store, asset.ID, encodePNG(t, tile, tile, color.NRGBA{G: 180, A: 255})); err != nil {
		t.Fatal(err)
	}
	m := project.GameMap{ID: project.NewID(), Name: "Stitch test", TileSize: tile, Width: w, Height: h, Tilesets: []project.MapTileset{{ID: project.NewID(), AssetID: asset.ID, TileSize: tile, Columns: 1, TileCount: 1}}, Layers: []project.MapLayer{{ID: project.NewID(), Name: "Ground", Type: project.MapGround, Visible: true, Opacity: 1, Tiles: []project.MapTile{{X: 0, Y: 0, Set: 0, Tile: 0}}}, {ID: project.NewID(), Name: "Building", Type: project.MapBuilding, Visible: true, Opacity: 1}, {ID: project.NewID(), Name: "Roof", Type: project.MapRoof, Visible: true, Opacity: 1}}, Objects: []project.MapObject{{ID: project.NewID(), Name: "Spawn", Kind: project.MapObjectSpawn, X: .5, Y: .5, W: 1, H: 1}}}
	m, err := store.SaveMap(m)
	if err != nil {
		t.Fatal(err)
	}
	return store, m
}
func stitchTestURL(t *testing.T, img image.Image) string {
	t.Helper()
	raw, err := encodeStitchPNG(img)
	if err != nil {
		t.Fatal(err)
	}
	return stitchDataURL(raw)
}
func stitchTestCreate(t *testing.T, store *project.Store, m project.GameMap, split int, overlap float64) MapStitchWorkspace {
	t.Helper()
	center := solidImage(m.Width*m.TileSize, m.Height*m.TileSize, color.NRGBA{G: 180, A: 255})
	ws, err := CreateMapStitch(store, m, stitchTestURL(t, center), split, overlap, overlap)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}
func stitchTestUpdate(t *testing.T, store *project.Store, ws MapStitchWorkspace, u MapStitchUpdate) MapStitchWorkspace {
	t.Helper()
	next, err := UpdateMapStitch(store, ws.MapID, ws.ID, ws.Revision, u)
	if err != nil {
		t.Fatalf("%s: %v", u.Action, err)
	}
	if next.Revision != ws.Revision+1 {
		t.Fatalf("revision = %d after %d", next.Revision, ws.Revision)
	}
	return next
}
func stitchTestUploadConfirm(t *testing.T, store *project.Store, ws MapStitchWorkspace, block MapStitchBlock, img image.Image) MapStitchWorkspace {
	t.Helper()
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "upload", BlockID: block.ID, ImageDataURL: stitchTestURL(t, img)})
	return stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "confirm", BlockID: block.ID})
}
func stitchTestPreviewImage(t *testing.T, p MapStitchPreview) *image.NRGBA {
	t.Helper()
	_, img, err := decodeStitchPNG(p.ImageDataURL, p.Bounds.Width, p.Bounds.Height)
	if err != nil {
		t.Fatal(err)
	}
	return img
}
func stitchTestPattern(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x*11 + y), G: uint8(y * 7), B: uint8(x ^ y), A: uint8(128 + (x+y)%128)})
		}
	}
	return img
}

func TestMapStitchCandidatePreviewAdoptExactAndCenterLocked(t *testing.T) {
	store, m := stitchTestMap(t, 4, 3, 16)
	center := solidImage(64, 48, color.NRGBA{G: 180, A: 255})
	center.SetNRGBA(1, 1, color.NRGBA{R: 90, G: 21, B: 4, A: 0})
	ws, err := CreateMapStitch(store, m, stitchTestURL(t, center), 8, 25, 25)
	if err != nil {
		t.Fatal(err)
	}
	block := ws.Blocks[0]
	pattern := stitchTestPattern(block.Width, block.Height)
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "upload", BlockID: block.ID, ImageDataURL: stitchTestURL(t, pattern)})
	// 默认预览必须显示所有待确认候选：用户看到的就是确认后得到的结果。
	plain, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	if !plain.CanApply || plain.NewCells == 0 || plain.Bounds == (StitchRect{0, 0, 64, 48}) {
		t.Fatalf("candidate missing from default preview: %+v", plain)
	}
	// 显式指定候选块仍可用于单块对照，且与默认结果一致。
	candidate, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, block.ID)
	if err != nil || !candidate.CanApply || candidate.UniqueTiles < 2 {
		t.Fatalf("candidate = %+v, err = %v", candidate, err)
	}
	if candidate.ImageDataURL != plain.ImageDataURL || candidate.Bounds != plain.Bounds {
		t.Fatal("single-candidate preview differs from default preview")
	}
	img := stitchTestPreviewImage(t, candidate)
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			if got, want := img.NRGBAAt(x-candidate.Bounds.X, y-candidate.Bounds.Y), center.NRGBAAt(x, y); got != want {
				t.Fatalf("locked center (%d,%d)=%v want %v", x, y, got, want)
			}
		}
	}
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "confirm", BlockID: block.ID})
	confirmed, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.ImageDataURL != candidate.ImageDataURL || confirmed.Bounds != candidate.Bounds {
		t.Fatal("candidate and confirmed composition differ")
	}
	applied, err := ApplyMapStitch(store, m.ID, ws.ID, ws.Revision)
	if err != nil {
		t.Fatal(err)
	}
	left, top, _, _ := expansionForBounds(m, confirmed.Bounds)
	if len(applied.Tilesets) <= len(m.Tilesets) || applied.Tilesets[0] != m.Tilesets[0] {
		t.Fatal("old tileset indexes changed or no new atlas")
	}
	oldLayer := m.Layers[0]
	oldLayer.Tiles = append([]project.MapTile(nil), oldLayer.Tiles...)
	for i := range oldLayer.Tiles {
		oldLayer.Tiles[i].X += left
		oldLayer.Tiles[i].Y += top
	}
	if !reflect.DeepEqual(applied.Layers[0], oldLayer) {
		t.Fatalf("old layer changed: %+v", applied.Layers[0])
	}
	if applied.Objects[0].ID != m.Objects[0].ID || applied.Objects[0].X != m.Objects[0].X+float64(left) || applied.Objects[0].Y != m.Objects[0].Y+float64(top) {
		t.Fatal("old object changed beyond top/left shift")
	}
	stitch := stitchLayerIndex(applied)
	if stitch != 1 || applied.Layers[stitch+1].Type != project.MapBuilding {
		t.Fatal("stitch layer not below building/roof")
	}
	stitchAssertNewPixels(t, store, applied, img, stitch, confirmed.NewCells)
	if _, err := ApplyMapStitch(store, m.ID, ws.ID, ws.Revision); err == nil {
		t.Fatal("double apply accepted")
	}
	after, _ := store.LoadMap(m.ID)
	if after.Width != applied.Width || after.Height != applied.Height {
		t.Fatal("double apply expanded again")
	}
}

func stitchAssertNewPixels(t *testing.T, store *project.Store, m project.GameMap, img *image.NRGBA, layerIndex, wantCells int) {
	t.Helper()
	if len(m.Layers[layerIndex].Tiles) != wantCells {
		t.Fatalf("new cells %d, want %d", len(m.Layers[layerIndex].Tiles), wantCells)
	}
	atlases := map[int]image.Image{}
	for _, cell := range m.Layers[layerIndex].Tiles {
		set := m.Tilesets[cell.Set]
		atlas := atlases[cell.Set]
		if atlas == nil {
			var err error
			atlas, _, err = LoadAssetImage(store, set.AssetID)
			if err != nil {
				t.Fatal(err)
			}
			atlases[cell.Set] = atlas
		}
		for y := 0; y < m.TileSize; y++ {
			for x := 0; x < m.TileSize; x++ {
				got := color.NRGBAModel.Convert(atlas.At((cell.Tile%set.Columns)*m.TileSize+x, (cell.Tile/set.Columns)*m.TileSize+y)).(color.NRGBA)
				want := img.NRGBAAt(cell.X*m.TileSize+x, cell.Y*m.TileSize+y)
				if got != want {
					t.Fatalf("adopt differs at cell(%d,%d) pixel(%d,%d): %v vs %v", cell.X, cell.Y, x, y, got, want)
				}
			}
		}
	}
}

func TestMapStitchNativePNGAndRectangleLayouts(t *testing.T) {
	store, m := stitchTestMap(t, 3, 5, 24)
	for _, split := range []int{4, 8, 12} {
		ws := stitchTestCreate(t, store, m, split, 25)
		if len(ws.Blocks) != split {
			t.Fatalf("split %d => %d", split, len(ws.Blocks))
		}
		for _, b := range ws.Blocks {
			if b.X%24 != 0 || b.Y%24 != 0 || b.Width%24 != 0 || b.Height%24 != 0 {
				t.Fatalf("unaligned: %+v", b)
			}
			if stitchImageRect(b.Core).Overlaps(image.Rect(0, 0, 72, 120)) {
				t.Fatalf("core overlaps rectangular center: %+v", b.Core)
			}
		}
		n := split / 4
		for side := 0; side < 4; side++ {
			end := 0
			for i := 0; i < n; i++ {
				core := ws.Blocks[side*n+i].Core
				start, span, edge := core.X, core.Width, 72
				if side%2 == 1 {
					start, span, edge = core.Y, core.Height, 120
				}
				if start != end || span <= 0 {
					t.Fatalf("side %d segments are not contiguous: %+v", side, core)
				}
				end = start + span
				if i == n-1 && end != edge {
					t.Fatalf("side %d ends at %d, want %d", side, end, edge)
				}
			}
		}
		b := ws.Blocks[0]
		var native image.Image
		switch split {
		case 4:
			gray := image.NewGray(image.Rect(0, 0, b.Width, b.Height))
			for i := range gray.Pix {
				gray.Pix[i] = uint8(i)
			}
			native = gray
		case 8:
			pal := image.NewPaletted(image.Rect(0, 0, b.Width, b.Height), color.Palette{color.NRGBA{R: 30, G: 60, B: 90, A: 255}, color.NRGBA{R: 190, G: 110, A: 110}})
			for i := range pal.Pix {
				pal.Pix[i] = uint8(i % 2)
			}
			native = pal
		case 12:
			rgba := image.NewRGBA(image.Rect(0, 0, b.Width, b.Height))
			draw.Draw(rgba, rgba.Bounds(), image.NewUniform(color.RGBA{R: 22, G: 50, B: 90, A: 255}), image.Point{}, draw.Src)
			native = rgba
		}
		url := stitchTestURL(t, native)
		ws = stitchTestUploadConfirm(t, store, ws, b, native)
		p, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, "")
		if err != nil {
			t.Fatal(err)
		}
		got := stitchTestPreviewImage(t, p)
		_, want, err := decodeStitchPNG(url, b.Width, b.Height)
		if err != nil {
			t.Fatal(err)
		}
		if got.NRGBAAt(b.X-p.Bounds.X, b.Y-p.Bounds.Y) != want.NRGBAAt(0, 0) {
			t.Fatal("native PNG color lost at outer boundary")
		}
		if err := ResetMapStitch(store, m.ID, ws.ID, ws.Revision); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMapStitchTemplateMasksNeighborContext(t *testing.T) {
	store, m := stitchTestMap(t, 4, 4, 16)
	ws := stitchTestCreate(t, store, m, 8, 25)
	b := ws.Blocks[0]
	frames, err := GetMapStitchTemplate(store, m.ID, ws.ID, ws.Revision, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, base, err := decodeStitchPNG(frames.Base, b.Width, b.Height)
	if err != nil {
		t.Fatal(err)
	}
	_, mask, err := decodeStitchPNG(frames.Mask, b.Width, b.Height)
	if err != nil {
		t.Fatal(err)
	}
	if base.NRGBAAt(0, 0).A != 0 || mask.NRGBAAt(0, 0).R != 255 {
		t.Fatal("unknown part is not transparent/white")
	}
	if base.NRGBAAt(0, b.Height-1).A != 255 || mask.NRGBAAt(0, b.Height-1).R != 0 {
		t.Fatal("center context is not known/black")
	}
	ws = stitchTestUploadConfirm(t, store, ws, b, solidImage(b.Width, b.Height, color.NRGBA{R: 210, A: 255}))
	corner := ws.Blocks[1]
	frames, err = GetMapStitchTemplate(store, m.ID, ws.ID, ws.Revision, corner.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, base, _ = decodeStitchPNG(frames.Base, corner.Width, corner.Height)
	_, mask, _ = decodeStitchPNG(frames.Mask, corner.Width, corner.Height)
	if c := base.NRGBAAt(0, 0); c.R != 210 || mask.NRGBAAt(0, 0).R != 0 {
		t.Fatalf("accepted neighbor context absent: %v", c)
	}
	if _, err := GetMapStitchTemplate(store, m.ID, ws.ID, ws.Revision-1, corner.ID); !apperr.Is(err, "MAP_STITCH_REVISION") {
		t.Fatalf("stale template: %v", err)
	}
}

func TestMapStitchFeatherOnlyOverCoveredAlpha(t *testing.T) {
	src := solidImage(20, 20, color.NRGBA{R: 250, A: 255})
	dst := image.NewNRGBA(src.Bounds())
	fillRegion(dst, image.Rect(0, 0, 10, 20), color.NRGBA{B: 200, A: 255})
	drawStitchImage(dst, src, 0, 0, StitchFeather{Top: 50, Right: 50, Bottom: 50, Left: 50})
	for _, pt := range []image.Point{{19, 0}, {19, 19}, {10, 19}} {
		if got := dst.NRGBAAt(pt.X, pt.Y); got != (color.NRGBA{R: 250, A: 255}) {
			t.Fatalf("outer alpha leaked at %v: %v", pt, got)
		}
	}
	if got := dst.NRGBAAt(0, 5); got != (color.NRGBA{B: 200, A: 255}) {
		t.Fatalf("covered feather boundary should preserve underlying pixel: %v", got)
	}
	if c := dst.NRGBAAt(5, 10); c.A != 255 || c.R == 0 || c.B == 0 {
		t.Fatalf("expected blend without transparency leak: %v", c)
	}
}

func TestMapStitchRevisionJobsAndFailedUploadKeepAccepted(t *testing.T) {
	store, m := stitchTestMap(t, 4, 4, 16)
	ws := stitchTestCreate(t, store, m, 4, 25)
	block := ws.Blocks[0]
	ws = stitchTestUploadConfirm(t, store, ws, block, solidImage(block.Width, block.Height, color.NRGBA{R: 200, A: 255}))
	accepted := ws.Blocks[0].ImageID
	for _, u := range []MapStitchUpdate{{Action: "upload", BlockID: block.ID, ImageDataURL: "invalid"}, {Action: "upload", BlockID: block.ID, ImageDataURL: stitchDataURL(encodePNG(t, 16, 16, color.NRGBA{A: 255}))}} {
		if _, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision, u); err == nil {
			t.Fatal("invalid upload accepted")
		}
		got, err := GetMapStitch(store, m.ID)
		if err != nil || got.Revision != ws.Revision || got.Blocks[0].ImageID != accepted || !got.Blocks[0].HasImage {
			t.Fatal("failed upload changed accepted or revision")
		}
	}
	if _, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision-1, MapStitchUpdate{Action: "remove", BlockID: block.ID}); !apperr.Is(err, "MAP_STITCH_REVISION") {
		t.Fatal(err)
	}
	if _, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision, MapStitchUpdate{Action: "layout", Split: 8}); !apperr.Is(err, "MAP_STITCH_LAYOUT") {
		t.Fatal("layout erased an upload")
	}
	captured := ws.Revision
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "bindJob", BlockID: block.ID, JobID: "job-a", JobRevision: captured})
	for _, u := range []MapStitchUpdate{{Action: "remove", BlockID: block.ID}, {Action: "bindJob", BlockID: ws.Blocks[1].ID, JobID: "job-b", JobRevision: ws.Revision}, {Action: "unbindJob", BlockID: block.ID, JobID: "job-other", JobRevision: captured}, {Action: "upload", BlockID: block.ID, JobID: "job-a", JobRevision: captured + 1}} {
		if _, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision, u); !apperr.Is(err, "MAP_STITCH_JOB") {
			t.Fatalf("pending action %s got %v", u.Action, err)
		}
	}
	if _, err := ApplyMapStitch(store, m.ID, ws.ID, ws.Revision); !apperr.Is(err, "MAP_STITCH_JOB") {
		t.Fatal("apply while pending allowed")
	}
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "unbindJob", BlockID: block.ID, JobID: "job-a", JobRevision: captured})
	captured = ws.Revision
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "bindJob", BlockID: block.ID, JobID: "job-b", JobRevision: captured})
	u := MapStitchUpdate{Action: "upload", BlockID: block.ID, JobID: "job-b", JobRevision: captured, ImageDataURL: stitchDataURL(encodePNG(t, block.Width, block.Height, color.NRGBA{B: 200, A: 255}))}
	ws = stitchTestUpdate(t, store, ws, u)
	if ws.Blocks[0].JobID != "" || !ws.Blocks[0].HasCandidate || ws.Blocks[0].ImageID != accepted {
		t.Fatal("candidate job completion lost old image or retained binding")
	}
	if _, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision, u); !apperr.Is(err, "MAP_STITCH_JOB") {
		t.Fatal("late job upload replay accepted")
	}
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "discardCandidate", BlockID: block.ID})
	if ws.Blocks[0].ImageID != accepted || ws.Blocks[0].HasCandidate {
		t.Fatal("discard removed old accepted image")
	}
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "expand", BlockID: block.ID})
	if len(ws.Blocks) <= 4 || ws.Blocks[4].Core.Y >= block.Core.Y {
		t.Fatal("expand did not go outward")
	}
}

func TestMapStitchReopenStaleResetAndRecovery(t *testing.T) {
	store, m := stitchTestMap(t, 4, 4, 16)
	ws := stitchTestCreate(t, store, m, 4, 25)
	b := ws.Blocks[0]
	ws = stitchTestUploadConfirm(t, store, ws, b, stitchTestPattern(b.Width, b.Height))
	before, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	root := store.Root()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := project.Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := GetMapStitch(reopened, m.ID)
	if err != nil || got == nil || got.Revision != ws.Revision {
		t.Fatalf("reopen: %+v %v", got, err)
	}
	p, err := PreviewMapStitch(reopened, m.ID, ws.ID, ws.Revision, "")
	if err != nil || p.ImageDataURL != before.ImageDataURL {
		t.Fatal("reopen lost managed image bytes")
	}
	m.Name = "Edited while stitching"
	m, err = reopened.SaveMap(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyMapStitch(reopened, m.ID, ws.ID, ws.Revision); !apperr.Is(err, "MAP_STITCH_STALE") {
		t.Fatalf("stale apply: %v", err)
	}
	if err := ResetMapStitch(reopened, m.ID, ws.ID, ws.Revision); err != nil {
		t.Fatal(err)
	}
	archives, err := os.ReadDir(project.MapStitchArchiveDir(root, m.ID))
	if err != nil || len(archives) != 1 {
		t.Fatal("reset did not archive workspace")
	}
	if _, err := os.Stat(filepath.Join(project.MapStitchArchiveDir(root, m.ID), archives[0].Name(), "center.png")); err != nil {
		t.Fatal("reset deleted center")
	}
	if got, err := GetMapStitch(reopened, m.ID); err != nil || got != nil {
		t.Fatal("reset remains active")
	}
	if _, err := UpdateMapStitch(reopened, m.ID, ws.ID, ws.Revision, MapStitchUpdate{Action: "remove", BlockID: b.ID}); !apperr.Is(err, "MAP_STITCH_NOT_FOUND") {
		t.Fatalf("archived mutation allowed: %v", err)
	}
	ws = stitchTestCreate(t, reopened, m, 4, 25)
	b = ws.Blocks[0]
	ws = stitchTestUploadConfirm(t, reopened, ws, b, solidImage(b.Width, b.Height, color.NRGBA{B: 200, A: 255}))
	applied, err := ApplyMapStitch(reopened, m.ID, ws.ID, ws.Revision)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate interruption after the map commit but before Applied/revision
	// were saved, leaving only the durable target fingerprint in the manifest.
	ws.CommitVersion, err = MapOutpaintSourceVersion(reopened, applied)
	if err != nil {
		t.Fatal(err)
	}
	if err := project.WriteMapStitch(root, m.ID, ws.ID, ws); err != nil {
		t.Fatal(err)
	}
	recovered, err := GetMapStitch(reopened, m.ID)
	if err != nil || !recovered.Applied || recovered.Revision != ws.Revision+1 {
		t.Fatalf("recovery=%+v %v", recovered, err)
	}
	if _, err := ApplyMapStitch(reopened, m.ID, ws.ID, recovered.Revision); !apperr.Is(err, "MAP_STITCH_APPLIED") {
		t.Fatalf("recovered apply = %v", err)
	}
	final, _ := reopened.LoadMap(m.ID)
	if final.Width != applied.Width || final.Height != applied.Height {
		t.Fatal("recovery expanded twice")
	}
}

// 大图自动细分：拼接过的地图常常超过 AI 单块上限，用户不应看到「区块尺寸超限」。
func TestMapStitchAutoSplitsLargeMaps(t *testing.T) {
	// 70×30 @32px = 2240×960，4 块时每块都比 2048 宽。
	store, m := stitchTestMap(t, 70, 30, 32)
	ws := stitchTestCreate(t, store, m, 4, 15)
	if ws.Split <= 4 {
		t.Fatalf("split not raised for large map: %d", ws.Split)
	}
	if len(ws.Blocks) != ws.Split {
		t.Fatalf("blocks=%d split=%d", len(ws.Blocks), ws.Split)
	}
	for _, b := range ws.Blocks {
		if b.Width > 2048 || b.Height > 2048 {
			t.Fatalf("block exceeds AI limit: %+v", b)
		}
		if b.Width < 64 || b.Height < 64 {
			t.Fatalf("block below AI minimum: %+v", b)
		}
	}
	// 小地图保持用户选择的布局，不会被无谓地细分。
	small, smallMap := stitchTestMap(t, 20, 15, 32)
	sm := stitchTestCreate(t, small, smallMap, 4, 15)
	if sm.Split != 4 {
		t.Fatalf("small map split changed: %d", sm.Split)
	}
}

func TestMapStitchSplitsAtlasesAndCapacity(t *testing.T) {
	// 128×33 @16px = 2048×528：正好落在 AI 单块上限内，保持 4 块布局；
	// 4224 格仍然超过单个图集 4096 格，能验证图集拆分。
	store, m := stitchTestMap(t, 128, 33, 16)
	ws := stitchTestCreate(t, store, m, 4, 0)
	b := ws.Blocks[0]
	pattern := image.NewNRGBA(image.Rect(0, 0, b.Width, b.Height))
	for y := 0; y < b.Height; y++ {
		for x := 0; x < b.Width; x++ {
			n := (y/16)*128 + x/16
			pattern.SetNRGBA(x, y, color.NRGBA{R: uint8(n), G: uint8(n >> 8), B: 80, A: 255})
		}
	}
	ws = stitchTestUploadConfirm(t, store, ws, b, pattern)
	p, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, "")
	if err != nil || p.UniqueTiles != 128*33 || p.RequiredTilesets != 2 || !p.CanApply {
		t.Fatalf("pack stats=%+v %v", p, err)
	}
	applied, err := ApplyMapStitch(store, m.ID, ws.ID, ws.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied.Tilesets) != 3 || applied.Tilesets[1].TileCount != 4096 || applied.Tilesets[2].TileCount != 128*33-4096 {
		t.Fatal("atlas capacity not split correctly")
	}
	stitchAssertNewPixels(t, store, applied, stitchTestPreviewImage(t, p), stitchLayerIndex(applied), p.NewCells)
	fake := ws
	fake.SourceMap.Tilesets = make([]project.MapTileset, 31)
	if ok, _ := stitchCapacity(fake, packedCells{unique: 4097}, 4097, p.Bounds); ok {
		t.Fatal("tileset capacity accepted")
	}
	fake = ws
	fake.SourceMap.Layers = make([]project.MapLayer, 32)
	if ok, _ := stitchCapacity(fake, packedCells{unique: 1}, 1, p.Bounds); ok {
		t.Fatal("layer capacity accepted")
	}
	fake.SourceMap.Layers[0] = project.MapLayer{ID: stitchLayerID, Type: project.MapDecoration, Opacity: 1, Visible: true}
	if ok, msg := stitchCapacity(fake, packedCells{unique: 1}, 1, p.Bounds); !ok {
		t.Fatal("dedicated layer not reusable:", msg)
	}
	fake.SourceMap.Width = 1024
	if ok, _ := stitchCapacity(fake, packedCells{unique: 1}, 1, StitchRect{-16, 0, 1025 * 16, 16}); ok {
		t.Fatal("map edge capacity accepted")
	}
}

func TestMapStitchValidationAndConcurrentRevision(t *testing.T) {
	store, m := stitchTestMap(t, 4, 4, 16)
	badSource := m
	badSource.Name = "not saved"
	if _, err := CreateMapStitch(store, badSource, stitchDataURL(encodePNG(t, 64, 64, color.NRGBA{A: 255})), 4, 10, 10); !apperr.Is(err, "MAP_STITCH_STALE") {
		t.Fatal("unsaved source accepted", err)
	}
	for _, overlap := range []float64{math.NaN(), math.Inf(1), -1, 51} {
		if _, err := CreateMapStitch(store, m, "not a PNG", 4, overlap, 0); err == nil {
			t.Fatal("invalid overlap accepted")
		}
	}
	if _, err := CreateMapStitch(store, m, stitchDataURL(encodePNG(t, 16, 16, color.NRGBA{A: 255})), 4, 10, 10); err == nil {
		t.Fatal("wrong center dimensions accepted")
	}
	if _, _, err := decodeStitchPNG("data:image/png;base64,"+string(bytes.Repeat([]byte{'A'}, ((maxStitchUploadBytes+2)/3)*4+256)), 0, 0); err == nil {
		t.Fatal("oversized encoded data accepted")
	}
	ws := stitchTestCreate(t, store, m, 4, 10)
	if _, err := CreateMapStitch(store, m, stitchDataURL(encodePNG(t, 64, 64, color.NRGBA{A: 255})), 4, 10, 10); !apperr.Is(err, "MAP_STITCH_EXISTS") {
		t.Fatal("active workspace overwritten")
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision, MapStitchUpdate{Action: "feather", BlockID: ws.Blocks[0].ID})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success, stale := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if apperr.Is(err, "MAP_STITCH_REVISION") {
			stale++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatalf("concurrent revision success=%d stale=%d", success, stale)
	}
	if _, err := GetMapStitch(store, "../../outside"); err == nil {
		t.Fatal("path ID accepted")
	}
}

func TestMapStitchCapacityPreflightAndDedicatedLayerReuse(t *testing.T) {
	for _, mode := range []string{"sets", "layers", "reuse"} {
		t.Run(mode, func(t *testing.T) {
			store, m := stitchTestMap(t, 4, 4, 16)
			if mode == "sets" {
				for len(m.Tilesets) < 32 {
					set := m.Tilesets[0]
					set.ID = project.NewID()
					m.Tilesets = append(m.Tilesets, set)
				}
			} else {
				for len(m.Layers) < 32 {
					m.Layers = append(m.Layers, project.MapLayer{ID: project.NewID(), Name: "Extra", Type: project.MapGround, Visible: true, Opacity: 1})
				}
				if mode == "reuse" {
					m.Layers[0] = project.MapLayer{ID: stitchLayerID, Name: "地图拼接", Type: project.MapDecoration, Visible: true, Opacity: 1, Tiles: m.Layers[0].Tiles}
				}
			}
			var err error
			m, err = store.SaveMap(m)
			if err != nil {
				t.Fatal(err)
			}
			ws := stitchTestCreate(t, store, m, 4, 25)
			b := ws.Blocks[0]
			ws = stitchTestUploadConfirm(t, store, ws, b, solidImage(b.Width, b.Height, color.NRGBA{B: 200, A: 255}))
			preview, err := PreviewMapStitch(store, m.ID, ws.ID, ws.Revision, "")
			if err != nil {
				t.Fatal(err)
			}
			assetsBefore, _ := store.ListAssets()
			adopted, err := ApplyMapStitch(store, m.ID, ws.ID, ws.Revision)
			if mode == "reuse" {
				if err != nil || !preview.CanApply || len(adopted.Layers) != 32 || adopted.Layers[0].ID != stitchLayerID {
					t.Fatalf("reuse: layers=%d preview=%v err=%v", len(adopted.Layers), preview.CanApply, err)
				}
				got, err := GetMapStitch(store, m.ID)
				if err != nil || !got.Applied || got.SourceMap.Width != m.Width || got.SourceMap.Height != m.Height || !reflect.DeepEqual(got.SourceMap, m) {
					t.Fatal("apply mutated original workspace source snapshot")
				}
			} else {
				if preview.CanApply || preview.Warning == "" || err == nil {
					t.Fatalf("capacity preflight differs from Apply: %+v %v", preview, err)
				}
				after, _ := store.LoadMap(m.ID)
				if !reflect.DeepEqual(after, m) {
					t.Fatal("capacity error changed source map")
				}
				assetsAfter, _ := store.ListAssets()
				if len(assetsBefore) != len(assetsAfter) {
					t.Fatal("capacity error published assets")
				}
			}
		})
	}
}

func TestMapStitchAtlasByteChangeRejectsApply(t *testing.T) {
	store, m := stitchTestMap(t, 4, 4, 16)
	ws := stitchTestCreate(t, store, m, 4, 25)
	b := ws.Blocks[0]
	ws = stitchTestUploadConfirm(t, store, ws, b, stitchTestPattern(b.Width, b.Height))
	if _, err := SaveVersion(store, m.Tilesets[0].AssetID, encodePNG(t, 16, 16, color.NRGBA{R: 1, A: 255})); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyMapStitch(store, m.ID, ws.ID, ws.Revision); !apperr.Is(err, "MAP_STITCH_STALE") {
		t.Fatalf("changed atlas bytes accepted: %v", err)
	}
}

func TestMapStitchLayoutBudgetAndLayerOrdering(t *testing.T) {
	store, m := stitchTestMap(t, 4, 4, 16)
	ws := stitchTestCreate(t, store, m, 4, 25)
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "layout", Split: 12, OverlapX: 0, OverlapY: 0})
	if len(ws.Blocks) != 12 || ws.OverlapX != 0 || ws.OverlapY != 0 {
		t.Fatal("empty layout did not update split or zero overlaps")
	}
	empty := ws
	empty.Blocks = nil
	if err := expandStitchBlocks(&empty, "center"); err != nil || len(empty.Blocks) != 12 {
		t.Fatal("center special expansion failed", err)
	}
	fake := ws
	fake.Blocks = append([]MapStitchBlock(nil), ws.Blocks...)
	fake.Blocks[0].X = -maxStitchSide - 16
	if err := validateWorkspace(&fake); err == nil {
		t.Fatal("oversized block coordinate accepted")
	}
	if stitchSizeOK(4096, 4097) || stitchSizeOK(8193, 1) || stitchSizeOK(0, 64) {
		t.Fatal("composition size budget not enforced")
	}
	ws = stitchTestUpdate(t, store, ws, MapStitchUpdate{Action: "upload", BlockID: ws.Blocks[0].ID, ImageDataURL: stitchDataURL(encodePNG(t, ws.Blocks[0].Width, ws.Blocks[0].Height, color.NRGBA{A: 255}))})
	if _, err := UpdateMapStitch(store, m.ID, ws.ID, ws.Revision, MapStitchUpdate{Action: "layout", Split: 4}); !apperr.Is(err, "MAP_STITCH_LAYOUT") {
		t.Fatal("layout erased a staged candidate")
	}
	// A prior stitch layer moved above objects cannot be reused for new terrain.
	m.Layers = []project.MapLayer{{ID: "objects", Type: project.MapLayerObject}, {ID: stitchLayerID, Type: project.MapDecoration, Visible: true, Opacity: 1}}
	if stitchLayerIndex(m) >= 0 {
		t.Fatal("stitch layer above objects reused")
	}
}

// Native PNG round trips include transparency and non-NRGBA decoder results.
func TestMapStitchPNGDecodeConfigBeforeFullDecode(t *testing.T) {
	img := solidImage(16, 16, color.NRGBA{R: 2, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	if _, err := decodeStitchPNGBytes(raw[:len(raw)-8], 16, 16); err == nil {
		t.Fatal("truncated PNG accepted")
	}
	if _, err := decodeStitchPNGBytes(raw, 32, 16); err == nil {
		t.Fatal("dimension mismatch accepted")
	}
}
