package imageproc

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"testing"
)

func TestDespecklePreservesEightConnectedPairs(t *testing.T) {
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			t.Run(fmt.Sprintf("neighbor_%d_%d", dx, dy), func(t *testing.T) {
				src := image.NewNRGBA(image.Rect(0, 0, 3, 3))
				src.SetNRGBA(1, 1, red)
				src.SetNRGBA(1+dx, 1+dy, blue)
				before := append([]byte(nil), src.Pix...)
				got := despeckle(src)
				if !bytes.Equal(got.Pix, before) {
					t.Fatal("cleanup changed an eight-connected pair, including its edge endpoint")
				}
				if !bytes.Equal(src.Pix, before) {
					t.Fatal("cleanup mutated its input")
				}
			})
		}
	}
}

func TestDespeckleRemovesOnlyIsolatedPixels(t *testing.T) {
	cases := []struct {
		name string
		rows []string
		want []string
	}{
		{"empty", nil, nil},
		{"transparent", []string{"...", "..."}, []string{"...", "..."}},
		{"single", []string{"#"}, []string{"."}},
		{"row", []string{"##..#"}, []string{"##..."}},
		{"column", []string{"#", "#", ".", ".", "#"}, []string{"#", "#", ".", ".", "."}},
		{"diagonal_down", []string{"#....", ".#...", "..#..", "...#.", "....#"}, []string{"#....", ".#...", "..#..", "...#.", "....#"}},
		{"diagonal_up", []string{"....#", "...#.", "..#..", ".#...", "#...."}, []string{"....#", "...#.", "..#..", ".#...", "#...."}},
		{"line_and_noise", []string{"#.....#", ".#.....", "..#....", "...#...", "....#..", ".......", "#.....#"}, []string{"#......", ".#.....", "..#....", "...#...", "....#..", ".......", "......."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := 0
			if len(tc.rows) > 0 {
				w = len(tc.rows[0])
			}
			src := image.NewNRGBA(image.Rect(0, 0, w, len(tc.rows)))
			for y, row := range tc.rows {
				for x, pixel := range row {
					if pixel == '#' {
						src.SetNRGBA(x, y, green)
					} else {
						// Hidden RGB must not make a transparent neighbor count.
						src.SetNRGBA(x, y, color.NRGBA{R: 255})
					}
				}
			}
			before := append([]byte(nil), src.Pix...)
			got := despeckle(src)
			if got.Bounds() != src.Bounds() {
				t.Fatalf("bounds changed: %v -> %v", src.Bounds(), got.Bounds())
			}
			for y, row := range tc.want {
				for x, pixel := range row {
					if opaque := got.NRGBAAt(x, y).A > 0; opaque != (pixel == '#') {
						t.Errorf("pixel (%d,%d): opaque=%v, want %c", x, y, opaque, pixel)
					}
				}
			}
			if !bytes.Equal(src.Pix, before) {
				t.Fatal("cleanup mutated its input")
			}
		})
	}
}

func TestProcessCleanupPreservesDiagonalBeforeOutline(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 9, 9))
	for i := 1; i < 8; i++ {
		src.SetNRGBA(i, i, green)
		src.SetNRGBA(8-i, i, green)
	}
	for _, outline := range []bool{false, true} {
		t.Run(fmt.Sprintf("outline_%v", outline), func(t *testing.T) {
			opts := Options{Width: 9, Height: 9, Colors: []string{"#28c850"}, Outline: outline}
			control := Process(src, opts)
			opts.Cleanup = true
			got := Process(src, opts)
			if !bytes.Equal(got.Image.Pix, control.Image.Pix) {
				t.Fatal("cleanup changed connected diagonal lines or their outline")
			}
			if !bytes.Equal(got.Image.Pix, Process(src, opts).Image.Pix) {
				t.Fatal("cleanup is not deterministic")
			}
		})
	}
}

func TestProcessCleanupUsesThresholdedAlpha(t *testing.T) {
	for _, alpha := range []uint8{0, 127, 128, 255} {
		t.Run(fmt.Sprintf("alpha_%d", alpha), func(t *testing.T) {
			src := image.NewNRGBA(image.Rect(0, 0, 3, 3))
			src.SetNRGBA(1, 1, green)
			neighbor := green
			neighbor.A = alpha
			src.SetNRGBA(2, 2, neighbor)
			got := Process(src, Options{Width: 3, Height: 3, AlphaThreshold: 128, Colors: []string{"#28c850"}, Cleanup: true})
			for _, p := range []image.Point{{X: 1, Y: 1}, {X: 2, Y: 2}} {
				if opaque := got.Image.NRGBAAt(p.X, p.Y).A > 0; opaque != (alpha >= 128) {
					t.Errorf("pixel %v: opaque=%v, want %v", p, opaque, alpha >= 128)
				}
			}
		})
	}
}
