package imageproc

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
)

// paletteFor 优先采用显式调色板，
// 否则用加权中位切分提取一个。
func paletteFor(img *image.NRGBA, opts Options) []color.NRGBA {
	if explicit := parsePalette(opts.Colors); len(explicit) > 0 {
		return explicit
	}
	return extractPaletteFor([]*image.NRGBA{img}, opts.MaxColors, opts.AlphaThreshold)
}

func parsePalette(values []string) []color.NRGBA {
	seen := map[uint32]bool{}
	out := make([]color.NRGBA, 0, len(values))
	for _, raw := range values {
		c := parseColor(raw, color.NRGBA{A: 0})
		if c.A == 0 {
			continue
		}
		key := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

func hexOf(c color.NRGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func hexList(palette []color.NRGBA) []string {
	out := make([]string, 0, len(palette))
	for _, c := range palette {
		out = append(out, hexOf(c))
	}
	return out
}

func containsHex(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// darkestColor 选取感知亮度最低的调色板条目；它是调色板锁定的像素画
// 自然的描边颜色。
func darkestColor(palette []color.NRGBA) color.NRGBA {
	best := palette[0]
	bestL := toOKLab(best).l
	for _, c := range palette[1:] {
		if l := toOKLab(c).l; l < bestL {
			bestL = l
			best = c
		}
	}
	return best
}

type colorCount struct {
	c   color.NRGBA
	lab oklab
	n   int
}

type paletteBox struct {
	entries []colorCount
	weight  int
}

// ExtractPaletteFor 构建多个图像共用的一套调色板。
// 精灵图的各帧必须针对相同颜色进行量化，否则每帧都会漂移，
// 动画随之闪烁。透明像素会被跳过，
// 因此键控背景绝不会占用调色板槽位。
func ExtractPaletteFor(images []*image.NRGBA, max int) []string {
	return hexList(extractPaletteFor(images, max, 128))
}

func extractPaletteFor(images []*image.NRGBA, max, alphaThreshold int) []color.NRGBA {
	counts := map[uint32]*colorCount{}
	for _, img := range images {
		if img == nil {
			continue
		}
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.NRGBAAt(x, y)
				if int(c.A) < alphaThreshold {
					continue
				}
				key := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
				if entry, ok := counts[key]; ok {
					entry.n++
					continue
				}
				counts[key] = &colorCount{
					c:   color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255},
					lab: toOKLab(c),
					n:   1,
				}
			}
		}
	}
	return buildPalette(counts, max)
}

func buildPalette(counts map[uint32]*colorCount, max int) []color.NRGBA {
	if max < 1 {
		max = 1
	}
	if max > 64 {
		max = 64
	}
	if len(counts) == 0 {
		return nil
	}

	all := make([]colorCount, 0, len(counts))
	for _, entry := range counts {
		all = append(all, *entry)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i].c, all[j].c
		if a.R != b.R {
			return a.R < b.R
		}
		if a.G != b.G {
			return a.G < b.G
		}
		return a.B < b.B
	})

	boxes := []paletteBox{{entries: all, weight: totalWeight(all)}}
	if len(all) <= max {
		return averages(all)
	}
	for len(boxes) < max {
		index := widestBox(boxes)
		if index < 0 {
			break
		}
		left, right := splitBox(boxes[index].entries)
		if len(left) == 0 || len(right) == 0 {
			// 将该盒子标记为不可再分，并尝试下一个。
			boxes[index].weight = -1
			continue
		}
		boxes[index] = paletteBox{entries: left, weight: totalWeight(left)}
		boxes = append(boxes, paletteBox{entries: right, weight: totalWeight(right)})
	}

	out := make([]color.NRGBA, 0, len(boxes))
	for _, box := range boxes {
		if len(box.entries) == 0 {
			continue
		}
		out = append(out, averageOf(box.entries))
	}
	out = refinePalette(all, out)
	sort.Slice(out, func(i, j int) bool {
		if out[i].R != out[j].R {
			return out[i].R < out[j].R
		}
		if out[i].G != out[j].G {
			return out[i].G < out[j].G
		}
		return out[i].B < out[j].B
	})
	return out
}

// 精修的规模上限：AI 画布可能有几十万个独立颜色，每轮全量分配会明显
// 拖慢处理；超过上限时保留中位切分的结果。
const (
	paletteRefineMaxUnique  = 20000
	paletteRefineIterations = 3
	paletteRefineTolerance  = 1e-4
)

