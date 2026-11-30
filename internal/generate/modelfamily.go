package generate

import "strings"

// ModelFamily 是从 checkpoint 文件名猜出来的模型家族。
// 内置工作流按 SD1.5 调好；只有明确认出蒸馏/专用模型时才改采样参数，
// 其余一律按 SD1.5 处理。
type ModelFamily string

const (
	FamilyUnknown ModelFamily = ""
	FamilySD15    ModelFamily = "sd15"
	FamilySDXL    ModelFamily = "sdxl"
	FamilyTurbo   ModelFamily = "turbo"
	FamilyFlux    ModelFamily = "flux"
	FamilyQwen    ModelFamily = "qwen"
	// FamilyZImage 是 Z-Image 的扩散模型（常被放进 checkpoints 目录）。
	// 它没有内置 CLIP/VAE，套 SD1.5 图会在 CLIPSetLastLayer 处崩溃。
	FamilyZImage ModelFamily = "zimage"
)

// DetectModelFamily 按文件名里的关键词判断模型家族。
// 先认专用家族（turbo / flux / qwen），再退回通用的大版本判断。
func DetectModelFamily(checkpoint string) ModelFamily {
	name := strings.ToLower(strings.TrimSpace(checkpoint))
	if name == "" {
		return FamilyUnknown
	}
	switch {
	case strings.Contains(name, "z-image"), strings.Contains(name, "z_image"), strings.Contains(name, "zimage"):
		return FamilyZImage
	// SDXL 及常见衍生底模：Illustrious / NoobAI / Pony / Juggernaut。
	case strings.Contains(name, "sdxl"), strings.Contains(name, "sd_xl"),
		strings.Contains(name, "xl-base"), strings.Contains(name, "xl_base"),
		strings.Contains(name, "illustrious"), strings.Contains(name, "noob"),
		strings.Contains(name, "pony"), strings.Contains(name, "juggernaut"):
		return FamilySDXL
	case strings.Contains(name, "turbo"):
		return FamilyTurbo
	case strings.Contains(name, "qwen"):
		return FamilyQwen
	case strings.Contains(name, "flux"):
		return FamilyFlux
	}
	return FamilySD15
}

// pickSD15Checkpoint 返回清单里第一个真正的 SD1.5 checkpoint。
// Z-Image / FLUX / SDXL 的底模不能套 SD1.5 图，自动挑选必须跳过。
func pickSD15Checkpoint(list []string) (string, bool) {
	for _, name := range list {
		if family := DetectModelFamily(name); family != FamilyZImage && family != FamilySDXL {
			return name, true
		}
	}
	return "", false
}

// SamplerTuning 是一组适合某类模型的采样参数。
type SamplerTuning struct {
	Steps     int
	CFG       float64
	Sampler   string
	Scheduler string
}

// TuningFor 返回该家族的采样参数：
//   - 蒸馏/加速模型（Turbo、FLUX）要少步数、低 CFG，否则会糊成一片；
//   - SD1.5 用 DPM++ 2M Karras、28 步、CFG 7；
//   - 认不出的模型也按 SD1.5 处理。
func TuningFor(family ModelFamily) SamplerTuning {
	switch family {
	case FamilySDXL:
		return SamplerTuning{Steps: 28, CFG: 7, Sampler: "dpmpp_2m", Scheduler: "karras"}
	case FamilyTurbo:
		return SamplerTuning{Steps: 8, CFG: 1, Sampler: "euler", Scheduler: "simple"}
	case FamilyFlux:
		return SamplerTuning{Steps: 20, CFG: 1, Sampler: "euler", Scheduler: "simple"}
	case FamilyQwen:
		return SamplerTuning{Steps: 20, CFG: 2.5, Sampler: "euler", Scheduler: "simple"}
	case FamilyZImage:
		return SamplerTuning{Steps: 8, CFG: 1, Sampler: "euler", Scheduler: "simple"}
	default:
		return SamplerTuning{Steps: 28, CFG: 7, Sampler: "dpmpp_2m", Scheduler: "karras"}
	}
}

// NeedsCustomWorkflow 报告该家族是否必须用自定义工作流：
// Qwen-Image 与 FLUX 使用独立的文本编码器节点，内置的
// Checkpoint + CLIPTextEncode 图跑不起来。
func NeedsCustomWorkflow(family ModelFamily) bool {
	return family == FamilyQwen
}
