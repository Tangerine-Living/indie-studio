// Package imageproc 将 AI 生成或导入的美术资源转换为干净、锁定调色板的
// 像素画。整个流程刻意保持显式且确定：裁剪、方框降采样、OKLab 量化（可
// 选抖动）、去斑点、1px 描边，以及瓦片接缝报告。此处没有任何地方依赖
// 实际时间或随机性。
package imageproc

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
)

// DitherMode 选择量化误差的扩散方式。
type DitherMode string

const (
	DitherNone  DitherMode = "none"
	DitherFloyd DitherMode = "floyd"
	DitherBayer DitherMode = "bayer"
	DitherNoise DitherMode = "noise"
)

// Options 是暴露给 UI 的后处理调节项。
type Options struct {
	// Width/Height 是目标像素尺寸。两者都设为 0 则保留（裁剪后的）源尺寸；
	// 只设置其中一个则保持宽高比。
	Width  int `json:"width"`
	Height int `json:"height"`
	// Trim 在缩放前裁剪透明边界。
	Trim bool `json:"trim"`
	// AlphaThreshold 将半透明拆分为完全不透明与完全透明。
	AlphaThreshold int `json:"alphaThreshold"`
	// MaxColors 在 Colors 为空时使用（自动提取调色板）。
	MaxColors int `json:"maxColors"`
	// Colors 是以 #rgb / #rrggbb 形式给出的显式调色板。
	Colors         []string   `json:"colors"`
	Dither         DitherMode `json:"dither"`
	DitherStrength float64    `json:"ditherStrength"`
	// Cleanup 去除抗锯齿留下的孤立不透明像素。
	Cleanup bool `json:"cleanup"`
	// Outline 在不透明像素周围添加 1px 的深色边框。
	Outline      bool   `json:"outline"`
	OutlineColor string `json:"outlineColor"`
	// CheckSeam 比较相对的两条边以检查瓦片拼接。
	CheckSeam bool `json:"checkSeam"`
	// Grid 在图案的原始像素网格上重建。设置后，它会取代盲目的降采样：
	// 单元格尺寸来自检测（或用户），Width/Height 仅在仍被设置时才会
	// 在之后应用。
	Grid *GridRequest `json:"grid,omitempty"`
}

// SeamReport 保存相对两条边的不匹配比例（0 = 无缝）。
type SeamReport struct {
	LeftRight float64 `json:"leftRight"`
	TopBottom float64 `json:"topBottom"`
}

// Result 是一张处理后的图像以及所用的调色板与接缝数据。
type Result struct {
	Image  *image.NRGBA
	Width  int
	Height int
	Colors []string
	Seam   SeamReport
	// Pad 是图案接触画布边缘时每侧新增的透明到描边的边距；枢轴也会按
	// 同样的量位移。
	Pad int `json:"pad"`
	// Options 是规范化后的请求，回显以便调用方持久化。
	Options Options
	// Grid 是实际使用的、检测得到或手动指定的单元格网格。
	Grid PixelGrid
	// Stats 描述量化后的图案本体（在绘制 1px 描边之前，否则描边会被
	// 计入死黑）。
	Stats PixelStats
	// SourceStats 描述未经处理的输入，
	// 即评审用来与结果对比的基线。
	SourceStats PixelStats
}

const maxTargetSize = 2048

func clampInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func (opts Options) normalized() Options {
	opts.Width = clampInt(opts.Width, 0, maxTargetSize)
	opts.Height = clampInt(opts.Height, 0, maxTargetSize)
	if opts.AlphaThreshold <= 0 {
		opts.AlphaThreshold = 128
	}
	opts.AlphaThreshold = clampInt(opts.AlphaThreshold, 1, 255)
	if opts.MaxColors <= 0 {
		opts.MaxColors = 16
	}
	opts.MaxColors = clampInt(opts.MaxColors, 2, 64)
	switch opts.Dither {
	case DitherFloyd, DitherBayer, DitherNoise:
	default:
		opts.Dither = DitherNone
	}
	if opts.Dither == DitherNone {
		opts.DitherStrength = 0
	} else if opts.DitherStrength <= 0 {
		opts.DitherStrength = 1
	}
	opts.DitherStrength = math.Min(1, math.Max(0.05, opts.DitherStrength))
	// OutlineColor 为空表示“调色板中最暗的颜色”，从而让结果保持在调色板
	// 之内。纯文本会被解析为显式颜色。
	opts.OutlineColor = strings.TrimSpace(opts.OutlineColor)
	if len(opts.Colors) > 256 {
		opts.Colors = opts.Colors[:256]
	}
	if opts.Grid != nil {
		grid := *opts.Grid
		if grid.Mode != "auto" && grid.Mode != "manual" {
			opts.Grid = nil
			return opts
		}
		grid.Scale = clampInt(grid.Scale, 1, 64)
		if grid.Scale <= 1 {
			grid.Scale = 1
			grid.OffsetX = 0
			grid.OffsetY = 0
		} else {
			grid.OffsetX = wrapOffset(grid.OffsetX, grid.Scale)
			grid.OffsetY = wrapOffset(grid.OffsetY, grid.Scale)
		}
		opts.Grid = &grid
	}
	return opts
}

