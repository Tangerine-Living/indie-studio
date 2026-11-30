package imageproc

import (
	"image"
	"image/color"
)

// BorderBackground 选取图像边缘上最常见的不透明颜色。
func BorderBackground(src image.Image) (color.NRGBA, bool) {
	colors := BorderBackgrounds(src, 1)
	if len(colors) == 0 {
		return color.NRGBA{}, false
	}
	return colors[0], true
}

// BorderBackgrounds 对图像边缘上的不透明颜色进行聚类。
// AI 生成的结果往往带有轻微噪点或渐变背景；
// 返回多个聚类可以让泛洪过程把它们全部剔除。
func BorderBackgrounds(src image.Image, max int) []color.NRGBA {
	img := toNRGBA(src)
	b := img.Bounds()
	if b.Dx() < 2 || b.Dy() < 2 || max < 1 {
		return nil
	}
	type bucket struct{ r, g, b, a uint8 }
	type acc struct{ count, r, g, b, a int }
	counts := map[bucket]acc{}
	visit := func(x, y int) {
		c := img.NRGBAAt(x, y)
		if c.A == 0 {
			return
		}
		key := bucket{c.R >> 4, c.G >> 4, c.B >> 4, c.A >> 4}
		entry := counts[key]
		entry.count++
		entry.r += int(c.R)
		entry.g += int(c.G)
		entry.b += int(c.B)
		entry.a += int(c.A)
		counts[key] = entry
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		visit(x, b.Min.Y)
		visit(x, b.Max.Y-1)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		visit(b.Min.X, y)
		visit(b.Max.X-1, y)
	}
	type ranked struct {
		key   bucket
		count int
	}
	list := make([]ranked, 0, len(counts))
	for key, entry := range counts {
		list = append(list, ranked{key: key, count: entry.count})
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].count > list[i].count {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	if len(list) > max {
		list = list[:max]
	}
	out := make([]color.NRGBA, 0, len(list))
	for _, item := range list {
		entry := counts[item.key]
		if entry.count == 0 {
			continue
		}
		out = append(out, color.NRGBA{
			R: uint8(entry.r / entry.count),
			G: uint8(entry.g / entry.count),
			B: uint8(entry.b / entry.count),
			A: uint8(entry.a / entry.count),
		})
	}
	return out
}

// RemoveBorderBackground 清除所有边缘颜色以及容差范围内与边缘
// 相连的像素，随后腐蚀剩余的毛边，
// 避免噪点较多的 AI 背景留下光晕。
func RemoveBorderBackground(src image.Image, tolerance int) *image.NRGBA {
	targets := BorderBackgrounds(src, 4)
	if len(targets) == 0 {
		return toNRGBA(src)
	}
	out := removeFloodTargets(src, targets, tolerance)
	featherBackgroundFringe(out, targets, tolerance)
	return out
}

// removeFloodTargets 清除与边缘相连、且在容差内匹配任一给定颜色的像素。
// 其余像素的透明度保持不变。
func removeFloodTargets(src image.Image, targets []color.NRGBA, tolerance int) *image.NRGBA {
	out := toNRGBA(src)
	b := out.Bounds()
	if b.Dx() < 2 || b.Dy() < 2 {
		return out
	}
	tolerance = clampInt(tolerance, 0, 96)
	match := func(c color.NRGBA) bool {
		if c.A == 0 {
			return false
		}
		for _, target := range targets {
			if backgroundColorDistance(c, target) <= tolerance {
				return true
			}
		}
		return false
	}
	visited := make([]bool, b.Dx()*b.Dy())
	queue := make([][2]int, 0, b.Dx()*2+b.Dy()*2)
	pix := out.Pix
	stride := out.Stride
	push := func(x, y int) {
		if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
			return
		}
		index := (y-b.Min.Y)*b.Dx() + (x - b.Min.X)
		if visited[index] {
			return
		}
		if !match(color.NRGBA{
			R: pix[y*stride+x*4],
			G: pix[y*stride+x*4+1],
			B: pix[y*stride+x*4+2],
			A: pix[y*stride+x*4+3],
		}) {
			return
		}
		visited[index] = true
		queue = append(queue, [2]int{x, y})
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		push(x, b.Min.Y)
		push(x, b.Max.Y-1)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		push(b.Min.X, y)
		push(b.Max.X-1, y)
	}
	for head := 0; head < len(queue); head++ {
		point := queue[head]
		out.SetNRGBA(point[0], point[1], color.NRGBA{})
		push(point[0]-1, point[1])
		push(point[0]+1, point[1])
		push(point[0], point[1]-1)
		push(point[0], point[1]+1)
	}
	return out
}

func backgroundColorDistance(a, b color.NRGBA) int {
	dr := int(a.R) - int(b.R)
	dg := int(a.G) - int(b.G)
	db := int(a.B) - int(b.B)
	da := int(a.A) - int(b.A)
	if dr < 0 {
		dr = -dr
	}
	if dg < 0 {
		dg = -dg
	}
	if db < 0 {
		db = -db
	}
	if da < 0 {
		da = -da
	}
	return dr + dg + db + da
}

// featherBackgroundFringe 清除贴近键控颜色且与已清除像素相邻的
// 一圈像素，在不侵蚀图案本身的前提下去掉
// 抗锯齿带来的背景毛边。
func featherBackgroundFringe(out *image.NRGBA, targets []color.NRGBA, tolerance int) {
	b := out.Bounds()
	if b.Dx() < 2 || b.Dy() < 2 {
		return
	}
	limit := tolerance + tolerance/2
	cleared := make([]bool, b.Dx()*b.Dy())
	pix := out.Pix
	stride := out.Stride
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := y * stride
		for x := b.Min.X; x < b.Max.X; x++ {
			cleared[(y-b.Min.Y)*b.Dx()+(x-b.Min.X)] = pix[row+x*4+3] == 0
		}
	}
	extra := make([][2]int, 0)
	near := func(c color.NRGBA) bool {
		for _, target := range targets {
			if backgroundColorDistance(c, target) <= limit {
				return true
			}
		}
		return false
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := y * stride
		for x := b.Min.X; x < b.Max.X; x++ {
			at := row + x*4
			if pix[at+3] == 0 || !near(color.NRGBA{
				R: pix[at],
				G: pix[at+1],
				B: pix[at+2],
				A: pix[at+3],
			}) {
				continue
			}
			touches := false
			for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < b.Min.X || ny < b.Min.Y || nx >= b.Max.X || ny >= b.Max.Y {
					continue
				}
				if cleared[(ny-b.Min.Y)*b.Dx()+(nx-b.Min.X)] {
					touches = true
					break
				}
			}
			if touches {
				extra = append(extra, [2]int{x, y})
			}
		}
	}
	for _, point := range extra {
		out.SetNRGBA(point[0], point[1], color.NRGBA{})
	}
}
