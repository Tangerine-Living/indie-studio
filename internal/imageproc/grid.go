package imageproc

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// PixelGrid 是图像绘制时所依据的整数格网。Scale 为 1 表示图像已位于其
// 原始像素网格；更大的 Scale 表示一个图案像素被绘制为 Scale×Scale 个
// 源像素的方块。
type PixelGrid struct {
	Scale      int     `json:"scale"`
	OffsetX    int     `json:"offsetX"`
	OffsetY    int     `json:"offsetY"`
	Confidence float64 `json:"confidence"`
}

// Native 报告是否需要重建。
func (g PixelGrid) Native() bool { return g.Scale <= 1 }

// GridRequest 请求流水线在图案的原始网格上重建，而不是重采样到目标尺寸。
// Mode 为 "manual" 时信任给定的数值。
type GridRequest struct {
	Mode    string `json:"mode"`
	Scale   int    `json:"scale"`
	OffsetX int    `json:"offsetX"`
	OffsetY int    `json:"offsetY"`
}

const (
	// gridMinUniformity 是判定某个 Scale 为真实网格时，图像方差必须落在
	// 单元格内的最小占比。
	gridMinUniformity = 0.60
	// gridFitTolerance 是强边缘到最近网格线的中位偏差（像素）上限。
	// 用中位数而不是“全部对齐”，可以容忍文字、杂点等个别越界边缘。
	gridFitTolerance = 0.5
	// gridInlierShare 是必须正好落在网格线上的边缘比例下限。
	// 只统计“正好对齐”，否则接近真实尺寸的错误 Scale（例如 4px 图案上的 5）
	// 也能靠 ±1 像素的宽容度蒙混过关。
	gridInlierShare = 0.75
	// gridMinEdges 用于防止近乎无特征的图像凭空捏造出一个网格。
	gridMinEdges = 3
)

// DetectGrid 找出像素画图像的整数单元格尺寸与相位。
//
// 这里考察的是对齐，而不是“哪个 Scale 看起来整齐”：每次强烈的颜色
// 变化都必须落在单元格边界上。能解释所有这些变化的最粗 Scale 就是
// 图案的单元尺寸——这与人看到边线总落在每第四个像素时所用的 gcd
// 推理相同。
func DetectGrid(src image.Image) PixelGrid {
	img := toNRGBA(src)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	native := PixelGrid{Scale: 1, Confidence: 1}
	if w < 16 || h < 16 {
		return native
	}
	globalVar := imageVariance(img)
	if globalVar < 1e-6 {
		return native
	}
	maxScale := min(w, h) / 4
	if maxScale > 32 {
		maxScale = 32
	}
	if maxScale < 2 {
		return native
	}
	cols, rows := edgeEnergy(img)
	sx, ox, okX := alignedScale(cols, maxScale)
	sy, oy, okY := alignedScale(rows, maxScale)
	if !okX && !okY {
		return native
	}

	// 单元格是正方形，因此两个轴必须能用同一个 Scale 来表示。
	scale := 1
	switch {
	case okX && okY && sx == sy:
		scale = sx
	case okX && okY:
		// 更精细的轴胜出：4px 的细节无法在 8px 的单元格中保留。
		if sx < sy && sy%sx == 0 {
			scale = sx
		} else if sy < sx && sx%sy == 0 {
			scale = sy
		} else {
			scale = min(sx, sy)
		}
	case okX:
		scale = sx
	default:
		scale = sy
	}
	if scale <= 1 {
		return native
	}
	grid := PixelGrid{Scale: scale, OffsetX: wrapOffset(ox, scale), OffsetY: wrapOffset(oy, scale)}
	// 只有一个轴认出网格时，另一轴沿用它自己的相位估计。
	if !okX {
		grid.OffsetX = phaseFor(cols, scale)
	}
	if !okY {
		grid.OffsetY = phaseFor(rows, scale)
	}
	uniformity := gridUniformity(img, scale, grid.OffsetX, grid.OffsetY, globalVar)
	if uniformity < gridMinUniformity {
		// 边线是对齐的，但单元格并不均匀：这通常是重度抗锯齿或虚假网格所致。
		// 与其破坏图像，不如保持原始状态。
		return native
	}
	grid.Confidence = clamp01(uniformity)
	return grid
}

