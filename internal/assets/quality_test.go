package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"pixelbench/internal/imageproc"
	"pixelbench/internal/project"
)

func encodeImage(t *testing.T, img *image.NRGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// testSprite 绘制一个小精灵，其美术像素为 factor×factor 的方块。
func testSprite(size, factor int) *image.NRGBA {
	native := image.NewNRGBA(image.Rect(0, 0, size, size))
	body := color.NRGBA{R: 0x3f, G: 0x8f, B: 0xd0, A: 0xff}
	shade := color.NRGBA{R: 0x27, G: 0x5c, B: 0x8c, A: 0xff}
	outline := color.NRGBA{R: 0x4a, G: 0x54, B: 0x60, A: 0xff}
	for y := 1; y < size-1; y++ {
		for x := 1; x < size-1; x++ {
			c := body
			if x > size/2 || y > size/2 {
				c = shade
			}
			if x == 1 || y == 1 || x == size-2 || y == size-2 {
				c = outline
			}
			native.SetNRGBA(x, y, c)
		}
	}
	if factor <= 1 {
		return native
	}
	scaled := image.NewNRGBA(image.Rect(0, 0, size*factor, size*factor))
	for y := 0; y < size*factor; y++ {
		for x := 0; x < size*factor; x++ {
			scaled.SetNRGBA(x, y, native.NRGBAAt(x/factor, y/factor))
		}
	}
	return scaled
}

func TestInspectAssetReportsGridAndCleanPass(t *testing.T) {
	store := newProject(t)
	asset := seededAsset(t, store)
	if _, err := SaveVersion(store, asset.ID, encodeImage(t, testSprite(16, 1))); err != nil {
		t.Fatalf("save version: %v", err)
	}

	quality, err := InspectAsset(store, asset.ID)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if quality.Grid.Scale != 1 {
		t.Errorf("grid scale = %d, native art must not be redetected", quality.Grid.Scale)
	}
	if quality.Stats.Colors == 0 || quality.Stats.SemiAlpha != 0 {
		t.Errorf("stats = %+v", quality.Stats)
	}
	if !quality.Clean() {
		t.Errorf("issues = %v, want a clean pass", quality.Issues)
	}
}

func TestInspectAssetFlagsStickerProblems(t *testing.T) {
	store := newProject(t)
	asset := seededAsset(t, store)
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 16), G: uint8(y * 16), B: 0x40, A: 255})
		}
	}
	// 半透明的死黑边缘：两个标记都应触发。
	img.SetNRGBA(0, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 100})
	img.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
	if _, err := SaveVersion(store, asset.ID, encodeImage(t, img)); err != nil {
		t.Fatalf("save version: %v", err)
	}

	quality, err := InspectAsset(store, asset.ID)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if quality.Stats.SemiAlpha != 1 {
		t.Errorf("semiAlpha = %d, want 1", quality.Stats.SemiAlpha)
	}
	joined := strings.Join(quality.Issues, "\n")
	if !strings.Contains(joined, "半透明") {
		t.Errorf("issues = %v, want the translucent fringe reported", quality.Issues)
	}
	if !strings.Contains(joined, "色数") {
		t.Errorf("issues = %v, want the colour count reported", quality.Issues)
	}
}

func TestSavePostProcessedVersionRecordsGrid(t *testing.T) {
	store := newProject(t)
	asset := seededAsset(t, store)
	// 当前版本是 4× 放大图，因此重建结果必须落在 16×16。
	if _, err := SaveVersion(store, asset.ID, encodeImage(t, testSprite(16, 4))); err != nil {
		t.Fatalf("save version: %v", err)
	}

	saved, result, err := SaveProcessedAsset(store, asset.ID, imageproc.Options{
		Grid:      &imageproc.GridRequest{Mode: "auto"},
		MaxColors: 16,
	})
	if err != nil {
		t.Fatalf("save post-processed: %v", err)
	}
	if result.Grid.Scale != 4 {
		t.Fatalf("grid scale = %d, want 4", result.Grid.Scale)
	}
	if saved.Dimensions != (project.Dimensions{W: 16, H: 16}) {
		t.Fatalf("dimensions = %+v, want 16x16", saved.Dimensions)
	}
	if result.Stats.SemiAlpha != 0 {
		t.Errorf("semiAlpha = %d, want 0", result.Stats.SemiAlpha)
	}
}
