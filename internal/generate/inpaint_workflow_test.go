package generate

import (
	"encoding/json"
	"testing"
)

// 内置工作流必须自带 IMAGE / MASK 节点，这样本地 ComfyUI 的局部重绘
// 不需要用户自己粘贴带图节点的流程。
func TestPackWorkflowCarriesInpaintNodes(t *testing.T) {
	var graph map[string]any
	if err := json.Unmarshal([]byte(sdxlWorkflow), &graph); err != nil {
		t.Fatalf("pack workflow is not valid JSON: %v", err)
	}
	titles := map[string]bool{}
	for _, raw := range graph {
		node, _ := raw.(map[string]any)
		meta, _ := node["_meta"].(map[string]any)
		if title, ok := meta["title"].(string); ok {
			titles[title] = true
		}
	}
	for _, want := range []string{"IMAGE", "MASK", "CHECKPOINT", "SEED", "PROMPT", "NEGATIVE"} {
		if !titles[want] {
			t.Fatalf("pack workflow is missing the %q node", want)
		}
	}
}

func TestWireInpaintGraphRepointsKSampler(t *testing.T) {
	var graph map[string]any
	if err := json.Unmarshal([]byte(sdxlWorkflow), &graph); err != nil {
		t.Fatalf("pack workflow is not valid JSON: %v", err)
	}
	if err := wireInpaintGraph(graph); err != nil {
		t.Fatalf("wire: %v", err)
	}

	sampler, _ := graph["3"].(map[string]any)
	inputs, _ := sampler["inputs"].(map[string]any)
	if inputs == nil {
		t.Fatal("KSampler has no inputs")
	}
	if ref, ok := inputs["latent_image"].([]any); !ok || ref[0] != "20" {
		t.Fatalf("latent_image = %v, want the VAE encode node", inputs["latent_image"])
	}
	if inputs["denoise"] != float64(1) {
		t.Fatalf("denoise = %v, want 1 for inpainting", inputs["denoise"])
	}

	encoder, _ := graph["20"].(map[string]any)
	if encoder["class_type"] != "VAEEncodeForInpaint" {
		t.Fatalf("node 20 = %v, want VAEEncodeForInpaint", encoder["class_type"])
	}
	enc := encoder["inputs"].(map[string]any)
	if got := enc["pixels"].([]any)[0]; got != "11" {
		t.Fatalf("vae pixels source = %v, want 11 (IMAGE)", got)
	}
	if ref := enc["mask"].([]any); ref[0] != "12" || ref[1] != 1 {
		t.Fatalf("vae mask source = %v, want 12:1 (LoadImage 的 MASK 输出)", ref)
	}
	if got := enc["vae"].([]any)[0]; got != "4" {
		t.Fatalf("vae source = %v, want 4 (CHECKPOINT)", got)
	}
}