// alignedScale 返回能解释绝大多数强边缘的最大 Scale 与相位。
//
// 判据是“边缘到最近网格线的中位偏差”，而不是“每一对边缘的间距都能整除”。
// 后者只要有一条越界边缘（文字、杂点、AI 画错的细节）就会否掉整幅图的网格；
// 中位偏差容忍这种个别例外，同时要求足够比例的边缘落在 ±1 像素内，
// 以免把噪声凑成的巧合当成网格。
func alignedScale(energy []float64, maxScale int) (scale, offset int, ok bool) {
	peaks := strongPeaks(energy)
	if len(peaks) < gridMinEdges {
		return 0, 0, false
	}
	deviations := make([]float64, len(peaks))
	for s := maxScale; s >= 2; s-- {
		bestOffset, bestMedian, bestShare := 0, math.Inf(1), 0.0
		for off := 0; off < s; off++ {
			inliers := 0
			for i, peak := range peaks {
				remainder := ((peak-off)%s + s) % s
				distance := remainder
				if s-remainder < distance {
					distance = s - remainder
				}
				deviations[i] = float64(distance)
				if distance == 0 {
					inliers++
				}
			}
			median := medianOf(deviations)
			share := float64(inliers) / float64(len(peaks))
			if median < bestMedian-1e-9 || (math.Abs(median-bestMedian) < 1e-9 && share > bestShare) {
				bestOffset, bestMedian, bestShare = off, median, share
			}
		}
		if bestMedian <= gridFitTolerance && bestShare >= gridInlierShare {
			return s, bestOffset, true
		}
	}
	return 0, 0, false
}

// medianOf 返回中位数；它会重排传入的切片。
func medianOf(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	n := len(values)
	if n%2 == 1 {
		return values[n/2]
	}
	return (values[n/2-1] + values[n/2]) / 2
}

// phaseFor 在已知 Scale 的情况下找出接缝所在的位置。它使用能量位置的
// 圆周均值，而非最繁忙的相位：一条模糊的接缝会扩散到三列，
// 而朴素的直方图方法会选取其中最高的一列，这可能偏移一个像素——
// 足以让每个单元格移位，
// 并使画布多出一行。
func phaseFor(energy []float64, scale int) int {
	if scale <= 1 {
		return 0
	}
	step := 2 * math.Pi / float64(scale)
	var sumCos, sumSin float64
	for i := 1; i < len(energy); i++ {
		if energy[i] == 0 {
			continue
		}
		angle := step * float64(i%scale)
		sumCos += energy[i] * math.Cos(angle)
		sumSin += energy[i] * math.Sin(angle)
	}
	if math.Abs(sumCos) < 1e-9 && math.Abs(sumSin) < 1e-9 {
		return 0
	}
	phase := int(math.Round(math.Atan2(sumSin, sumCos) / step))
	phase %= scale
	if phase < 0 {
		phase += scale
	}
	return phase
}

// strongPeaks 为每个强边缘返回一个索引。连续的强列构成一条抗锯齿接缝，
// 因此取该连续段的最大值代表整段。
func strongPeaks(energy []float64) []int {
	peak := 0.0
	for _, value := range energy {
		if value > peak {
			peak = value
		}
	}
	if peak <= 0 {
		return nil
	}
	// Alpha 边缘是最强的信号，因此只跨越精灵一部分的细节边缘
	// 会远低于峰值；15% 的阈值既能忽略纹理噪点，又能在对齐测试中
	// 保留这些细节接缝。
	limit := peak * 0.15
	out := make([]int, 0, 32)
	for i := 1; i < len(energy); {
		if energy[i] < limit {
			i++
			continue
		}
		// 取该连续段的中间列。清晰的接缝为一列宽，抗锯齿的接缝为三列宽，
	// 两者都以真实边界为中心——而峰值列在两列宽的描边上
	// 会翻转奇偶性。
		start := i
		for j := i; j < len(energy) && energy[j] >= limit; j++ {
			i = j + 1
		}
		out = append(out, (start+i-1)/2)
	}
	return out
}

// resolveGrid 将请求转换为可用的网格。手动给定的值会被钳制到重采样器
// 能够处理的范围内。
func resolveGrid(request GridRequest, img *image.NRGBA) PixelGrid {
	scale := request.Scale
	if scale <= 1 {
		scale = 1
	}
	if scale > 64 {
		scale = 64
	}
	if request.Mode == "manual" && scale > 1 {
		return PixelGrid{
			Scale:      scale,
			OffsetX:    wrapOffset(request.OffsetX, scale),
			OffsetY:    wrapOffset(request.OffsetY, scale),
			Confidence: 1,
		}
	}
	return DetectGrid(img)
}

func wrapOffset(value, scale int) int {
	if scale <= 0 {
		return 0
	}
	out := value % scale
	if out < 0 {
		out += scale
	}
	return out
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*1000) / 1000
}

