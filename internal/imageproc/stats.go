package imageproc

import (
	"image"
	"image/color"
	"math"
)

// DeadBlackLum 是 Rec.709 亮度，低于该值的像素会呈现为“死黑”：
// 即那种把体积感压平、使图案像贴纸一样的均匀近黑描边。
const DeadBlackLum = 25.0

// PixelStats 是像素画评审真正会较真的那些数字。
// 它们计算开销小，能让人一眼看出干净的精灵
// 与被缩小的插画之间的区别。
type PixelStats struct {
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Colors       int     `json:"colors"`
	Opaque       int     `json:"opaque"`
	SemiAlpha    int     `json:"semiAlpha"`
	DeadBlackPct float64 `json:"deadBlackPct"`
	MinLum       float64 `json:"minLum"`
	MaxLum       float64 `json:"maxLum"`
}

// AnalyzeStats 统计颜色数量、半透明像素以及死黑占比。
// 颜色计数时忽略 Alpha，避免柔和边缘抬高数量；
// 一种颜色只需半不透明即可计入图案。
func AnalyzeStats(src image.Image) PixelStats {
	img := toNRGBA(src)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	stats := PixelStats{Width: w, Height: h}
	if w == 0 || h == 0 {
		return stats
	}
	seen := make(map[uint32]struct{}, 256)
	dead := 0
	minLum := 255.0
	maxLum := 0.0
	pix := img.Pix
	stride := img.Stride
	for y := 0; y < h; y++ {
		row := y * stride
		for x := 0; x < w; x++ {
			at := (row + x*4)
			a := pix[at+3]
			if a == 0 {
				continue
			}
			c := color.NRGBA{R: pix[at], G: pix[at+1], B: pix[at+2], A: a}
			if c.A < 255 {
				stats.SemiAlpha++
			}
			if c.A < 128 {
				continue
			}
			stats.Opaque++
			seen[uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B)] = struct{}{}
			lum := Luma(c)
			if lum < minLum {
				minLum = lum
			}
			if lum > maxLum {
				maxLum = lum
			}
			if lum < DeadBlackLum {
				dead++
			}
		}
	}
	stats.Colors = len(seen)
	if stats.Opaque > 0 {
		stats.MinLum = math.Round(minLum*10) / 10
		stats.MaxLum = math.Round(maxLum*10) / 10
		stats.DeadBlackPct = math.Round(float64(dead)/float64(stats.Opaque)*1000) / 10
	}
	return stats
}

// Luma 是 0-255 sRGB 标度下的 Rec.709 相对亮度，即“死黑”与背景对比度
// 检查所使用的数值。
func Luma(c color.NRGBA) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