// Process 运行完整流程，且从不修改源图像。
func Process(src image.Image, raw Options) Result {
	opts := raw.normalized()
	// 在降采样过程中保留原始 Alpha：覆盖率按方框取平均，
	// 只有量化才将其二值化。若先做二值化，就会在统计覆盖率
	// 之前截断 AI 生成的柔和边缘。
	img := toNRGBA(src)
	sourceStats := AnalyzeStats(img)
	if opts.Trim {
		img = trimTransparent(img, opts.AlphaThreshold)
	}
	// 网格重建先于任何目标尺寸：它恢复图案自身的像素单元格，而非把整幅图
	// 模糊成一个新的尺寸。
	grid := PixelGrid{Scale: 1, Confidence: 1}
	if opts.Grid != nil {
		grid = resolveGrid(*opts.Grid, img)
		if !grid.Native() {
			img = ResampleGrid(img, grid)
		}
	}
	img = resize(img, opts.Width, opts.Height)
	palette := paletteFor(img, opts)
	out := quantize(img, palette, opts)
	if opts.Cleanup {
		out = despeckle(out)
	}
	// 本体统计在描边之前测量，
	// 以免刻意添加的 1px 边框被报告为死黑。
	bodyStats := AnalyzeStats(out)
	var outlineColor color.NRGBA
	pad := 0
	if opts.Outline {
		outlineColor = resolveOutlineColor(opts, palette)
		out, pad = addOutline(out, outlineColor)
	}
	colors := hexList(palette)
	if opts.Outline && len(palette) > 0 {
		key := hexOf(outlineColor)
		if !containsHex(colors, key) {
			colors = append(colors, key)
		}
	}
	result := Result{
		Image:       out,
		Width:       out.Bounds().Dx(),
		Height:      out.Bounds().Dy(),
		Colors:      colors,
		Pad:         pad,
		Options:     opts,
		Grid:        grid,
		Stats:       bodyStats,
		SourceStats: sourceStats,
	}
	if opts.CheckSeam {
		result.Seam = seamReport(out)
	}
	return result
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// trimTransparent 裁剪到能够通过 Alpha 阈值的像素的包围盒。
// 全透明的图像会被原样返回，
// 以便仍然能生成一个尺寸。
func trimTransparent(src *image.NRGBA, threshold int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	pix := src.Pix
	stride := src.Stride
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		row := y * stride
		for x := 0; x < w; x++ {
			if int(pix[row+x*4+3]) < threshold {
				continue
			}
			if x < minX {
				minX = x
			}
			if y < minY {
				minY = y
			}
			if x > maxX {
				maxX = x
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < minX || maxY < minY {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, maxX-minX+1, maxY-minY+1))
	dstPix := dst.Pix
	dstW := dst.Bounds().Dx()
	dstStride := dst.Stride
	srcRow := minY * stride
	for y := 0; y < dst.Bounds().Dy(); y++ {
		srcOffset := srcRow + (minX * 4)
		dstOffset := y * dstStride
		copy(dstPix[dstOffset:dstOffset+dstW*4], pix[srcOffset:srcOffset+dstW*4])
		srcRow += stride
	}
	return dst
}

// resize 在缩小时做方框平均（抗锯齿的 Alpha 在量化时会重新收敛为硬边），
// 在放大小精灵时则采用最近邻。
func resize(src *image.NRGBA, wantW, wantH int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == 0 || sh == 0 {
		return src
	}
	if wantW <= 0 && wantH <= 0 {
		return src
	}
	if wantW <= 0 {
		wantW = int(math.Round(float64(sw) * float64(wantH) / float64(sh)))
	}
	if wantH <= 0 {
		wantH = int(math.Round(float64(sh) * float64(wantW) / float64(sw)))
	}
	wantW = clampInt(wantW, 1, maxTargetSize)
	wantH = clampInt(wantH, 1, maxTargetSize)
	if wantW == sw && wantH == sh {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, wantW, wantH))

	if wantW >= sw && wantH >= sh {
		// 最近邻放大：源保持相同的像素尺寸，因此每个目标行复制一个源行
		// （可能被重复多次）。
		srcPix := src.Pix
		srcStride := src.Stride
		dstPix := dst.Pix
		dstStride := dst.Stride
		for y := 0; y < wantH; y++ {
			sy := y * sh / wantH
			srcRow := sy * srcStride
			dstRow := y * dstStride
			for x := 0; x < wantW; x++ {
				sx := x * sw / wantW
				off := srcRow + sx*4
				dstPix[dstRow+x*4] = srcPix[off]
				dstPix[dstRow+x*4+1] = srcPix[off+1]
				dstPix[dstRow+x*4+2] = srcPix[off+2]
				dstPix[dstRow+x*4+3] = srcPix[off+3]
			}
		}
		return dst
	}

	clamp8 := func(v float64) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(math.Round(v))
	}
	for dy := 0; dy < wantH; dy++ {
		y0 := dy * sh / wantH
		y1 := (dy + 1) * sh / wantH
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := 0; dx < wantW; dx++ {
			x0 := dx * sw / wantW
			x1 := (dx + 1) * sw / wantW
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sumR, sumG, sumB, sumA float64
			count := 0
			for sy := y0; sy < y1 && sy < sh; sy++ {
				for sx := x0; sx < x1 && sx < sw; sx++ {
					c := src.NRGBAAt(sx, sy)
					a := float64(c.A)
					sumR += float64(c.R) * a
					sumG += float64(c.G) * a
					sumB += float64(c.B) * a
					sumA += a
					count++
				}
			}
			if count == 0 || sumA == 0 {
				continue
			}
			dst.SetNRGBA(dx, dy, color.NRGBA{
				R: clamp8(sumR / sumA),
				G: clamp8(sumG / sumA),
				B: clamp8(sumB / sumA),
				A: clamp8(sumA / float64(count)),
			})
		}
	}
	return dst
}

// despeckle 清除没有任何不透明八邻的像素。
func despeckle(src *image.NRGBA) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(dst.Pix, src.Pix)
	opaque := func(x, y int) bool {
		if x < 0 || y < 0 || x >= w || y >= h {
			return false
		}
		return src.NRGBAAt(x, y).A > 0
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !opaque(x, y) {
				continue
			}
			connected := false
			for dy := -1; dy <= 1 && !connected; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if (dx != 0 || dy != 0) && opaque(x+dx, y+dy) {
						connected = true
						break
					}
				}
			}
			if connected {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{})
		}
	}
	return dst
}

