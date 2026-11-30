package generate

import (
	"image"
	"image/color"
	"testing"
)

func TestFitForEditCentersContentOnSquareCanvas(t *testing.T) {
	small := fitForEdit(32, 16)
	if small.canvas != editCanvasSize {
		t.Fatalf("canvas = %d, want %d", small.canvas, editCanvasSize)
	}
	if small.contentW != editCanvasSize || small.contentH != editCanvasSize/2 {
		t.Fatalf("content = %dx%d, want %dx%d", small.contentW, small.contentH, editCanvasSize, editCanvasSize/2)
	}
	if small.offsetX != 0 || small.offsetY != editCanvasSize/4 {
		t.Fatalf("offset = %d,%d", small.offsetX, small.offsetY)
	}

	wide := fitForEdit(1024, 768)
	if wide.contentH != 768 || wide.offsetY != 128 {
		t.Fatalf("wide fit = %+v", wide)
	}
}

func TestPlaceOnCanvasAndCropBackRoundTrip(t *testing.T) {
	red := color.NRGBA{R: 255, A: 255}
	blue := color.NRGBA{B: 255, A: 255}
	src := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 32; x++ {
			c := red
			if x >= 16 {
				c = blue
			}
			src.SetNRGBA(x, y, c)
		}
	}

	fit := fitForEdit(32, 16)
	canvas := fit.placeOnCanvas(src)
	if canvas.Bounds().Dx() != editCanvasSize || canvas.Bounds().Dy() != editCanvasSize {
		t.Fatalf("canvas size = %v", canvas.Bounds())
	}
	back := fit.cropBack(canvas)
	if back.Bounds().Dx() != 32 || back.Bounds().Dy() != 16 {
		t.Fatalf("round trip size = %v", back.Bounds())
	}
	if back.NRGBAAt(0, 0) != red || back.NRGBAAt(31, 15) != blue {
		t.Fatalf("round trip lost colors: %v / %v", back.NRGBAAt(0, 0), back.NRGBAAt(31, 15))
	}
}

func TestPlaceMaskOnCanvasLeavesPaddingUnpainted(t *testing.T) {
	fit := fitForEdit(1024, 512)
	strength := image.NewNRGBA(image.Rect(0, 0, 1024, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 1024; x++ {
			strength.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	canvas := fit.placeMaskOnCanvas(strength)
	// 顶部留白不在内容区，必须保持“不重绘”。
	if got := canvas.NRGBAAt(10, 10); got.R != 0 {
		t.Fatalf("padding painted: %v", got)
	}
	// 内容区的像素保持原强度。
	if got := canvas.NRGBAAt(10, fit.offsetY+10); got.R != 255 {
		t.Fatalf("content mask = %v, want 255", got)
	}
}
