package imageproc

import (
	"image"
	"image/color"
	"testing"
)

// nativeSprite 是一个手工制作的小精灵：在透明背景上有不透明本体、
// 阴影以及描边。
func nativeSprite(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	body := color.NRGBA{R: 0x3f, G: 0x8f, B: 0xd0, A: 0xff}
	shade := color.NRGBA{R: 0x27, G: 0x5c, B: 0x8c, A: 0xff}
	outline := color.NRGBA{R: 0x1a, G: 0x22, B: 0x2c, A: 0xff}
	for y := 3; y < size-3; y++ {
		for x := 3; x < size-3; x++ {
			c := body
			if x > size/2 || y > size/2 {
				c = shade
			}
			if x == 3 || y == 3 || x == size-4 || y == size-4 {
				c = outline
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// upscaleNearest 将每个图案像素扩展为源像素的一个方块。
func upscaleNearest(src *image.NRGBA, factor int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w*factor, h*factor))
	for y := 0; y < h*factor; y++ {
		for x := 0; x < w*factor; x++ {
			dst.SetNRGBA(x, y, src.NRGBAAt(x/factor, y/factor))
		}
	}
	return dst
}

func TestDetectGridFindsIntegerBlocks(t *testing.T) {
	native := nativeSprite(16)
	scaled := upscaleNearest(native, 4)

	grid := DetectGrid(scaled)
	if grid.Scale != 4 {
		t.Fatalf("scale = %d, want 4 (grid %+v)", grid.Scale, grid)
	}
	if grid.OffsetX != 0 || grid.OffsetY != 0 {
		t.Fatalf("offset = %d,%d, want 0,0", grid.OffsetX, grid.OffsetY)
	}
	if grid.Confidence < 0.9 {
		t.Fatalf("confidence = %.3f, want >= 0.9", grid.Confidence)
	}
}

func TestDetectGridFindsPhaseOffset(t *testing.T) {
	native := nativeSprite(14)
	scaled := upscaleNearest(native, 4)
	// 将图案粘贴进去两个源像素，使每个单元格边界都落在 2 mod 4 上。
	canvas := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < scaled.Bounds().Dy(); y++ {
		for x := 0; x < scaled.Bounds().Dx(); x++ {
			canvas.SetNRGBA(x+2, y+2, scaled.NRGBAAt(x, y))
		}
	}

	grid := DetectGrid(canvas)
	if grid.Scale != 4 {
		t.Fatalf("scale = %d, want 4 (grid %+v)", grid.Scale, grid)
	}
	if grid.OffsetX != 2 || grid.OffsetY != 2 {
		t.Fatalf("offset = %d,%d, want 2,2", grid.OffsetX, grid.OffsetY)
	}
}

func TestDetectGridLeavesNativeArtAlone(t *testing.T) {
	native := nativeSprite(32)
	// 平滑渐变没有重复的单元格结构。
	soft := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			soft.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 3), G: uint8(y * 3), B: 0x40, A: 255})
		}
	}
	if grid := DetectGrid(soft); grid.Scale != 1 {
		t.Fatalf("gradient detected as grid %+v, want native", grid)
	}
	if grid := DetectGrid(native); grid.Scale != 1 {
		t.Fatalf("native art detected as grid %+v, want native", grid)
	}
}

// blur 像 AI 渲染那样柔化每条边缘，但不移动它。
func blur(src *image.NRGBA) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b, a, n int
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					c := src.NRGBAAt(nx, ny)
					ar := int(c.A)
					r += int(c.R) * ar
					g += int(c.G) * ar
					b += int(c.B) * ar
					a += ar
					n++
				}
			}
			if n == 0 || a == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / a), G: uint8(g / a), B: uint8(b / a), A: uint8(a / n),
			})
		}
	}
	return dst
}

func TestDetectGridSurvivesAntiAliasedEdges(t *testing.T) {
	soft := blur(upscaleNearest(nativeSprite(16), 4))
	grid := DetectGrid(soft)
	if grid.Scale != 4 {
		t.Fatalf("scale = %d, want 4 for a blurred 4x render (%+v)", grid.Scale, grid)
	}
}

func TestDetectGridToleratesStrayDetail(t *testing.T) {
	soft := blur(upscaleNearest(nativeSprite(16), 4))
	// 一根不在网格上的细线：只要有一个越界边缘，逐对整除的旧判据就会否掉
	// 整幅图的网格；中位偏差应当容忍它。
	red := color.NRGBA{R: 0xf0, G: 0x20, B: 0x20, A: 0xff}
	for y := 0; y < soft.Bounds().Dy(); y++ {
		soft.SetNRGBA(13, y, red)
	}

	grid := DetectGrid(soft)
	if grid.Scale != 4 {
		t.Fatalf("scale = %d, want 4 despite the stray line (%+v)", grid.Scale, grid)
	}
}

