package imageproc

import (
	"image"
	"image/color"
	"testing"
)

func TestRemoveBorderBackgroundKeepsEnclosedColors(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 0x20, G: 0x20, B: 0x20, A: 0xff})
		}
	}
	img.SetNRGBA(4, 4, color.NRGBA{R: 0xd0, G: 0x40, B: 0x30, A: 0xff})
	img.SetNRGBA(5, 4, color.NRGBA{R: 0x30, G: 0x80, B: 0xd0, A: 0xff})

	out := RemoveBorderBackground(img, 0)
	if _, _, _, a := out.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("border alpha = %d", a)
	}
	if c := out.NRGBAAt(4, 4); c.R != 0xd0 || c.A != 0xff {
		t.Fatalf("center pixel = %+v", c)
	}
	if c := out.NRGBAAt(5, 4); c.B != 0xd0 || c.A != 0xff {
		t.Fatalf("second pixel = %+v", c)
	}
}

func TestBorderBackgroundIgnoresTransparentCorners(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 6, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 6; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 0xf2, G: 0xb8, B: 0x4b, A: 0xff})
		}
	}
	img.SetNRGBA(0, 0, color.NRGBA{})
	base, ok := BorderBackground(img)
	if !ok || base.R != 0xf2 {
		t.Fatalf("border colour = %+v, ok=%v", base, ok)
	}
}
