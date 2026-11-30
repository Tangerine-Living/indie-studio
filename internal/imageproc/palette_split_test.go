package imageproc

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestSplitBoxWeightedMedianEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name     string
		weights  []int
		wantLeft int
	}{
		{"dominant first", []int{1000, 1, 1, 1}, 1},
		{"dominant last", []int{1, 1, 1, 1000}, 3},
		{"interior median", []int{1, 5, 3, 1}, 2},
		{"two equal colors", []int{1, 1}, 1},
		{"two dominant first", []int{1000, 1}, 1},
		{"two dominant last", []int{1, 1000}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := make([]colorCount, len(tc.weights))
			want := map[color.NRGBA]int{}
			for i, n := range tc.weights {
				v := uint8(10 + i*60)
				c := color.NRGBA{R: v, G: v, B: v, A: 255}
				entries[len(entries)-1-i] = colorCount{c: c, lab: toOKLab(c), n: n}
				want[c] = n
			}
			left, right := splitBox(entries)
			if len(left) != tc.wantLeft || len(right) != len(entries)-tc.wantLeft {
				t.Fatalf("partitions = %d/%d, want %d/%d", len(left), len(right), tc.wantLeft, len(entries)-tc.wantLeft)
			}
			seen := map[color.NRGBA]int{}
			for _, partition := range [][]colorCount{left, right} {
				for _, entry := range partition {
					if _, exists := seen[entry.c]; exists {
						t.Fatalf("color duplicated: %v", entry.c)
					}
					seen[entry.c] = entry.n
				}
			}
			if len(seen) != len(want) {
				t.Fatalf("lost colors: %v", seen)
			}
			for c, n := range want {
				if seen[c] != n {
					t.Fatalf("weight of %v = %d, want %d", c, seen[c], n)
				}
			}
			// Returned partitions must not alias the input or each other.
			saved := entries[0]
			left[0].n = -1
			if entries[0] != saved {
				t.Fatal("left partition aliases input")
			}
			saved = entries[len(left)]
			right[0].n = -1
			if entries[len(left)] != saved {
				t.Fatal("right partition aliases input")
			}
		})
	}
}

func TestSplitBoxUnsplittable(t *testing.T) {
	c := color.NRGBA{R: 40, G: 80, B: 120, A: 255}
	for _, entries := range [][]colorCount{nil, {{c: c, lab: toOKLab(c), n: 3}}, {{c: c, lab: toOKLab(c), n: 1}, {c: c, lab: toOKLab(c), n: 2}}} {
		left, right := splitBox(entries)
		if len(left) != 0 || len(right) != 0 {
			t.Fatalf("unsplittable box returned %v / %v", left, right)
		}
	}
}

func TestAutoPaletteRetainsAccentColorsOnDominantBackground(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 220, G: 220, B: 220, A: 255})
		}
	}
	for y := 8; y < 24; y++ {
		for x := 8; x < 24; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 30, G: 80, B: 220, A: 255})
		}
	}
	for y := 32; y < 44; y++ {
		for x := 32; x < 44; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 250, G: 200, B: 40, A: 255})
		}
	}
	// More distinct dark shades than the palette budget, each with tiny weight.
	for i := 0; i < 48; i++ {
		v := uint8(i + 1)
		src.SetNRGBA(i, 60, color.NRGBA{R: v, G: v, B: v, A: 255})
	}
	before := append([]byte(nil), src.Pix...)
	for _, limit := range []int{4, 16, 32} {
		result := Process(src, Options{MaxColors: limit, Dither: DitherNone})
		if len(result.Colors) > limit || AnalyzeStats(result.Image).Colors > limit {
			t.Fatalf("palette exceeds %d colors", limit)
		}
		blue, warm := false, false
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				c := result.Image.NRGBAAt(x, y)
				blue = blue || (c.B > 150 && c.R < 100 && c.B > c.G)
				warm = warm || (c.R > 200 && c.G > 120 && c.B < 120)
			}
		}
		if !blue || !warm {
			t.Fatalf("%d colors: missing accents blue=%v warm=%v palette=%v", limit, blue, warm, result.Colors)
		}
		again := Process(src, Options{MaxColors: limit, Dither: DitherNone})
		if !bytes.Equal(result.Image.Pix, again.Image.Pix) {
			t.Fatalf("%d colors: output is not deterministic", limit)
		}
	}
	if !bytes.Equal(src.Pix, before) {
		t.Fatal("Process mutated the source image")
	}
}