// resolveOutlineColor 优先使用显式颜色，其次使用调色板中最暗的条目，
// 从而让描边保持在调色板锁定范围内。
func resolveOutlineColor(opts Options, palette []color.NRGBA) color.NRGBA {
	if opts.OutlineColor != "" {
		return parseColor(opts.OutlineColor, defaultOutline)
	}
	if len(palette) > 0 {
		return darkestColor(palette)
	}
	return defaultOutline
}

var defaultOutline = color.NRGBA{R: 12, G: 16, B: 22, A: 255}

// addOutline 为不透明像素的透明邻居上色。紧贴画布边缘的像素画会失去
// 其边框，因此在绘制之前画布每侧扩大一个像素；留有边距的图案保持
// 原尺寸。
func addOutline(src *image.NRGBA, col color.NRGBA) (*image.NRGBA, int) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w == 0 || h == 0 {
		return src, 0
	}
	pad := 0
	for x := 0; x < w && pad == 0; x++ {
		if src.NRGBAAt(x, 0).A > 0 || src.NRGBAAt(x, h-1).A > 0 {
			pad = 1
		}
	}
	for y := 0; y < h && pad == 0; y++ {
		if src.NRGBAAt(0, y).A > 0 || src.NRGBAAt(w-1, y).A > 0 {
			pad = 1
		}
	}
	if pad == 1 {
		// 始终同时扩展两个轴，以使图案保持对称的边距。
		dst := image.NewNRGBA(image.Rect(0, 0, w+2, h+2))
		draw.Draw(dst, image.Rect(1, 1, w+1, h+1), src, image.Point{}, draw.Src)
		paintOutline(dst, src, pad, col)
		return dst, pad
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(dst.Pix, src.Pix)
	paintOutline(dst, src, 0, col)
	return dst, 0
}

func paintOutline(dst, body *image.NRGBA, pad int, col color.NRGBA) {
	w, h := body.Bounds().Dx(), body.Bounds().Dy()
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	opaque := func(x, y int) bool {
		if x < pad || y < pad || x >= pad+w || y >= pad+h {
			return false
		}
		return body.NRGBAAt(x-pad, y-pad).A > 0
	}
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			if opaque(x, y) {
				continue
			}
			if opaque(x-1, y) || opaque(x+1, y) || opaque(x, y-1) || opaque(x, y+1) {
				dst.SetNRGBA(x, y, col)
			}
		}
	}
}

// seamReport 衡量图像做瓦片拼接时相对边缘的匹配程度。
func seamReport(img *image.NRGBA) SeamReport {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w < 2 || h < 2 {
		return SeamReport{}
	}
	mismatch := func(a, b color.NRGBA) bool {
		if (a.A == 0) != (b.A == 0) {
			return true
		}
		if a.A == 0 {
			return false
		}
		dr := int(a.R) - int(b.R)
		dg := int(a.G) - int(b.G)
		db := int(a.B) - int(b.B)
		return dr*dr+dg*dg+db*db > 24*24*3
	}
	lr, tb := 0, 0
	for y := 0; y < h; y++ {
		if mismatch(img.NRGBAAt(0, y), img.NRGBAAt(w-1, y)) {
			lr++
		}
	}
	for x := 0; x < w; x++ {
		if mismatch(img.NRGBAAt(x, 0), img.NRGBAAt(x, h-1)) {
			tb++
		}
	}
	round := func(v float64) float64 { return math.Round(v*1000) / 1000 }
	return SeamReport{
		LeftRight: round(float64(lr) / float64(h)),
		TopBottom: round(float64(tb) / float64(w)),
	}
}

func parseColor(value string, fallback color.NRGBA) color.NRGBA {
	text := strings.TrimSpace(strings.TrimPrefix(value, "#"))
	if len(text) == 3 {
		text = string([]byte{text[0], text[0], text[1], text[1], text[2], text[2]})
	}
	if len(text) != 6 {
		return fallback
	}
	n, err := strconv.ParseUint(text, 16, 32)
	if err != nil {
		return fallback
	}
	return color.NRGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}
}
