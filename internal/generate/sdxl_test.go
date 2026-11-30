package generate

import (
	"encoding/json"
	"testing"
)

func TestSDXLWorkflowWiring(t *testing.T) {
	out, err := rewriteWorkflow(sdxlWorkflow, JobRequest{
		Prompt: "pixel art harbor town", NegativePrompt: "blurry",
		Width: 1024, Height: 768, Count: 1, Seed: 7,
	}, &ProfileBindings{})
	if err != nil {
		t.Fatalf("rewriteWorkflow: %v", err)
	}
	var graph map[string]struct {
		Class  string         `json:"class_type"`
		Inputs map[string]any `json:"inputs"`
	}
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	if graph["4"].Inputs["ckpt_name"] != "illustriousXL_v01.safetensors" {
		if graph["4"].Inputs["ckpt_name"] != FixedSDXLCheckpoint {
			t.Fatalf("checkpoint = %v, want fixed %q", graph["4"].Inputs["ckpt_name"], FixedSDXLCheckpoint)
		}
	}
	// 采样画布固定 1024 原生尺寸，再由 DOWNSCALE 缩到请求大小。
	if graph["5"].Inputs["width"] != float64(1024) || graph["5"].Inputs["height"] != float64(1024) {
		t.Fatalf("latent size = %v×%v", graph["5"].Inputs["width"], graph["5"].Inputs["height"])
	}
	if graph["16"].Inputs["width"] != float64(1024) || graph["16"].Inputs["height"] != float64(768) {
		t.Fatalf("downscale = %v×%v", graph["16"].Inputs["width"], graph["16"].Inputs["height"])
	}
	// rewriteWorkflow 使用 UseNumber 解码；移除空 LoRA 后必须分别保留
	// MODEL 输出 0 与 CLIP 输出 1，不能把 CLIP 接成 MODEL。
	if _, exists := graph["10"]; exists {
		t.Fatal("empty LoRA loader must be removed")
	}
	clip, _ := graph["13"].Inputs["clip"].([]any)
	if len(clip) != 2 || clip[0] != "4" || clip[1] != float64(1) {
		t.Fatalf("CLIP source = %v, want [4 1] (CLIP, not MODEL)", clip)
	}
	model, _ := graph["3"].Inputs["model"].([]any)
	if len(model) != 2 || model[0] != "4" || model[1] != float64(0) {
		t.Fatalf("sampler model source = %v, want [4 0]", model)
	}
	sampler := graph["3"].Inputs
	if sampler["steps"] != float64(28) || sampler["cfg"] != float64(7) || sampler["sampler_name"] != "dpmpp_2m" {
		t.Fatalf("sampler tuning = %+v", sampler)
	}
	if graph["6"].Inputs["text"] != "pixel art harbor town" || graph["7"].Inputs["text"] != "blurry" {
		t.Fatalf("prompts = %v / %v", graph["6"].Inputs["text"], graph["7"].Inputs["text"])
	}
	// 内置图不含 SD1.5 的二次放大节点。
	for _, id := range []string{"14", "15"} {
		if _, ok := graph[id]; ok {
			t.Fatalf("SDXL graph must not contain hi-res node %s", id)
		}
	}
}

func TestPickSDXLCheckpointSkipsOtherFamilies(t *testing.T) {
	list := []string{"v1-5-pruned-emaonly.safetensors", "z_image_turbo_int8_convrot.safetensors", "illustriousXL_v01.safetensors"}
	if got, ok := pickSDXLCheckpoint(list); !ok || got != "illustriousXL_v01.safetensors" {
		t.Fatalf("pickSDXLCheckpoint = %q (ok=%v)", got, ok)
	}
	if _, ok := pickSDXLCheckpoint([]string{"v1-5-pruned-emaonly.safetensors", "z_image_turbo_bf16.safetensors"}); ok {
		t.Fatal("SD1.5 / Z-Image checkpoints must not be picked as SDXL")
	}
}

// ipadapterNode 组装 objectInfo 里的枚举输入（测试专用）。
func ipadapterNode(input string, values []string) objectNode {
	raw, _ := json.Marshal([]any{values})
	return objectNode{Input: objectInput{Required: map[string]json.RawMessage{input: raw}}}
}

func TestReferenceAdapterIsFixedSDXL(t *testing.T) {
	info := objectInfo{
		"IPAdapterAdvanced":    objectNode{},
		"IPAdapterModelLoader": ipadapterNode("ipadapter_file", []string{sdxlReferenceAdapter}),
		"CLIPVisionLoader":     ipadapterNode("clip_name", []string{referenceVision}),
	}
	models, err := detectIPAdapterModels(info, EngineSDXL, FixedSDXLCheckpoint)
	if err != nil {
		t.Fatal(err)
	}
	if models.ipadapter != sdxlReferenceAdapter || models.clipVision != referenceVision {
		t.Fatalf("adapter = %+v", models)
	}
	// 缺少固定适配器必须报错，不能静默换权重。
	if _, err := detectIPAdapterModels(objectInfo{
		"IPAdapterAdvanced":    objectNode{},
		"IPAdapterModelLoader": ipadapterNode("ipadapter_file", []string{"other.safetensors"}),
		"CLIPVisionLoader":     ipadapterNode("clip_name", []string{referenceVision}),
	}, EngineSDXL, FixedSDXLCheckpoint); err == nil {
		t.Fatal("missing fixed adapter must fail")
	}
}
