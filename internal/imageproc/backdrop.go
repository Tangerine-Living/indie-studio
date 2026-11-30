package imageproc

import (
	"image"
	"image/color"
	"math"
)

// 精灵必须经受住的两种背景。浅色纸面是暗色边线可读的地方；暗色战斗场景
// 则是过曝边线消失的地方。
var (
	BackdropLight = color.NRGBA{R: 0xf6, G: 0xf0, B: 0xc2, A: 0xff}
	BackdropDark  = color.NRGBA{R: 0x16, G: 0x25, B: 0x33, A: 0xff}
)

// BackdropCheck 衡量轮廓与两种背景的分离程度。对比度是精灵
// 边缘像素与背景之间平均绝对亮度差，
// 取值在 0-1 之间。
type BackdropCheck struct {
	EdgeLum       float64 `json:"edgeLum"`
	LightContrast float64 `json:"lightContrast"`
	DarkContrast  float64 `json:"darkContrast"`
	LightShare    float64 `json:"lightShare"`
	DarkShare     float64 `json:"darkShare"`
}

// ReadableThreshold 是判定边缘可见所需的亮度差。
const ReadableThreshold = 0.12

// OnBackdrop 将图像平铺到一种背景色上，
// 以便按游戏中的呈现方式进行检视。
func OnBackdrop(src image.Image, bg color.NRGBA) *image.NRGBA {
	img := toNRGBA(src)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			a := float64(c.A) / 255
			out.SetNRGBA(x, y, color.NRGBA{
				R: clampChannel(float64(c.R)*a + float64(bg.R)*(1-a)),
				G: clampChannel(float64(c.G)*a + float64(bg.G)*(1-a)),
				B: clampChannel(float64(c.B)*a + float64(bg.B)*(1-a)),
				A: 255,
			})
		}
	}
	return out
}

// CheckBackdrops 检查描边区域。均匀的近黑描边在暗色场景中不可见，
// 过白的描边在浅色纸面上消失；带有方向性的描边则在两种背景下
// 都保持部分可读。
func CheckBackdrops(src image.Image) BackdropCheck {
	img := toNRGBA(src)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w == 0 || h == 0 {
		return BackdropCheck{}
	}
	light := Luma(BackdropLight) / 255
	dark := Luma(BackdropDark) / 255
	opaque := func(x, y int) bool {
		if x < 0 || y < 0 || x >= w || y >= h {
			return false
		}
		return img.NRGBAAt(x, y).A >= 128
	}
	var sumLum, sumLight, sumDark float64
	lightOK, darkOK, edges := 0, 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !opaque(x, y) {
				continue
			}
			// 画布外的邻居按透明处理，
			// 因此紧贴边界的图案仍能测得其描边区域。
			if opaque(x-1, y) && opaque(x+1, y) && opaque(x, y-1) && opaque(x, y+1) {
				continue
			}
			lum := Luma(img.NRGBAAt(x, y)) / 255
			toLight := math.Abs(lum - light)
			toDark := math.Abs(lum - dark)
			sumLum += lum
			sumLight += toLight
			sumDark += toDark
			if toLight >= ReadableThreshold {
				lightOK++
			}
			if toDark >= ReadableThreshold {
				darkOK++
			}
			edges++
		}
	}
	if edges == 0 {
		return BackdropCheck{}
	}
	n := float64(edges)
	return BackdropCheck{
		EdgeLum:       round3(sumLum / n),
		LightContrast: round3(sumLight / n),
		DarkContrast:  round3(sumDark / n),
		LightShare:    round3(float64(lightOK) / n),
		DarkShare:     round3(float64(darkOK) / n),
	}
}

func round3(v float64) float64 {
	return math.Round(v*100) / 100
}