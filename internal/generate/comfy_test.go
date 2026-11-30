package generate

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRewriteWorkflowByMarkers(t *testing.T) {
	req, err := (JobRequest{
		Prompt:         "  一间杂货铺  ",
		NegativePrompt: "模糊",
		Width:          320,
		Height:         240,
		Count:          2,
		Seed:           12345,
	}).normalize(ProviderComfyUI)
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := rewriteWorkflow(sdxlWorkflow, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	var graph map[string]map[string]any
	if err := json.Unmarshal(workflow, &graph); err != nil {
		t.Fatal(err)
	}
	prompt := graph["6"]["inputs"].(map[string]any)
	if prompt["text"] != "一间杂货铺" {
		t.Fatalf("prompt text = %v", prompt["text"])
	}
	negative := graph["7"]["inputs"].(map[string]any)
	if negative["text"] != "模糊" {
		t.Fatalf("negative text = %v", negative["text"])
	}
	// SDXL 固定按 1024 原生画布采样，由 DOWNSCALE 缩回请求尺寸。
	latent := graph["5"]["inputs"].(map[string]any)
	if latent["width"] != float64(1024) || latent["height"] != float64(1024) || latent["batch_size"] != float64(2) {
		t.Fatalf("latent = %v", latent)
	}
	sampler := graph["3"]["inputs"].(map[string]any)
	if sampler["seed"] != float64(12345) {
		t.Fatalf("seed = %v", sampler["seed"])
	}
}

func TestRewriteWorkflowByClasses(t *testing.T) {
	raw := `{
	  "1": {"class_type": "CheckpointLoaderSimple", "inputs": {"ckpt_name": "x"}},
	  "2": {"class_type": "CLIPTextEncode", "inputs": {"text": "old", "clip": ["1", 1]}},
	  "3": {"class_type": "CLIPTextEncode", "inputs": {"text": "", "clip": ["1", 1]}},
	  "4": {"class_type": "EmptyLatentImage", "inputs": {"width": 512, "height": 512, "batch_size": 1}},
	  "5": {"class_type": "KSampler", "inputs": {"seed": 1, "model": ["1", 0]}}
	}`
	req, _ := (JobRequest{Prompt: "塔楼", NegativePrompt: "低清", Width: 256, Height: 512, Count: 1, Seed: 7}).normalize(ProviderComfyUI)
	out, err := rewriteWorkflow(raw, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	var graph map[string]map[string]any
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	if graph["2"]["inputs"].(map[string]any)["text"] != "塔楼" {
		t.Fatal("positive prompt not rewritten")
	}
	if graph["3"]["inputs"].(map[string]any)["text"] != "低清" {
		t.Fatal("negative prompt not rewritten")
	}
	if graph["4"]["inputs"].(map[string]any)["width"] != float64(256) {
		t.Fatal("width not rewritten")
	}
	if graph["5"]["inputs"].(map[string]any)["seed"] != float64(7) {
		t.Fatal("seed not rewritten")
	}
}

func TestRewriteWorkflowMissingPromptNode(t *testing.T) {
	raw := `{"1": {"class_type": "KSampler", "inputs": {"seed": 1}}}`
	_, err := rewriteWorkflow(raw, JobRequest{Prompt: "x"}, nil)
	if err == nil {
		t.Fatal("expected a workflow error")
	}
}

func TestComfyGenerateOverHTTP(t *testing.T) {
	pngBytes := tinyPNG(t)
	var sawPrompt bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/prompt" && r.Method == http.MethodPost:
			var payload struct {
				Prompt map[string]struct {
					Inputs map[string]any `json:"inputs"`
				} `json:"prompt"`
			}
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Errorf("bad payload: %v", err)
			}
			if payload.Prompt["6"].Inputs["text"] != "a shop" {
				t.Errorf("prompt = %v", payload.Prompt["6"].Inputs["text"])
			}
			// 验证真正发往 /prompt 的输出插槽，而不只是文本已被注入。
			clip, _ := payload.Prompt["13"].Inputs["clip"].([]any)
			if len(clip) != 2 || clip[0] != "4" || clip[1] != float64(1) {
				t.Errorf("submitted CLIP source = %v, want [4 1]", clip)
			}
			sawPrompt = true
			io.WriteString(w, `{"prompt_id":"p1"}`)
		case strings.HasPrefix(r.URL.Path, "/history/"):
			io.WriteString(w, `{"p1":{"status":{"status_str":"success","completed":true},"outputs":{"9":{"images":[{"filename":"a.png","subfolder":"","type":"output"}]},"17":{"images":[{"filename":"source.png","type":"output"}]}}}}`)
		case r.URL.Path == "/view":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes)
		case r.URL.Path == "/system_stats":
			io.WriteString(w, `{"system":{"comfyui_version":"0.3.0"},"devices":[{"name":"RTX"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider, err := newComfy(ComfyConfig{BaseURL: server.URL, Workflow: sdxlWorkflow})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := provider.Test(ctx)
	if err != nil || !result.OK {
		t.Fatalf("test = %+v, %v", result, err)
	}
	if !strings.Contains(result.Detail, "RTX") {
		t.Fatalf("detail = %q", result.Detail)
	}

	images, err := provider.Generate(ctx, JobRequest{
		Prompt: "a shop",
		Width:  512,
		Height: 512,
		Count:  1,
		Seed:   42,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !sawPrompt {
		t.Fatal("prompt endpoint was not called")
	}
	if len(images) != 1 || !bytes.Equal(images[0].Data, pngBytes) {
		t.Fatalf("images = %d", len(images))
	}
}

func TestCancelServerPromptsCleansOurQueue(t *testing.T) {
	var mu sync.Mutex
	var deleted []string
	interrupted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/queue":
			_, _ = w.Write([]byte(`{
			  "queue_running": [[0, "run-1", {}, {"client_id": "pixelbench"}, []]],
			  "queue_pending": [
			    [1, "pend-1", {}, {"client_id": "pixelbench"}, []],
			    [2, "other-1", {}, {"client_id": "other"}, []]
			  ]
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/queue":
			var body struct {
				Delete []string `json:"delete"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			deleted = body.Delete
			mu.Unlock()
			_, _ = w.Write([]byte("{}"))
		case r.Method == http.MethodPost && r.URL.Path == "/interrupt":
			mu.Lock()
			interrupted = true
			mu.Unlock()
			_, _ = w.Write([]byte("{}"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := &comfy{base: server.URL, client: httpClient(5 * time.Second)}
	// 取消一个已经提交、我们不知道 id 的任务：只能按 client_id 清理。
	c.cancelServerPrompts("")

	mu.Lock()
	defer mu.Unlock()
	if strings.Join(deleted, ",") != "pend-1" {
		t.Fatalf("deleted = %v, want only our pending prompt", deleted)
	}
	if !interrupted {
		t.Fatal("our running prompt should be interrupted")
	}
}

func TestGenerateDoesNotHangWhenWebSocketIsSilent(t *testing.T) {
	// ComfyUI 在提示开始前可能就已经执行完/出错，WS 不会发任何消息。
	// 进度监听必须交给后台，任务要能从 /history 拿到结果。
	var wsHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/ws":
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			wsHits++
			// 保持连接但不发任何消息，直到客户端断开。
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					_ = conn.Close()
					return
				}
			}
		case r.Method == http.MethodPost && r.URL.Path == "/prompt":
			_, _ = w.Write([]byte(`{"prompt_id":"p1","node_errors":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/history/p1":
			_, _ = w.Write([]byte(`{"p1":{"status":{"status_str":"error","completed":false},"outputs":{}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	c := &comfy{base: server.URL, workflow: sdxlWorkflow, client: httpClient(5 * time.Second)}
	done := make(chan error, 1)
	go func() {
		_, err := c.Generate(context.Background(), JobRequest{Prompt: "x", Width: 512, Height: 512}, func(int, string) {})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error from the failing history entry")
		}
	case <-time.After(8 * time.Second):
		t.Fatalf("Generate hung while waiting for a silent websocket (ws hits = %d)", wsHits)
	}
}
