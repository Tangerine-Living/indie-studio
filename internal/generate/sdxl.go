package generate

import "pixelbench/internal/apperr"

// SDXLName 是内置 SDXL 模板的名字，出现在任务列表与错误信息里。
const SDXLName = "SDXL（内置）"

// FixedSDXLCheckpoint 是产品内置且固定的本地底模；不读取服务器
// 上的模型列表，也不允许换成其他 checkpoint。
const FixedSDXLCheckpoint = "sd_xl_base_1.0.safetensors"

// sdxlWorkflow 是只用 ComfyUI 原生节点的 SDXL 文生图：1024×1024、
// 28 步、CFG 7、DPM++ 2M Karras。SDXL 在 1024 原生分辨率下质量最好，
// 因此不再走 SD1.5 的二次放大。CLIP Skip -2 对社区常见的
// Illustrious / NoobAI 等底模也安全。
//
// 与内置 SD1.5 包一样，模型文件名不写死，由生成档案或服务器的
// 已装列表注入；未配置 LoRA 时对应节点会被移除。
const sdxlWorkflow = `{
  "3": {
    "class_type": "KSampler",
    "_meta": { "title": "SEED" },
    "inputs": {
      "seed": 42, "steps": 28, "cfg": 7, "sampler_name": "dpmpp_2m",
      "scheduler": "karras", "denoise": 1,
      "model": ["10", 0], "positive": ["6", 0], "negative": ["7", 0], "latent_image": ["5", 0]
    }
  },
  "4": {
    "class_type": "CheckpointLoaderSimple",
    "_meta": { "title": "CHECKPOINT" },
    "inputs": { "ckpt_name": "sd_xl_base_1.0.safetensors" }
  },
  "10": {
    "class_type": "LoraLoader",
    "_meta": { "title": "LORA" },
    "inputs": {
      "lora_name": "", "strength_model": 0.8, "strength_clip": 0.8,
      "model": ["4", 0], "clip": ["4", 1]
    }
  },
  "13": {
    "class_type": "CLIPSetLastLayer",
    "_meta": { "title": "CLIPSKIP" },
    "inputs": { "stop_at_clip_layer": -2, "clip": ["10", 1] }
  },
  "5": {
    "class_type": "EmptyLatentImage",
    "_meta": { "title": "SIZE" },
    "inputs": { "width": 1024, "height": 1024, "batch_size": 1 }
  },
  "6": {
    "class_type": "CLIPTextEncode",
    "_meta": { "title": "PROMPT" },
    "inputs": { "text": "", "clip": ["13", 0] }
  },
  "7": {
    "class_type": "CLIPTextEncode",
    "_meta": { "title": "NEGATIVE" },
    "inputs": { "text": "", "clip": ["13", 0] }
  },
  "8": {
    "class_type": "VAEDecode",
    "inputs": { "samples": ["3", 0], "vae": ["4", 2] }
  },
  "16": {
    "class_type": "ImageScale",
    "_meta": { "title": "DOWNSCALE" },
    "inputs": { "upscale_method": "nearest-exact", "crop": "disabled", "width": 1024, "height": 1024, "image": ["8", 0] }
  },
  "9": {
    "class_type": "SaveImage",
    "_meta": { "title": "PIXELBENCH_RESULT" },
    "inputs": { "filename_prefix": "indie-studio", "images": ["16", 0] }
  },
  "17": {
    "class_type": "SaveImage",
    "_meta": { "title": "PIXELBENCH_SOURCE" },
    "inputs": { "filename_prefix": "indie-studio-source", "images": ["8", 0] }
  },
  "11": {
    "class_type": "LoadImage",
    "_meta": { "title": "IMAGE" },
    "inputs": { "image": "" }
  },
  "12": {
    "class_type": "LoadImage",
    "_meta": { "title": "MASK" },
    "inputs": { "image": "" }
  }
}`

// BuiltinSDXLWorkflow 返回内置 SDXL 图，依赖检查与真实执行共用同一份。
func BuiltinSDXLWorkflow() string { return sdxlWorkflow }

// pickSDXLCheckpoint 返回清单里第一个 SDXL 家族 checkpoint。
// SD1.5 / Z-Image 的扩散模型不能套 SDXL 图。
func pickSDXLCheckpoint(list []string) (string, bool) {
	for _, name := range list {
		if DetectModelFamily(name) == FamilySDXL {
			return name, true
		}
	}
	return "", false
}

// sdxlCheckpointError 给出可执行的补模型提示。
func sdxlCheckpointError() error {
	return apperr.New("PROVIDER_MODEL", "服务器上没有可用的 SDXL checkpoint").
		WithDetail("在「设置 → 本地 ComfyUI」里一键下载 SDXL 底模，或把 SDXL / Illustrious / NoobAI 模型放进 models/checkpoints 后刷新模型列表。")
}
