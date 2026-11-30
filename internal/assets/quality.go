package assets

import (
	"fmt"

	"pixelbench/internal/imageproc"
	"pixelbench/internal/project"
)

// 质量阈值。它们被刻意设置得宽松：重点是在明显的 "AI 贴纸"
// 进入地图之前将其暴露出来，而不是规范风格。
const (
	QualityMaxColors   = 96
	QualityDeadBlack   = 2.0
	QualityDarkShare   = 0.50
	QualityLightShare  = 0.50
	QualityGridWarnAt  = 2
	qualityColorLabel  = "色数 %d（建议 ≤ 76）"
	qualityAlphaLabel  = "%d 个半透明像素"
	qualityBlackLabel  = "死黑 %.1f%%（建议 ≤ 2%%）"
	qualityDarkLabel   = "深色底轮廓可读 %.0f%%"
	qualityLightLabel  = "浅色底轮廓可读 %.0f%%"
	qualityGridMessage = "还没按 %d× 网格重建"
)

// AssetQuality 是素材当前所展示图片的审查卡片：
// 包含像素画处理会关注的各项数值，以及
// 值得修复的具体问题。
type AssetQuality struct {
	Version   string                  `json:"version"`
	Stats     imageproc.PixelStats    `json:"stats"`
	Grid      imageproc.PixelGrid     `json:"grid"`
	Backdrops imageproc.BackdropCheck `json:"backdrops"`
	Issues    []string                `json:"issues"`
}

// Clean 报告是否没有发现任何需要处理的问题。
func (q AssetQuality) Clean() bool { return len(q.Issues) == 0 }

// InspectAsset 测量素材当前的图片。它不会写入任何内容，
// 因此在打开卡片时调用是安全的。
func InspectAsset(store *project.Store, assetID string) (AssetQuality, error) {
	asset, err := store.GetAsset(assetID)
	if err != nil {
		return AssetQuality{}, err
	}
	image, _, err := LoadAssetImage(store, assetID)
	if err != nil {
		return AssetQuality{}, err
	}
	quality := AssetQuality{
		Version:   asset.CurrentVersion,
		Stats:     imageproc.AnalyzeStats(image),
		Grid:      imageproc.DetectGrid(image),
		Backdrops: imageproc.CheckBackdrops(image),
	}
	quality.Issues = qualityIssues(quality)
	return quality, nil
}

func qualityIssues(quality AssetQuality) []string {
	stats := quality.Stats
	issues := make([]string, 0, 4)
	if stats.Colors > QualityMaxColors {
		issues = append(issues, fmt.Sprintf(qualityColorLabel, stats.Colors))
	}
	if stats.SemiAlpha > 0 {
		issues = append(issues, fmt.Sprintf(qualityAlphaLabel, stats.SemiAlpha))
	}
	if stats.DeadBlackPct > QualityDeadBlack {
		issues = append(issues, fmt.Sprintf(qualityBlackLabel, stats.DeadBlackPct))
	}
	if quality.Grid.Scale >= QualityGridWarnAt {
		issues = append(issues, fmt.Sprintf(qualityGridMessage, quality.Grid.Scale))
	}
	if stats.Opaque > 0 {
		if quality.Backdrops.DarkShare < QualityDarkShare {
			issues = append(issues, fmt.Sprintf(qualityDarkLabel, quality.Backdrops.DarkShare*100))
		}
		if quality.Backdrops.LightShare < QualityLightShare {
			issues = append(issues, fmt.Sprintf(qualityLightLabel, quality.Backdrops.LightShare*100))
		}
	}
	return issues
}
