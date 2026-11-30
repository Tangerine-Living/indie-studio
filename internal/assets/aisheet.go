package assets

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/imageproc"
	"pixelbench/internal/project"
)

// AISheetOptions 描述如何将一张 AI 图片切成干净、
// 锁定调色板的精灵表。AI 会按网格帧生成；每个格子都会执行抠底、
// 裁边、按同一缩放系数缩放并底部居中对齐，因此
// 精灵在帧之间不会抖动。
type AISheetOptions struct {
	Name      string `json:"name"`
	AssetType string `json:"assetType"`
	Columns   int    `json:"columns"`
	Rows      int    `json:"rows"`
	// Margin 是源图片的外边距；Gutter 是相邻格子之间的间距。
	// 两者均以源图像素为单位。
	Margin int `json:"margin"`
	Gutter int `json:"gutter"`
	// Inset 会从每个格子的四边裁掉像素，用于去除生成的网格线
	// 或每个格子内部的装饰边框。
	Inset         int      `json:"inset"`
	FrameSize     int      `json:"frameSize"`
	FPS           int      `json:"fps"`
	Tags          []string `json:"tags"`
	PaletteID     string   `json:"paletteId"`
	MaxColors     int      `json:"maxColors"`
	Outline       bool     `json:"outline"`
	KeyBackground bool     `json:"keyBackground"`
	Provider      string   `json:"provider"`
	Seed          int64    `json:"seed"`
}

const (
	maxAISheetFrames    = 64
	minAISheetFrameSize = 8
	maxAISheetFrameSize = 512
)