// TestResampleGridRecoversSoftEdges 验证中心中位采样能穿过抗锯齿。
// 整格平均会把边缘的过渡色混进图案像素（实测最大偏差 26），
// 而中心中位数能还原原生颜色。
func TestResampleGridRecoversSoftEdges(t *testing.T) {
	native := nativeSprite(16)
	soft := blur(upscaleNearest(native, 4))
	grid := DetectGrid(soft)
	if grid.Scale != 4 {
		t.Fatalf("grid = %+v, want scale 4", grid)
	}
	rebuilt := ResampleGrid(soft, grid)
	if rebuilt.Bounds() != native.Bounds() {
		t.Fatalf("size = %v, want %v", rebuilt.Bounds(), native.Bounds())
	}
	for y := 0; y < native.Bounds().Dy(); y++ {
		for x := 0; x < native.Bounds().Dx(); x++ {
			want := native.NRGBAAt(x, y)
			got := rebuilt.NRGBAAt(x, y)
			if want.A == 0 {
				if got.A >= 128 {
					t.Fatalf("cell %d,%d should stay transparent, got %v", x, y, got)
				}
				continue
			}
			if got.A < 128 {
				t.Fatalf("cell %d,%d lost its coverage: %v", x, y, got)
			}
			if absInt(int(got.R)-int(want.R)) > 4 ||
				absInt(int(got.G)-int(want.G)) > 4 ||
				absInt(int(got.B)-int(want.B)) > 4 {
				t.Fatalf("cell %d,%d = %v, want within 4 of %v", x, y, got, want)
			}
		}
	}
}

func TestResampleGridRecoversNativeArt(t *testing.T) {
	native := nativeSprite(16)
	grid := DetectGrid(upscaleNearest(native, 4))
	rebuilt := ResampleGrid(upscaleNearest(native, 4), grid)

	if rebuilt.Bounds() != native.Bounds() {
		t.Fatalf("size = %v, want %v", rebuilt.Bounds(), native.Bounds())
	}
	for y := 0; y < native.Bounds().Dy(); y++ {
		for x := 0; x < native.Bounds().Dx(); x++ {
			want := native.NRGBAAt(x, y)
			got := rebuilt.NRGBAAt(x, y)
			if want.A == 0 {
				if got.A != 0 {
					t.Fatalf("pixel %d,%d should stay transparent, got %v", x, y, got)
				}
				continue
			}
			if got.A != 255 {
				t.Fatalf("pixel %d,%d alpha = %d, want 255", x, y, got.A)
			}
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, got, want)
			}
		}
	}
}

func TestProcessRebuildsGridAndBinarisesAlpha(t *testing.T) {
	native := nativeSprite(16)
	scaled := upscaleNearest(native, 4)
	result := Process(scaled, Options{
		Grid:      &GridRequest{Mode: "auto"},
		MaxColors: 16,
	})

	if result.Grid.Scale != 4 {
		t.Fatalf("result grid = %+v, want scale 4", result.Grid)
	}
	if result.Width != 16 || result.Height != 16 {
		t.Fatalf("size = %dx%d, want 16x16", result.Width, result.Height)
	}
	if result.Stats.SemiAlpha != 0 {
		t.Fatalf("semiAlpha = %d, want 0", result.Stats.SemiAlpha)
	}
	if result.Stats.Colors > 16 {
		t.Fatalf("colors = %d, want <= 16", result.Stats.Colors)
	}
	if result.SourceStats.Colors < result.Stats.Colors {
		t.Fatalf("source colors %d cannot be fewer than result colors %d",
			result.SourceStats.Colors, result.Stats.Colors)
	}
	if result.SourceStats.Width != 64 {
		t.Fatalf("source width = %d, want the untouched 64px input", result.SourceStats.Width)
	}
}

func TestAnalyzeStatsCountsDeadBlackAndAlpha(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(0, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 128})
	img.SetNRGBA(2, 0, color.NRGBA{R: 0x40, G: 0x40, B: 0x40, A: 200})
	img.SetNRGBA(3, 0, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 255})

	stats := AnalyzeStats(img)
	if stats.SemiAlpha != 2 {
		t.Fatalf("semiAlpha = %d, want 2", stats.SemiAlpha)
	}
	if stats.Opaque != 4 {
		t.Fatalf("opaque = %d, want 4", stats.Opaque)
	}
	if stats.DeadBlackPct != 50 {
		t.Fatalf("deadBlack = %.1f%%, want 50%%", stats.DeadBlackPct)
	}
}

func TestCheckBackdropsSeesInvisibleOutline(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	dark := color.NRGBA{R: 0x12, G: 0x1c, B: 0x24, A: 255}
	bright := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 255}
	for y := 2; y < 6; y++ {
		for x := 2; x < 6; x++ {
			img.SetNRGBA(x, y, bright)
			if x == 2 || y == 2 || x == 5 || y == 5 {
				img.SetNRGBA(x, y, dark)
			}
		}
	}
	check := CheckBackdrops(img)
	if check.LightShare < 0.9 {
		t.Fatalf("light share = %.2f, want ~1", check.LightShare)
	}
	if check.DarkShare > 0.1 {
		t.Fatalf("dark share = %.2f, a near-black outline must vanish on the dark backdrop", check.DarkShare)
	}
}