// edgeEnergy 测量每条垂直与水平接缝上的颜色变化。
// 位置保持原始值，使峰值位置与真实接缝一一对应；
// strongPeaks 中的分组处理抗锯齿留下的两到三个
// 像素宽的脊。
func edgeEnergy(img *image.NRGBA) (cols, rows []float64) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	pix := img.Pix
	stride := img.Stride
	cols = make([]float64, w)
	rows = make([]float64, h)
	for y := 0; y < h; y++ {
		row := y * stride
		prevOff := row
		for x := 1; x < w; x++ {
			curOff := row + x*4
			cols[x] += float64(pixelDeltaBytes(pix[prevOff:prevOff+4], pix[curOff:curOff+4]))
			prevOff = curOff
		}
	}
	for x := 0; x < w; x++ {
		off := x * 4
		prevOff := off
		for y := 1; y < h; y++ {
			curOff := y*stride + off
			rows[y] += float64(pixelDeltaBytes(pix[prevOff:prevOff+4], pix[curOff:curOff+4]))
			prevOff = curOff
		}
	}
	return cols, rows
}

// pixelDeltaBytes 是针对原始 RGBA 切片的 pixelDelta：接缝是逐行
// 扫描的，因此直接读取缓冲区可避免 NRGBAAt 对每个像素执行的
// 边界检查。
func pixelDeltaBytes(a, b []uint8) int {
	dr := absInt(int(a[0]) - int(b[0]))
	dg := absInt(int(a[1]) - int(b[1]))
	db := absInt(int(a[2]) - int(b[2]))
	da := absInt(int(a[3]) - int(b[3]))
	return (2*dr + 4*dg + 3*db + 4*da) / 4
}

func pixelDelta(a, b color.NRGBA) int {
	dr := absInt(int(a.R) - int(b.R))
	dg := absInt(int(a.G) - int(b.G))
	db := absInt(int(a.B) - int(b.B))
	da := absInt(int(a.A) - int(b.A))
	return (2*dr + 4*dg + 3*db + 4*da) / 4
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}


// imageVariance 是整幅图像各通道方差之和。
func imageVariance(img *image.NRGBA) float64 {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w == 0 || h == 0 {
		return 0
	}
	var sumR, sumG, sumB, sumA, sumR2, sumG2, sumB2, sumA2 float64
	pix := img.Pix
	stride := img.Stride
	for y := 0; y < h; y++ {
		row := y * stride
		for x := 0; x < w; x++ {
			at := row + x*4
			r := float64(pix[at])
			g := float64(pix[at+1])
			b := float64(pix[at+2])
			a := float64(pix[at+3])
			sumR += r
			sumG += g
			sumB += b
			sumA += a
			sumR2 += r * r
			sumG2 += g * g
			sumB2 += b * b
			sumA2 += a * a
		}
	}
	n := float64(w * h)
	return varianceOf(sumR, sumR2, n) + varianceOf(sumG, sumG2, n) +
		varianceOf(sumB, sumB2, n) + varianceOf(sumA, sumA2, n)
}

func varianceOf(sum, sumSquares, n float64) float64 {
	if n == 0 {
		return 0
	}
	mean := sum / n
	return math.Max(0, sumSquares/n-mean*mean)
}

