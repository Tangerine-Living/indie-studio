package generate

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	"pixelbench/internal/apperr"
)

// decodeImageDataURL 接受 data: URL（或裸 base64）并返回字节。
func decodeImageDataURL(raw string) ([]byte, error) {
	data := strings.TrimSpace(raw)
	if data == "" {
		return nil, apperr.New("INVALID_INPAINT", "缺少原图或蒙版")
	}
	if strings.HasPrefix(data, "data:") {
		comma := strings.Index(data, ",")
		if comma < 0 {
			return nil, apperr.New("INVALID_INPAINT", "原图或蒙版的数据格式不正确")
		}
		data = data[comma+1:]
	}
	out, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(out) == 0 {
		return nil, apperr.New("INVALID_INPAINT", "无法解析原图或蒙版")
	}
	return out, nil
}

// maskStrength 返回每个像素 0..255 的强度：白色/不透明表示“此处重绘”。
func maskStrength(maskPNG []byte) (*image.NRGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(maskPNG))
	if err != nil {
		return nil, apperr.Wrap("INVALID_INPAINT", "蒙版不是有效的 PNG", err)
	}
	bounds := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	outBounds := out.Bounds()
	draw.Draw(out, outBounds, src, bounds.Min, draw.Src)
	for y := 0; y < outBounds.Dy(); y++ {
		for x := 0; x < outBounds.Dx(); x++ {
			c := out.NRGBAAt(x, y)
			peak := c.R
			if c.G > peak {
				peak = c.G
			}
			if c.B > peak {
				peak = c.B
			}
			// 颜色承载涂抹的量；alpha 对其进行缩放，使
			// 半透明的白色笔触被视为部分重绘。
			strength := uint8(uint16(peak) * uint16(c.A) / 255)
			out.SetNRGBA(x, y, color.NRGBA{R: strength, G: strength, B: strength, A: 255})
		}
	}
	return out, nil
}

// editFit 描述原图放进模型画布时的缩放与留白。
// 画布固定为方形 1024：多数 OpenAI 兼容网关只接受
// 1024×1024 / 512×512 这类固定尺寸，直接发送 32×32 的精灵或
// 1024×768 的地图帧会被判为非法尺寸。
type editFit struct {
	canvas             int
	contentW, contentH int
	offsetX, offsetY   int
	srcW, srcH         int
}

const editCanvasSize = 1024

// fitForEdit 按原图宽高比计算它在画布中的位置；宽图/高图
// 居中留白，不拉伸。
func fitForEdit(w, h int) editFit {
	if w <= 0 || h <= 0 {
		return editFit{canvas: editCanvasSize, contentW: 1, contentH: 1, srcW: 1, srcH: 1}
	}
	scaleW := float64(editCanvasSize) / float64(w)
	scaleH := float64(editCanvasSize) / float64(h)
	scale := math.Min(scaleW, scaleH)
	contentW := max(1, int(math.Round(float64(w)*scale)))
	contentH := max(1, int(math.Round(float64(h)*scale)))
	return editFit{
		canvas:   editCanvasSize,
		contentW: contentW,
		contentH: contentH,
		offsetX:  (editCanvasSize - contentW) / 2,
		offsetY:  (editCanvasSize - contentH) / 2,
		srcW:     w,
		srcH:     h,
	}
}

// placeOnCanvas 把原图放进画布；留白复制最近的边缘像素，
// 避免模型把透明边框当成“需要补画”的区域。
func (f editFit) placeOnCanvas(src *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, f.canvas, f.canvas))
	for y := 0; y < f.canvas; y++ {
		for x := 0; x < f.canvas; x++ {
			out.SetNRGBA(x, y, src.NRGBAAt(f.sourceX(x), f.sourceY(y)))
		}
	}
	return out
}

// placeMaskOnCanvas 同样把蒙版放进画布，留白为“不重绘”（强度 0）。
func (f editFit) placeMaskOnCanvas(strength *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, f.canvas, f.canvas))
	for y := 0; y < f.canvas; y++ {
		for x := 0; x < f.canvas; x++ {
			if !f.inside(x, y) {
				out.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			out.SetNRGBA(x, y, strength.NRGBAAt(f.sourceX(x), f.sourceY(y)))
		}
	}
	return out
}

// cropBack 把生成结果裁回内容区，再缩回原始尺寸，
// 使调用方拿到的尺寸与请求时完全一致。
func (f editFit) cropBack(generated *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, f.srcW, f.srcH))
	for y := 0; y < f.srcH; y++ {
		cy := f.offsetY + (y*f.contentH)/f.srcH
		if cy >= generated.Bounds().Dy() {
			cy = generated.Bounds().Dy() - 1
		}
		for x := 0; x < f.srcW; x++ {
			cx := f.offsetX + (x*f.contentW)/f.srcW
			if cx >= generated.Bounds().Dx() {
				cx = generated.Bounds().Dx() - 1
			}
			out.SetNRGBA(x, y, generated.NRGBAAt(cx, cy))
		}
	}
	return out
}

func (f editFit) inside(x, y int) bool {
	return x >= f.offsetX && y >= f.offsetY &&
		x < f.offsetX+f.contentW && y < f.offsetY+f.contentH
}

func (f editFit) sourceX(x int) int {
	if x < f.offsetX {
		return 0
	}
	sx := ((x - f.offsetX) * f.srcW) / f.contentW
	if sx >= f.srcW {
		sx = f.srcW - 1
	}
	return sx
}

func (f editFit) sourceY(y int) int {
	if y < f.offsetY {
		return 0
	}
	sy := ((y - f.offsetY) * f.srcH) / f.contentH
	if sy >= f.srcH {
		sy = f.srcH - 1
	}
	return sy
}

// decodeNRGBA 把 PNG/JPEG 解码成可写的 NRGBA。
func decodeNRGBA(raw []byte) (*image.NRGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, apperr.Wrap("INVALID_INPAINT", "原图不是有效的图片", err)
	}
	bounds := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(out, out.Bounds(), src, bounds.Min, draw.Src)
	return out, nil
}

// maskForOpenAI 把涂抹的蒙版转换为 OpenAI 的约定：
// 需要编辑的位置透明，其余位置不透明。
func maskForOpenAI(maskPNG []byte) ([]byte, error) {
	strength, err := maskStrength(maskPNG)
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(strength.Bounds())
	for y := 0; y < strength.Bounds().Dy(); y++ {
		for x := 0; x < strength.Bounds().Dx(); x++ {
			painted := strength.NRGBAAt(x, y).R
			out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255 - painted})
		}
	}
	return encodeNRGBA(out)
}

// maskForComfy 采用 ComfyUI LoadImage 的约定：蒙版 = 1 - alpha。
// 因此“要重绘”的位置 alpha 为 0（透明），其余位置 alpha 为 255。
// RGB 仍写白色，便于在编辑器里查看。
func maskForComfy(maskPNG []byte) ([]byte, error) {
	strength, err := maskStrength(maskPNG)
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(strength.Bounds())
	for y := 0; y < strength.Bounds().Dy(); y++ {
		for x := 0; x < strength.Bounds().Dx(); x++ {
			value := strength.NRGBAAt(x, y).R
			out.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255 - value})
		}
	}
	return encodeNRGBA(out)
}

func encodeNRGBA(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, apperr.Wrap("INVALID_INPAINT", "无法编码蒙版", err)
	}
	return buf.Bytes(), nil
}

// encodeImagePNG 把画布图像编码成 PNG，用于上传或回传结果。
func encodeImagePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "无法编码图片", err)
	}
	return buf.Bytes(), nil
}
