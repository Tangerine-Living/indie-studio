package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pixelbench/internal/apperr"
)

// 本地生成固定使用内置 SDXL：参考图始终可用，且规划不读取模型清单。
func TestLocalReferencePolicyFixedSDXL(t *testing.T) {
	if !localReferenceSupport(EngineSDXL, FixedSDXLCheckpoint) {
		t.Fatal("fixed SDXL must support reference images")
	}
}

func TestPlanAlwaysUsesFixedSDXLModel(t *testing.T) {
	objectInfoCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/system_stats":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []map[string]any{{"vram_total": 17 << 30}}})
		case "/object_info":
			objectInfoCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	m := NewManager(func() Settings { return Settings{Comfy: ComfyConfig{BaseURL: server.URL}} }, nil, nil)
	defer m.Close()
	model, err := m.PreviewModel(context.Background(), JobRequest{
		Prompt: "coastal village", ReferenceImage: dataURL(tinyPNG(t)), ReferenceWeight: .8,
	})
	if err != nil {
		t.Fatal(err)
	}
	if model != FixedSDXLCheckpoint {
		t.Fatalf("model = %q, want fixed %q", model, FixedSDXLCheckpoint)
	}
	plain, err := m.PreviewModel(context.Background(), JobRequest{Prompt: "coastal village"})
	if err != nil || plain != FixedSDXLCheckpoint {
		t.Fatalf("plain model = %q err=%v", plain, err)
	}
	if objectInfoCalls != 0 {
		t.Fatalf("planning must not read the model list, got %d /object_info calls", objectInfoCalls)
	}
}

func TestComfyProviderRejectsUnknownEngine(t *testing.T) {
	uploads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/upload/image" {
			uploads++
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	c := &comfy{base: server.URL, workflow: sdxlWorkflow, engine: "legacy", client: httpClient(0)}
	_, err := c.Generate(context.Background(), JobRequest{Prompt: "x", ReferenceImage: dataURL(tinyPNG(t))}, nil)
	if !apperr.Is(err, "REFERENCE_UNSUPPORTED") || uploads != 0 {
		t.Fatalf("unknown engine must reject references before upload: err=%v uploads=%d", err, uploads)
	}
}
