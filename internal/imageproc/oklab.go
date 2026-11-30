package imageproc

import (
	"image/color"
	"math"
)

// oklab 是一种感知均匀的颜色空间：在其中做最近调色板匹配，可以避免普通
// RGB 距离造成的色相偏移。
type oklab struct {
	l float64
	a float64
	b float64
}

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func toOKLab(c color.NRGBA) oklab {
	r := srgbToLinear(float64(c.R) / 255)
	g := srgbToLinear(float64(c.G) / 255)
	b := srgbToLinear(float64(c.B) / 255)

	l := 0.4122214708*r + 0.5363325363*g + 0.0514459929*b
	m := 0.2119034982*r + 0.6806995451*g + 0.1073969566*b
	s := 0.0883024619*r + 0.2817188376*g + 0.6299787005*b

	lRoot := math.Cbrt(l)
	mRoot := math.Cbrt(m)
	sRoot := math.Cbrt(s)

	return oklab{
		l: 0.2104542553*lRoot + 0.7936177850*mRoot - 0.0040720468*sRoot,
		a: 1.9779984951*lRoot - 2.4285922050*mRoot + 0.4505937099*sRoot,
		b: 0.0259040371*lRoot + 0.7827717662*mRoot - 0.8086757660*sRoot,
	}
}

// fromOKLab 将 OKLab 转回 sRGB，与 toOKLab 互逆。调色板精修需要把在感知
// 空间里算出的簇中心写回像素颜色。
func fromOKLab(lab oklab) color.NRGBA {
	lRoot := lab.l + 0.3963377774*lab.a + 0.2158037573*lab.b
	mRoot := lab.l - 0.1055613458*lab.a - 0.0638541728*lab.b
	sRoot := lab.l - 0.0894841775*lab.a - 1.2914855480*lab.b
	l := lRoot * lRoot * lRoot
	m := mRoot * mRoot * mRoot
	s := sRoot * sRoot * sRoot
	linear := func(v float64) float64 {
		if v <= 0.0031308 {
			return 12.92 * v
		}
		return 1.055*math.Pow(v, 1.0/2.4) - 0.055
	}
	return color.NRGBA{
		R: clampChannel(linear(4.0767416621*l-3.3077115913*m+0.2309699292*s) * 255),
		G: clampChannel(linear(-1.2684380046*l+2.6097574011*m-0.3413193965*s) * 255),
		B: clampChannel(linear(-0.0041960863*l-0.7034186147*m+1.7076147010*s) * 255),
		A: 255,
	}
}

func (x oklab) distanceSquared(y oklab) float64 {
	dl := x.l - y.l
	da := x.a - y.a
	db := x.b - y.b
	// 对眼睛而言，L* 的重要性略低于色度与色相；为保证可预测性这里保留普通
	// 距离，它本身已经按感知尺度缩放过了。
	return dl*dl + da*da + db*db
}

// nearestColor 在 OKLab 中寻找最近的调色板条目。
func nearestColor(target oklab, palette []color.NRGBA, labs []oklab) color.NRGBA {
	best := 0
	bestDistance := math.Inf(1)
	for i, lab := range labs {
		d := target.distanceSquared(lab)
		if d < bestDistance {
			bestDistance = d
			best = i
		}
	}
	return palette[best]
}