// gridUniformity 是 1 减去仍留在单元格内的方差占比。边缘处的不完整单元格
// 会被跳过，以免裁剪使评分产生偏差。
func gridUniformity(img *image.NRGBA, scale, px, py int, globalVar float64) float64 {
	if scale <= 1 || globalVar <= 0 {
		return 0
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	startX := px
	for startX > 0 {
		startX -= scale
	}
	startY := py
	for startY > 0 {
		startY -= scale
	}
	var within float64
	cells := 0
	for y0 := startY + scale; y0+scale <= h; y0 += scale {
		for x0 := startX + scale; x0+scale <= w; x0 += scale {
			within += cellVariance(img, x0, y0, scale)
			cells++
		}
	}
	if cells == 0 {
		return 0
	}
	return clamp01(1 - (within/float64(cells))/globalVar)
}

// cellVariance 累加一个单元格的各通道方差。
func cellVariance(img *image.NRGBA, x0, y0, scale int) float64 {
	var sumR, sumG, sumB, sumA, sumR2, sumG2, sumB2, sumA2 float64
	pix := img.Pix
	stride := img.Stride
	for y := y0; y < y0+scale; y++ {
		row := y * stride
		for x := x0; x < x0+scale; x++ {
			at := row + x*4
			r := float64(pix[at])
			g := float64(pix[at+1])
			b := float64(pix[at+2])
			a := float64(pix[at+3])
			sumR += r
			sumG += g
			sumB += b
			sumA += a
			sumR2 += r * r
			sumG2 += g * g
			sumB2 += b * b
			sumA2 += a * a
		}
	}
	n := float64(scale * scale)
	return varianceOf(sumR, sumR2, n) + varianceOf(sumG, sumG2, n) +
		varianceOf(sumB, sumB2, n) + varianceOf(sumA, sumA2, n)
}

// ResampleGrid 重建图像，使每个单元格变为一个图案像素。每个图案像素取
// 单元格中心区域的中位数：抗锯齿只会污染单元格边缘，中位数能滤掉这些
// 过渡色，比整格平均更接近原本的图案像素。
func ResampleGrid(src *image.NRGBA, grid PixelGrid) *image.NRGBA {
	scale := grid.Scale
	if scale <= 1 {
		out := image.NewNRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
		copy(out.Pix, src.Pix)
		return out
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	startX := wrapOffset(grid.OffsetX, scale)
	for startX > 0 {
		startX -= scale
	}
	startY := wrapOffset(grid.OffsetY, scale)
	for startY > 0 {
		startY -= scale
	}
	outW := (w - startX + scale - 1) / scale
	outH := (h - startY + scale - 1) / scale
	if outW < 1 || outH < 1 {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	dst := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	sampler := cellSampler{}
	for oy := 0; oy < outH; oy++ {
		y0 := startY + oy*scale
		ys := maxInt(y0, 0)
		ye := minInt(y0+scale, h)
		for ox := 0; ox < outW; ox++ {
			x0 := startX + ox*scale
			xs := maxInt(x0, 0)
			xe := minInt(x0+scale, w)
			dst.SetNRGBA(ox, oy, sampler.sample(src, xs, ys, xe, ye, scale))
		}
	}
	return dst
}

// cellSampler 复用采样缓冲区，避免为每个输出像素分配切片。
type cellSampler struct {
	rs, gs, bs []float64
	alphas     []float64
}

// sample 取单元格中心区域的通道中位数。中心区域是单元格内侧的四分之一
// （4px 单元格取 2×2，16px 取 8×8），至少保留 1 像素。Alpha 取包含透明
// 像素的中位数，由覆盖率过半决定该格子是否保留；整片透明的中心区域退回
// 到整格加权平均，避免细小的边缘内容被裁掉。
func (s *cellSampler) sample(src *image.NRGBA, xs, ys, xe, ye, scale int) color.NRGBA {
	inset := scale / 4
	ix0, iy0, ix1, iy1 := xs+inset, ys+inset, xe-inset, ye-inset
	if ix1 <= ix0 || iy1 <= iy0 {
		ix0, iy0, ix1, iy1 = xs, ys, xe, ye
	}
	s.rs = s.rs[:0]
	s.gs = s.gs[:0]
	s.bs = s.bs[:0]
	s.alphas = s.alphas[:0]
	pix := src.Pix
	stride := src.Stride
	for y := iy0; y < iy1; y++ {
		row := y * stride
		for x := ix0; x < ix1; x++ {
			at := row + x*4
			alpha := pix[at+3]
			s.alphas = append(s.alphas, float64(alpha))
			if alpha < 16 {
				continue
			}
			s.rs = append(s.rs, float64(pix[at]))
			s.gs = append(s.gs, float64(pix[at+1]))
			s.bs = append(s.bs, float64(pix[at+2]))
		}
	}
	if len(s.rs) == 0 {
		return averageCell(src, xs, ys, xe, ye)
	}
	alpha := medianOf(s.alphas)
	if alpha < 16 {
		return color.NRGBA{}
	}
	return color.NRGBA{
		R: clampChannel(medianOf(s.rs)),
		G: clampChannel(medianOf(s.gs)),
		B: clampChannel(medianOf(s.bs)),
		A: clampChannel(alpha),
	}
}

func averageCell(src *image.NRGBA, xs, ys, xe, ye int) color.NRGBA {
	if xe <= xs || ye <= ys {
		return color.NRGBA{}
	}
	pix := src.Pix
	stride := src.Stride
	var sumR, sumG, sumB, sumA float64
	count := 0
	for y := ys; y < ye; y++ {
		row := y * stride
		for x := xs; x < xe; x++ {
			at := row + x*4
			a := float64(pix[at+3])
			sumR += float64(pix[at]) * a
			sumG += float64(pix[at+1]) * a
			sumB += float64(pix[at+2]) * a
			sumA += a
			count++
		}
	}
	if count == 0 || sumA == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{
		R: clampChannel(sumR / sumA),
		G: clampChannel(sumG / sumA),
		B: clampChannel(sumB / sumA),
		A: clampChannel(sumA / float64(count)),
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}