// refinePalette 在 OKLab 中对中位切分得到的调色板做确定性的 Lloyd 迭代：
// 每个唯一颜色归入最近的槽位，槽位移到该簇的加权均值。以中位切分的结果
// 作为初值，既得到 k-means 的收敛位置，又不依赖随机初始化，同一张图
// 每次都会产出同一套调色板。
func refinePalette(all []colorCount, palette []color.NRGBA) []color.NRGBA {
	if len(all) > paletteRefineMaxUnique || len(palette) < 2 {
		return palette
	}
	labs := make([]oklab, len(palette))
	for i, c := range palette {
		labs[i] = toOKLab(c)
	}
	type accumulator struct{ l, a, b, weight float64 }
	clusters := make([]accumulator, len(labs))
	next := make([]oklab, len(labs))
	for iteration := 0; iteration < paletteRefineIterations; iteration++ {
		for i := range clusters {
			clusters[i] = accumulator{}
		}
		for _, entry := range all {
			index := nearestLabIndex(entry.lab, labs)
			weight := float64(entry.n)
			clusters[index].l += entry.lab.l * weight
			clusters[index].a += entry.lab.a * weight
			clusters[index].b += entry.lab.b * weight
			clusters[index].weight += weight
		}
		moved := 0.0
		for i := range labs {
			if clusters[i].weight == 0 {
				next[i] = labs[i]
				continue
			}
			centroid := oklab{
				l: clusters[i].l / clusters[i].weight,
				a: clusters[i].a / clusters[i].weight,
				b: clusters[i].b / clusters[i].weight,
			}
			if distance := labs[i].distanceSquared(centroid); distance > moved {
				moved = distance
			}
			next[i] = centroid
		}
		copy(labs, next)
		if moved < paletteRefineTolerance {
			break
		}
	}
	out := make([]color.NRGBA, len(labs))
	for i, lab := range labs {
		out[i] = fromOKLab(lab)
	}
	return out
}

func nearestLabIndex(target oklab, labs []oklab) int {
	best, bestDistance := 0, math.Inf(1)
	for i, lab := range labs {
		if d := target.distanceSquared(lab); d < bestDistance {
			best, bestDistance = i, d
		}
	}
	return best
}

func totalWeight(entries []colorCount) int {
	total := 0
	for _, entry := range entries {
		total += entry.n
	}
	return total
}

// channelRange 测量盒子中最宽的 OKLab 轴。在 OKLab 中切分，让调色板槽位
// 落在眼睛能感知差异处，而非 sRGB 位差异处。
func channelRange(entries []colorCount) (channel int, span float64) {
	if len(entries) == 0 {
		return 0, 0
	}
	minL, maxL := entries[0].lab.l, entries[0].lab.l
	minA, maxA := entries[0].lab.a, entries[0].lab.a
	minB, maxB := entries[0].lab.b, entries[0].lab.b
	for _, entry := range entries[1:] {
		lab := entry.lab
		minL, maxL = min(minL, lab.l), max(maxL, lab.l)
		minA, maxA = min(minA, lab.a), max(maxA, lab.a)
		minB, maxB = min(minB, lab.b), max(maxB, lab.b)
	}
	spanL, spanA, spanB := maxL-minL, maxA-minA, maxB-minB
	switch {
	case spanL >= spanA && spanL >= spanB:
		return 0, spanL
	case spanA >= spanB:
		return 1, spanA
	default:
		return 2, spanB
	}
}

func widestBox(boxes []paletteBox) int {
	best := -1
	bestScore := 0.0
	for i, box := range boxes {
		if box.weight <= 0 || len(box.entries) < 2 {
			continue
		}
		_, span := channelRange(box.entries)
		score := span * float64(box.weight)
		if score > bestScore {
			bestScore = score
			best = i
		}
	}
	return best
}

func splitBox(entries []colorCount) (left, right []colorCount) {
	channel, span := channelRange(entries)
	if span == 0 {
		return nil, nil
	}
	sort.SliceStable(entries, func(i, j int) bool {
		switch channel {
		case 0:
			return entries[i].lab.l < entries[j].lab.l
		case 1:
			return entries[i].lab.a < entries[j].lab.a
		default:
			return entries[i].lab.b < entries[j].lab.b
		}
	})
	total := totalWeight(entries)
	half := total / 2
	running := 0
	cut := 1
	for i, entry := range entries {
		running += entry.n
		if running >= half {
			// 中位数可以落在首尾：先取累计权重对应的切点，再限制到
			// 两侧均非空的边界，避免尾部主色让 cut 错误退回 1。
			cut = min(i+1, len(entries)-1)
			break
		}
	}
	return append([]colorCount{}, entries[:cut]...), append([]colorCount{}, entries[cut:]...)
}

func averageOf(entries []colorCount) color.NRGBA {
	var sumR, sumG, sumB, sumN float64
	for _, entry := range entries {
		sumR += float64(entry.c.R) * float64(entry.n)
		sumG += float64(entry.c.G) * float64(entry.n)
		sumB += float64(entry.c.B) * float64(entry.n)
		sumN += float64(entry.n)
	}
	if sumN == 0 {
		return color.NRGBA{}
	}
	round := func(v float64) uint8 { return uint8(math.Round(v)) }
	return color.NRGBA{
		R: round(sumR / sumN),
		G: round(sumG / sumN),
		B: round(sumB / sumN),
		A: 255,
	}
}

func averages(entries []colorCount) []color.NRGBA {
	out := make([]color.NRGBA, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.c)
	}
	return out
}
