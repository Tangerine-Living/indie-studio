package generate

import (
	"fmt"
	"math"
	"strings"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

// JobState 是一个生成任务的生命周期。
type JobState string

// 任务状态。
const (
	JobQueued   JobState = "queued"
	JobRunning  JobState = "running"
	JobDone     JobState = "done"
	JobFailed   JobState = "failed"
	JobCanceled JobState = "canceled"
)

// 任务模式。
const (
	JobModeGenerate = "generate"
	JobModeInpaint  = "inpaint"
)

// JobRequest 是生成界面提交的内容。
type JobRequest struct {
	Provider         string `json:"provider"`
	Prompt           string `json:"prompt"`
	NegativePrompt   string `json:"negativePrompt"`
	PreparedPromptID string `json:"preparedPromptId,omitempty"`
	// PromptsPrepared 只能由后端消费准备记录后设置，不接受前端 JSON。
	PromptsPrepared bool   `json:"-"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	Count           int    `json:"count"`
	Seed            int64  `json:"seed"`
	AssetType       string `json:"assetType"`
	Name            string `json:"name"`
	// MapID/MapPurpose 让从该任务采纳的素材能回流到
	// 提出请求的地图（地块图集、道具或特效）。
	MapID             string `json:"mapId,omitempty"`
	MapPurpose        string `json:"mapPurpose,omitempty"`
	MapTop            int    `json:"mapTop,omitempty"`
	MapRight          int    `json:"mapRight,omitempty"`
	MapBottom         int    `json:"mapBottom,omitempty"`
	MapLeft           int    `json:"mapLeft,omitempty"`
	StitchWorkspaceID string `json:"stitchWorkspaceId,omitempty"`
	StitchBlockID     string `json:"stitchBlockId,omitempty"`
	StitchRevision    int    `json:"stitchRevision"`
	// Mode 取值为 "generate"（默认）或 "inpaint"（蒙版局部重绘）。
	Mode string `json:"mode,omitempty"`
	// TargetAssetID 是局部重绘任务所精修的素材。
	TargetAssetID string `json:"targetAssetId,omitempty"`
	// BaseImage 是局部重绘任务使用的 PNG data URL。
	BaseImage string `json:"baseImage,omitempty"`
	// Mask 是局部重绘任务使用的 PNG data URL。
	Mask string `json:"mask,omitempty"`
	// ReferenceImage 是文生图可选附加的参考图 PNG data URL。
	ReferenceImage string `json:"referenceImage,omitempty"`
	// ReferenceWeight 是 IP-Adapter 的权重；0 视为未设置取默认 0.7。
	ReferenceWeight float64 `json:"referenceWeight,omitempty"`
	// ImageName、MaskName 与 ReferenceName 是本次运行上传到 ComfyUI 的文件名。
	ImageName     string `json:"-"`
	MaskName      string `json:"-"`
	ReferenceName string `json:"-"`
}

func clampInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// normalize 把尺寸对齐到 8 的倍数（潜空间模型），并对数量做限制。
func (r JobRequest) normalize(defaultProvider string) (JobRequest, error) {
	out := r
	out.Prompt = strings.TrimSpace(r.Prompt)
	out.NegativePrompt = strings.TrimSpace(r.NegativePrompt)
	out.Name = strings.TrimSpace(r.Name)
	out.MapID = strings.TrimSpace(r.MapID)
	out.MapPurpose = strings.TrimSpace(r.MapPurpose)
	out.StitchWorkspaceID = strings.TrimSpace(r.StitchWorkspaceID)
	out.StitchBlockID = strings.TrimSpace(r.StitchBlockID)
	if out.MapPurpose == "stitch" {
		if !project.ValidID(out.MapID) || !project.ValidID(out.StitchWorkspaceID) || !project.ValidID(out.StitchBlockID) || out.StitchRevision < 0 {
			return out, apperr.New("INVALID_MAP_STITCH", "拼接任务缺少有效的地图、工作区、区块或版本")
		}
		if r.Width < 64 || r.Width > 2048 || r.Height < 64 || r.Height > 2048 || r.Width%8 != 0 || r.Height%8 != 0 {
			return out, apperr.New("INVALID_MAP_STITCH", "拼接任务尺寸必须与模板一致且处于 64 到 2048 像素之间")
		}
	}
	out.Provider = strings.ToLower(strings.TrimSpace(r.Provider))
	if out.Provider == "" {
		out.Provider = defaultProvider
	}
	if out.Provider == "" {
		out.Provider = ProviderComfyUI
	}
	if out.Prompt == "" {
		return out, apperr.New("INVALID_PROMPT", "请先填写提示词")
	}
	if out.Width <= 0 {
		out.Width = 512
	}
	if out.Height <= 0 {
		out.Height = 512
	}
	out.Width = (clampInt(out.Width, 64, 2048) / 8) * 8
	out.Height = (clampInt(out.Height, 64, 2048) / 8) * 8
	out.Count = clampInt(out.Count, 1, 4)
	out.Mode = strings.ToLower(strings.TrimSpace(r.Mode))
	if out.Mode == "" {
		out.Mode = JobModeGenerate
	}
	if out.Mode != JobModeGenerate && out.Mode != JobModeInpaint {
		return out, apperr.New("INVALID_MODE", "未知的生成模式").WithDetail(out.Mode)
	}
	switch out.Mode {
	case JobModeInpaint:
		if strings.TrimSpace(out.BaseImage) == "" || strings.TrimSpace(out.Mask) == "" {
			return out, apperr.New("INVALID_INPAINT", "局部重绘需要原图与蒙版")
		}
		if len(out.BaseImage) > 16<<20 || len(out.Mask) > 8<<20 {
			return out, apperr.New("INVALID_INPAINT", "局部重绘的原图或蒙版过大")
		}
		out.Count = 1
		// 局部重绘清空参考图字段。
		out.ReferenceImage = ""
		out.ReferenceWeight = 0
	default:
		// generate 模式：保留参考图并归一化 weight。
		if strings.TrimSpace(out.ReferenceImage) != "" {
			if len(out.ReferenceImage) > 16<<20 {
				return out, apperr.New("INVALID_REFERENCE", "参考图过大")
			}
			weight, err := normalizeReferenceWeight(r.ReferenceWeight)
			if err != nil {
				return out, err
			}
			out.ReferenceWeight = weight
		} else {
			out.ReferenceWeight = 0
		}
		out.BaseImage = ""
		out.Mask = ""
		out.TargetAssetID = ""
	}
	out.TargetAssetID = strings.TrimSpace(out.TargetAssetID)
	return out, nil
}

// defaultReferenceWeight 是参考图未显式指定权重时的默认值。
const defaultReferenceWeight = 0.7

// normalizeReferenceWeight 校验参考图 IP-Adapter 权重：0 视为未设置并回退到
// 默认值 0.7；其余必须落在 0.05..1.5 之间，拒绝 NaN、Inf 与越界值。
func normalizeReferenceWeight(value float64) (float64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, apperr.New("INVALID_REFERENCE", "参考图权重无效")
	}
	if value == 0 {
		return defaultReferenceWeight, nil
	}
	if value < 0.05 || value > 1.5 {
		return 0, apperr.New("INVALID_REFERENCE", "参考图权重需在 0.05 到 1.5 之间").
			WithDetail(fmt.Sprint(value))
	}
	return value, nil
}

// JobImage 是一张已保存的结果图片。
type JobImage struct {
	Index  int    `json:"index"`
	File   string `json:"file"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Source* 可选，记录与成品配对的未缩放 PNG 及其原字节 SHA-256。
	SourceFile   string `json:"sourceFile,omitempty"`
	SourceWidth  int    `json:"sourceWidth,omitempty"`
	SourceHeight int    `json:"sourceHeight,omitempty"`
	SourceHash   string `json:"sourceHash,omitempty"`
	SourceNode   string `json:"sourceNode,omitempty"`
	// AdoptedAssetID 记录该结果被保存为哪个素材，便于界面
	// 显示为已采纳，而不是再提供重复副本。
	AdoptedAssetID string `json:"adoptedAssetId,omitempty"`
}

// Job 是一次生成请求的持久化状态。
type Job struct {
	ID       string   `json:"id"`
	Provider string   `json:"provider"`
	State    JobState `json:"state"`
	Progress int      `json:"progress"`
	Stage    string   `json:"stage"`
	// Model 是本次任务真正使用的模型名（解析后的 checkpoint / UNet /
	// 云模型），供任务卡片展示；排队阶段为空。
	Model             string     `json:"model,omitempty"`
	Prompt            string     `json:"prompt"`
	NegativePrompt    string     `json:"negativePrompt"`
	PromptsPrepared   bool       `json:"promptsPrepared,omitempty"`
	Width             int        `json:"width"`
	Height            int        `json:"height"`
	Count             int        `json:"count"`
	Seed              int64      `json:"seed"`
	AssetType         string     `json:"assetType"`
	Name              string     `json:"name"`
	MapID             string     `json:"mapId,omitempty"`
	MapPurpose        string     `json:"mapPurpose,omitempty"`
	MapTop            int        `json:"mapTop,omitempty"`
	MapRight          int        `json:"mapRight,omitempty"`
	MapBottom         int        `json:"mapBottom,omitempty"`
	MapLeft           int        `json:"mapLeft,omitempty"`
	StitchWorkspaceID string     `json:"stitchWorkspaceId,omitempty"`
	StitchBlockID     string     `json:"stitchBlockId,omitempty"`
	StitchRevision    int        `json:"stitchRevision"`
	Mode              string     `json:"mode,omitempty"`
	TargetAssetID     string     `json:"targetAssetId,omitempty"`
	BaseImage         string     `json:"baseImage,omitempty"`
	Mask              string     `json:"mask,omitempty"`
	ReferenceImage    string     `json:"referenceImage,omitempty"`
	ReferenceWeight   float64    `json:"referenceWeight,omitempty"`
	Error             string     `json:"error,omitempty"`
	Images            []JobImage `json:"images"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

func (j *Job) clone() Job {
	out := *j
	out.Images = append([]JobImage(nil), j.Images...)
	return out
}
