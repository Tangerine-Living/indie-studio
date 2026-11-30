package imageproc

import (
	"image/color"
	"testing"
)

func rgbDistance(a, b color.NRGBA) int {
	return absInt(int(a.R)-int(b.R)) + absInt(int(a.G)-int(b.G)) + absInt(int(a.B)-int(b.B))
}

func TestRefinePaletteSnapsToClusterMeans(t *testing.T) {
	darkA := color.NRGBA{R: 10, G: 10, B: 10, A: 255}
	darkB := color.NRGBA{R: 20, G: 20, B: 22, A: 255}
	brightA := color.NRGBA{R: 200, G: 30, B: 40, A: 255}
	brightB := color.NRGBA{R: 210, G: 34, B: 44, A: 255}
	all := []colorCount{
		{c: darkA, lab: toOKLab(darkA), n: 1},
		{c: darkB, lab: toOKLab(darkB), n: 3},
		{c: brightA, lab: toOKLab(brightA), n: 2},
		{c: brightB, lab: toOKLab(brightB), n: 2},
	}
	// 初始槽位故意偏离簇心，模拟中位切分切歪了的盒子。
	refined := refinePalette(all, []color.NRGBA{
		{R: 5, G: 5, B: 5, A: 255},
		{R: 190, G: 25, B: 30, A: 255},
	})
	if len(refined) != 2 {
		t.Fatalf("palette = %v, want two entries", refined)
	}
	// 暗簇里 darkB 的权重大，槽位必须被拉向它。
	if rgbDistance(refined[0], darkB) >= rgbDistance(refined[0], darkA) {
		t.Fatalf("dark centroid = %v, want closer to the heavier colour %v", refined[0], darkB)
	}
	// 亮簇是等权平均，槽位应落在两者之间。
	want := color.NRGBA{
		R: uint8((int(brightA.R) + int(brightB.R)) / 2),
		G: uint8((int(brightA.G) + int(brightB.G)) / 2),
		B: uint8((int(brightA.B) + int(brightB.B)) / 2),
	}
	if rgbDistance(refined[1], want) > 4 {
		t.Fatalf("bright centroid = %v, want near %v", refined[1], want)
	}
}

func TestRefinePaletteIsDeterministic(t *testing.T) {
	first := newImage(16, 16, color.NRGBA{R: 40, G: 80, B: 120, A: 255})
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			set(first, x, y, color.NRGBA{R: uint8(20 + x*10), G: uint8(30 + y*8), B: 90, A: 255})
		}
	}
	counts := map[uint32]*colorCount{}
	for each := 0; each < 2; each++ {
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				c := first.NRGBAAt(x, y)
				key := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
				if entry, ok := counts[key]; ok {
					entry.n++
					continue
				}
				counts[key] = &colorCount{c: color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255}, lab: toOKLab(c), n: 1}
			}
		}
	}
	a := buildPalette(counts, 4)
	b := buildPalette(counts, 4)
	if len(a) != len(b) || len(a) == 0 {
		t.Fatalf("palette sizes differ: %v vs %v", a, b)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("palette is not deterministic: %v vs %v", a, b)
		}
	}
}
