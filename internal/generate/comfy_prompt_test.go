package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"pixelbench/internal/apperr"
)

func TestComfyTranslatesKnownChineseBeforePromptSubmission(t *testing.T) {
	const prompt = "像素风游戏角色单帧立绘，全身，正面站姿，主体居中、脚底对齐，统一光源方向，纯色背景，轮廓清晰, 1px dark outline, light from the upper left, 16 colors or fewer"
	var submitted bool
	png := tinyPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			var payload struct {
				Prompt map[string]struct {
					Inputs map[string]any `json:"inputs"`
				} `json:"prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			positive, _ := payload.Prompt["6"].Inputs["text"].(string)
			negative, _ := payload.Prompt["7"].Inputs["text"].(string)
			for _, want := range []string{"pixel art", "game character", "single frame", "full body", "front standing pose", "subject centered", "feet aligned to the bottom", "1px dark outline", "16 colors or fewer"} {
				if !strings.Contains(positive, want) {
					t.Errorf("submitted positive %q lacks %q", positive, want)
				}
			}
			if hasCJK(positive) || hasCJK(negative) {
				t.Errorf("untranslated prompt reached ComfyUI: %q / %q", positive, negative)
			}
			if !strings.Contains(negative, "blurry") || !strings.Contains(negative, "extra limbs") || !strings.Contains(negative, "low quality") {
				t.Errorf("negative constraints lost: %q", negative)
			}
			submitted = true
			_, _ = w.Write([]byte(`{"prompt_id":"translated"}`))
		case "/history/translated":
			_, _ = w.Write([]byte(`{"translated":{"status":{"status_str":"success","completed":true},"outputs":{"9":{"images":[{"filename":"translated.png","type":"output"}]},"17":{"images":[{"filename":"source.png","type":"output"}]}}}}`))
		case "/view":
			_, _ = w.Write(png)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider, err := newComfy(ComfyConfig{BaseURL: server.URL, Workflow: sdxlWorkflow})
	if err != nil {
		t.Fatal(err)
	}
	images, err := provider.Generate(context.Background(), JobRequest{Prompt: prompt, NegativePrompt: "模糊，多余肢体, low quality", Width: 512, Height: 512, Count: 1, Seed: 338585628}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !submitted || len(images) != 1 {
		t.Fatalf("submitted=%v, images=%d", submitted, len(images))
	}
}

func TestComfyRejectsUntranslatedSubjectsBeforeAnyRequest(t *testing.T) {
	for _, mode := range []string{JobModeGenerate, JobModeInpaint} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				http.Error(w, "unexpected request", 500)
			}))
			defer server.Close()
			provider, err := newComfy(ComfyConfig{BaseURL: server.URL, Workflow: sdxlWorkflow, Engine: EngineSDXL})
			if err != nil {
				t.Fatal(err)
			}
			_, err = provider.Generate(context.Background(), JobRequest{Mode: mode, Prompt: "戴着琉璃面具的钟表匠, pixel art", ReferenceImage: "invalid-reference", BaseImage: "invalid-base", Mask: "invalid-mask", Count: 1}, nil)
			if !apperr.Is(err, "PROMPT_TRANSLATION_REQUIRED") {
				t.Fatalf("expected explicit translation error, got %v", err)
			}
			if requests.Load() != 0 {
				t.Fatalf("untranslated request made %d HTTP calls", requests.Load())
			}
		})
	}
}
