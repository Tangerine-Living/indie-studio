package assets

import (
	"bytes"
	"image"
	"image/png"
	"os"

	"pixelbench/internal/apperr"
	"pixelbench/internal/imageproc"
	"pixelbench/internal/project"
)

// ProcessRequest preserves the legacy flat options JSON; source is not an image algorithm option.
type ProcessRequest struct {
	imageproc.Options
	Source             string `json:"source,omitempty"`
	ExpectedVersion    string `json:"expectedVersion,omitempty"`
	ExpectedSourceHash string `json:"expectedSourceHash,omitempty"`
}

type ProcessInput struct {
	Source       string `json:"source"`
	InputVersion string `json:"inputVersion"`
	SourceHash   string `json:"sourceHash"`
	canvasWidth  int
	canvasHeight int
}

func loadProcessInput(store *project.Store, assetID string, req ProcessRequest) (image.Image, ProcessInput, error) {
	asset, err := store.GetAsset(assetID)
	if err != nil {
		return nil, ProcessInput{}, err
	}
	source := req.Source
	if source == "" {
		source = "current"
	}
	input := ProcessInput{Source: source, InputVersion: asset.CurrentVersion, canvasWidth: asset.Dimensions.W, canvasHeight: asset.Dimensions.H}
	if req.ExpectedSourceHash != "" && req.ExpectedVersion != asset.CurrentVersion {
		return nil, input, apperr.New("PREVIEW_STALE", "素材版本已变化，请重新预览")
	}
	var data []byte
	switch source {
	case "current":
		path, pathErr := assetImagePath(store.Root(), asset)
		if pathErr != nil {
			return nil, input, pathErr
		}
		data, err = os.ReadFile(path)
	case "native":
		var info *NativeSourceInfo
		info, data, err = readNativeSource(store, assetID)
		if err == nil && info == nil {
			return nil, input, apperr.New("NATIVE_SOURCE_MISSING", "此素材没有保存生成原图")
		}
	default:
		return nil, input, apperr.New("INVALID_SOURCE", "未知的图片处理来源")
	}
	if err != nil {
		return nil, input, err
	}
	input.SourceHash = contentHash(data)
	if req.ExpectedSourceHash != "" && req.ExpectedSourceHash != input.SourceHash {
		return nil, input, apperr.New("PREVIEW_STALE", "处理来源已变化，请重新预览")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, input, apperr.Wrap("INVALID_IMAGE", "无法解析处理来源", err)
	}
	return img, input, nil
}

func ProcessAssetRequest(store *project.Store, assetID string, req ProcessRequest) (imageproc.Result, ProcessInput, error) {
	src, input, err := loadProcessInput(store, assetID, req)
	if err != nil {
		return imageproc.Result{}, input, err
	}
	return imageproc.Process(src, req.Options), input, nil
}

func SaveProcessedAssetRequest(store *project.Store, assetID string, req ProcessRequest) (project.Asset, imageproc.Result, error) {
	if req.Source == "native" && req.ExpectedSourceHash == "" {
		return project.Asset{}, imageproc.Result{}, apperr.New("PREVIEW_REQUIRED", "请先预览生成原图的处理结果")
	}
	src, input, err := loadProcessInput(store, assetID, req)
	if err != nil {
		return project.Asset{}, imageproc.Result{}, err
	}
	result := imageproc.Process(src, req.Options)
	var buf bytes.Buffer
	if err = png.Encode(&buf, result.Image); err != nil {
		return project.Asset{}, imageproc.Result{}, apperr.Wrap("IO", "无法编码处理结果", err)
	}
	var expected *string
	if req.ExpectedSourceHash != "" {
		version := input.InputVersion
		expected = &version
	}
	srcW, srcH := src.Bounds().Dx(), src.Bounds().Dy()
	saved, err := saveVersionChecked(store, assetID, buf.Bytes(), "postprocess", func(meta *VersionMeta) {
		meta.Process = &PostProcessMeta{Options: result.Options, Palette: result.Colors, Seam: result.Seam, Grid: result.Grid, Stats: result.Stats, Source: input.Source, SourceHash: input.SourceHash, InputVersion: input.InputVersion}
	}, func(asset *project.Asset) {
		if input.Source == "native" {
			// Pivot belongs to the current adopted/edited canvas, not to the native image.
			asset.Pivot = scalePivot(asset.Pivot, input.canvasWidth, input.canvasHeight, result)
		} else {
			asset.Pivot = scalePivot(asset.Pivot, srcW, srcH, result)
		}
	}, expected)
	if err != nil {
		return project.Asset{}, imageproc.Result{}, err
	}
	return saved, result, nil
}
