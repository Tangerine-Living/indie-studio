package generate

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestLiveComfyReference 是对真实 ComfyUI 的手工冒烟测试：上传一张
// 参考图，走我们内置的 SD1.5 + IP-Adapter 工作流，确认真机也能出图。
// 默认跳过，避免 CI 依赖本机 GPU 与环境。
// 运行：PB_LIVE_COMFY=1 go test ./internal/generate -run TestLiveComfyReference -v
func TestLiveComfyReference(t *testing.T) {
	if os.Getenv("PB_LIVE_COMFY") != "1" {
		t.Skip("set PB_LIVE_COMFY=1 to run against a live ComfyUI")
	}
	base := os.Getenv("PB_LIVE_COMFY_URL")
	if base == "" {
		base = "http://127.0.0.1:8188"
	}
	checkpoint := os.Getenv("PB_LIVE_COMFY_CKPT")
	if checkpoint == "" {
		checkpoint = "sd_xl_base_1.0.safetensors"
	}
	engine := EngineSDXL
	workflow := sdxlWorkflow

	// 参考图用可辨识的色块，便于在结果里肉眼确认参考生效。
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(255 - y), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())

	c := &comfy{
		base:     base,
		workflow: workflow,
		bindings: &ProfileBindings{},
		engine: engine,
		client: httpClient(11 * time.Minute),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	prompt := os.Getenv("PB_LIVE_COMFY_PROMPT")
	if prompt == "" {
		prompt = "pixel art coastal village, warm palette"
	}
	// 允许用一张真实像素图作参考；不提供时退回合成渐变。
	if refPath := os.Getenv("PB_LIVE_COMFY_REF"); refPath != "" {
		raw, err := os.ReadFile(refPath)
		if err != nil {
			t.Fatal(err)
		}
		dataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	}
	size := 1024
	if raw := os.Getenv("PB_LIVE_COMFY_SIZE"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 64 {
			size = parsed
		}
	}
	negative := os.Getenv("PB_LIVE_COMFY_NEG")
	seed := int64(12345)
	if raw := os.Getenv("PB_LIVE_COMFY_SEED"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			seed = parsed
		}
	}
	req := JobRequest{
		Prompt:         prompt,
		NegativePrompt: negative,
		Width:          size,
		Height:         size,
		Count:          1,
		Seed:           seed,
	}
	// PB_LIVE_COMFY_PLAIN=1 用同一工作流跑纯文生图作对照。
	if os.Getenv("PB_LIVE_COMFY_PLAIN") != "1" {
		req.ReferenceImage = dataURL
		req.ReferenceWeight = 0.6
	}
	started := time.Now()
	images, err := c.Generate(ctx, req, func(percent int, stage string) {
		t.Logf("%3d%% %s", percent, stage)
	})
	if err != nil {
		t.Fatalf("live reference generation failed: %v", err)
	}
	if len(images) == 0 || len(images[0].Data) == 0 {
		t.Fatal("no image returned")
	}
	decoded, _, err := image.Decode(bytes.NewReader(images[0].Data))
	if err != nil {
		t.Fatalf("result is not a decodable image: %v", err)
	}
	bounds := decoded.Bounds()
	t.Logf("live reference OK: %d×%d, %d bytes, %s", bounds.Dx(), bounds.Dy(), len(images[0].Data), time.Since(started).Round(time.Second))
	if out := os.Getenv("PB_LIVE_COMFY_OUT"); out != "" {
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, images[0].Data, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", out)
	}
}