func clampAISheet(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

func (o AISheetOptions) normalized() (AISheetOptions, error) {
	o.Name = strings.TrimSpace(o.Name)
	o.AssetType = strings.ToLower(strings.TrimSpace(o.AssetType))
	if o.AssetType == "" {
		o.AssetType = project.AssetSprite
	}
	o.Columns = clampAISheet(o.Columns, 1, 16)
	o.Rows = clampAISheet(o.Rows, 1, 16)
	if o.Columns*o.Rows > maxAISheetFrames {
		return o, apperr.New("INVALID_SHEET", "一张精灵表最多 64 帧")
	}
	o.Margin = clampAISheet(o.Margin, 0, 512)
	o.Gutter = clampAISheet(o.Gutter, 0, 256)
	o.Inset = clampAISheet(o.Inset, 0, 64)
	o.FrameSize = clampAISheet(o.FrameSize, minAISheetFrameSize, maxAISheetFrameSize)
	o.FPS = clampAISheet(o.FPS, 1, 60)
	o.MaxColors = clampAISheet(o.MaxColors, 2, 64)
	o.Tags = normalizeTags(o.Tags)
	return o, nil
}

// CreateAISheet 将 src 切成 opts.Columns×opts.Rows 个格子，用像素级完美
// 处理链清理每一帧，并将结果保存为动画素材。
// 合成失败时不会写入任何内容。
func CreateAISheet(store *project.Store, src []byte, raw AISheetOptions) (project.Asset, error) {
	opts, err := raw.normalized()
	if err != nil {
		return project.Asset{}, err
	}
	if len(src) == 0 {
		return project.Asset{}, apperr.New("INVALID_SHEET", "生成结果为空")
	}
	if len(src) > MaxVersionBytes {
		return project.Asset{}, apperr.New("INVALID_SHEET", "生成结果超过 32 MB")
	}
	decoded, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return project.Asset{}, apperr.New("INVALID_SHEET", "生成结果不是有效的 PNG")
	}
	img := toNRGBA(decoded)
	if opts.KeyBackground {
		img = imageproc.RemoveBorderBackground(img, 32)
	}
	if img.Bounds().Dx() < opts.Columns || img.Bounds().Dy() < opts.Rows {
		return project.Asset{}, apperr.New("INVALID_SHEET", "生成图太小，无法切成指定行列")
	}

	imgW, imgH := img.Bounds().Dx(), img.Bounds().Dy()
	availableW := imgW - 2*opts.Margin - (opts.Columns-1)*opts.Gutter
	availableH := imgH - 2*opts.Margin - (opts.Rows-1)*opts.Gutter
	if availableW <= 0 || availableH <= 0 || availableW/opts.Columns < 4 || availableH/opts.Rows < 4 {
		return project.Asset{}, apperr.New("INVALID_SHEET", "边距/格间距过大，切不出有效格子")
	}
	count := opts.Columns * opts.Rows
	if count > maxAISheetFrames {
		return project.Asset{}, apperr.New("INVALID_SHEET", "一张精灵表最多 64 帧")
	}
	trimmed := make([]*image.NRGBA, count)
	maxW, maxH := 1, 1
	for index := 0; index < count; index++ {
		// 将剩余像素均匀分配，而不是在图片尺寸无法被网格整除时
		// 丢弃右侧/底部的一条边。
		x0, y0, x1, y1 := sheetCellRect(
			index%opts.Columns, index/opts.Columns, opts.Columns, opts.Rows,
			imgW, imgH, opts.Margin, opts.Gutter,
		)
		x0 += opts.Inset
		y0 += opts.Inset
		x1 -= opts.Inset
		y1 -= opts.Inset
		if x1-x0 < 4 || y1-y0 < 4 {
			return project.Asset{}, apperr.New("INVALID_SHEET", "格内缩过大，切不出有效格子")
		}
		cell := image.NewNRGBA(image.Rect(0, 0, x1-x0, y1-y0))
		draw.Draw(cell, cell.Bounds(), img, image.Pt(x0, y0), draw.Src)
		trimmed[index] = cropOpaque(cell)
		if w, h := trimmed[index].Bounds().Dx(), trimmed[index].Bounds().Dy(); w > 0 && h > 0 {
			if w > maxW {
				maxW = w
			}
			if h > maxH {
				maxH = h
			}
		}
	}

	// 所有帧共用同一缩放系数可保持相对尺寸稳定；最大的一帧
	// 决定目标框尺寸。
	scale := float64(opts.FrameSize) / float64(maxW)
	if float64(opts.FrameSize)/float64(maxH) < scale {
		scale = float64(opts.FrameSize) / float64(maxH)
	}
	colors := paletteColors(store, opts.PaletteID)
	if len(colors) == 0 {
		// 所有帧必须共用同一调色板，否则自动提取会让每帧各自拥有
		// 自己的颜色，导致动画闪烁。
		colors = imageproc.ExtractPaletteFor(trimmed, opts.MaxColors)
	}
	frames := make([]*image.NRGBA, count)
	for index, cell := range trimmed {
		if cell.Bounds().Dx() == 0 || cell.Bounds().Dy() == 0 {
			frames[index] = image.NewNRGBA(image.Rect(0, 0, 0, 0))
			continue
		}
		w := clampAISheet(int(math.Round(float64(cell.Bounds().Dx())*scale)), 1, opts.FrameSize)
		h := clampAISheet(int(math.Round(float64(cell.Bounds().Dy())*scale)), 1, opts.FrameSize)
		processed := imageproc.Process(cell, imageproc.Options{
			Width:          w,
			Height:         h,
			MaxColors:      opts.MaxColors,
			Colors:         colors,
			AlphaThreshold: 128,
			Cleanup:        true,
			Outline:        opts.Outline,
			// 空字符串表示共用调色板中最暗的颜色。
			OutlineColor: "",
		})
		frames[index] = processed.Image
	}

	// 帧已裁剪到内容边界，因此描边会让每边各增加一像素；
	// 画布尺寸会预留出这条边框。
	canvasW := opts.FrameSize + 2
	canvasH := opts.FrameSize + 2
	sheet := image.NewNRGBA(image.Rect(0, 0, canvasW*opts.Columns, canvasH*opts.Rows))
	for index, frame := range frames {
		if frame.Bounds().Dx() == 0 || frame.Bounds().Dy() == 0 {
			continue
		}
		col, row := index%opts.Columns, index/opts.Columns
		fw, fh := frame.Bounds().Dx(), frame.Bounds().Dy()
		x := col*canvasW + (canvasW-fw)/2
		y := row*canvasH + (canvasH - fh) - 1
		if y < row*canvasH {
			y = row * canvasH
		}
		draw.Draw(sheet, image.Rect(x, y, x+fw, y+fh), frame, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, sheet); err != nil {
		return project.Asset{}, apperr.Wrap("IO", "无法编码精灵表", err)
	}

	info := AnimationInfo{
		FrameWidth:  canvasW,
		FrameHeight: canvasH,
		FrameCount:  count,
		Columns:     opts.Columns,
		Rows:        opts.Rows,
		FPS:         opts.FPS,
		Loop:        true,
		Tags:        opts.Tags,
	}
	now := time.Now().UTC()
	label := opts.Name
	if label == "" {
		label = "AI 精灵表"
	}
	tags := append([]string{"generated", "AI"}, opts.Tags...)
	skeleton := project.Asset{
		SchemaVersion: project.SchemaVersion,
		Name:          label,
		Type:          opts.AssetType,
		Tags:          tags,
		Status:        project.AssetDraft,
		Dimensions:    project.Dimensions{W: canvasW, H: canvasH},
		Pivot:         project.Point{X: canvasW / 2, Y: canvasH - 1},
		PaletteID:     opts.PaletteID,
		License:       "generated",
		Source: project.AssetSource{
			Kind:     "generated",
			Provider: opts.Provider,
			Workflow: "ai-sheet",
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	saved, err := store.SaveAsset(skeleton)
	if err != nil {
		return project.Asset{}, err
	}
	asset, err := SaveSheet(store, saved.ID, buf.Bytes(), info)
	if err != nil {
		// 保持项目整洁：这个骨架没有可用的帧。
		_ = store.DeleteAsset(saved.ID)
		return project.Asset{}, err
	}
	return asset, nil
}

// sheetCellRect 将网格中的一格映射到源像素，排除外边距
// 和格子之间的间隔。剩余像素会分摊到各格，
// 因此右侧/底部边缘不会被丢弃。
func sheetCellRect(
	col, row, columns, rows, imgW, imgH, margin, gutter int,
) (x0, y0, x1, y1 int) {
	availableW := imgW - 2*margin - (columns-1)*gutter
	availableH := imgH - 2*margin - (rows-1)*gutter
	if availableW < 1 || availableH < 1 || columns < 1 || rows < 1 {
		return 0, 0, 0, 0
	}
	x0 = margin + col*availableW/columns + col*gutter
	x1 = margin + (col+1)*availableW/columns + col*gutter
	y0 = margin + row*availableH/rows + row*gutter
	y1 = margin + (row+1)*availableH/rows + row*gutter
	return x0, y0, x1, y1
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func cropOpaque(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// 与处理链的 alpha 阈值保持一致，这样半透明的边缘光晕
			// 就不会撑大帧的边界框或影响共用的缩放系数。
			if src.NRGBAAt(x, y).A < 128 {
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
	if minX > maxX || minY > maxY {
		return image.NewNRGBA(image.Rect(0, 0, 0, 0))
	}
	out := image.NewNRGBA(image.Rect(0, 0, maxX-minX+1, maxY-minY+1))
	draw.Draw(out, out.Bounds(), src, image.Pt(minX, minY), draw.Src)
	return out
}

func paletteColors(store *project.Store, id string) []string {
	if id == "" {
		return nil
	}
	palettes, err := store.ListPalettes()
	if err != nil {
		return nil
	}
	for _, palette := range palettes {
		if palette.ID == id {
			return palette.Colors
		}
	}
	return nil
}
