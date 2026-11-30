package generate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeReferenceWeight(t *testing.T) {
	tests := []struct {
		input   float64
		want    float64
		wantErr bool
	}{
		{0, 0.7, false},         // 默认
		{0.7, 0.7, false},       // 显式
		{0.05, 0.05, false},     // 下限
		{1.5, 1.5, false},       // 上限
		{0.04, 0, true},         // 越界
		{1.51, 0, true},         // 越界
		{math.NaN(), 0, true},   // NaN
		{math.Inf(1), 0, true},  // +Inf
		{math.Inf(-1), 0, true}, // -Inf
	}
	for _, tt := range tests {
		got, err := normalizeReferenceWeight(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("normalizeReferenceWeight(%v) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			continue
		}
		if !tt.wantErr && got != tt.want {
			t.Errorf("normalizeReferenceWeight(%v) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestNormalizeReferenceImage(t *testing.T) {
	t.Run("带参考图的 generate 保留并归一化 weight", func(t *testing.T) {
		req := JobRequest{
			Mode:            JobModeGenerate,
			Prompt:          "test",
			Width:           512,
			Height:          512,
			Count:           2,
			ReferenceImage:  strings.Repeat("x", 100),
			ReferenceWeight: 0.5,
		}
		normalized, err := req.normalize("")
		if err != nil {
			t.Fatalf("normalize() error = %v", err)
		}
		if normalized.ReferenceImage == "" {
			t.Error("ReferenceImage 被清空")
		}
		if normalized.ReferenceWeight != 0.5 {
			t.Errorf("ReferenceWeight = %v, want 0.5", normalized.ReferenceWeight)
		}
		if normalized.Count != 2 {
			t.Errorf("Count = %v, want 2 (带参考图仍可多张)", normalized.Count)
		}
	})

	t.Run("无参考图时 weight 归零", func(t *testing.T) {
		req := JobRequest{
			Mode:            JobModeGenerate,
			Prompt:          "test",
			Width:           512,
			Height:          512,
			ReferenceWeight: 0.5,
		}
		normalized, err := req.normalize("")
		if err != nil {
			t.Fatalf("normalize() error = %v", err)
		}
		if normalized.ReferenceWeight != 0 {
			t.Errorf("ReferenceWeight = %v, want 0 (无参考图)", normalized.ReferenceWeight)
		}
	})

	t.Run("inpaint 清空参考图", func(t *testing.T) {
		req := JobRequest{
			Mode:            JobModeInpaint,
			Prompt:          "test",
			Width:           512,
			Height:          512,
			BaseImage:       strings.Repeat("x", 100),
			Mask:            strings.Repeat("y", 100),
			ReferenceImage:  strings.Repeat("z", 100),
			ReferenceWeight: 0.8,
		}
		normalized, err := req.normalize("")
		if err != nil {
			t.Fatalf("normalize() error = %v", err)
		}
		if normalized.ReferenceImage != "" {
			t.Error("inpaint 应清空 ReferenceImage")
		}
		if normalized.ReferenceWeight != 0 {
			t.Error("inpaint 应清空 ReferenceWeight")
		}
	})

	t.Run("参考图过大拒绝", func(t *testing.T) {
		req := JobRequest{
			Mode:           JobModeGenerate,
			Prompt:         "test",
			Width:          512,
			Height:         512,
			ReferenceImage: strings.Repeat("x", 17<<20),
		}
		_, err := req.normalize("")
		if err == nil || !strings.Contains(err.Error(), "INVALID_REFERENCE") {
			t.Errorf("应拒绝过大参考图，got error = %v", err)
		}
	})

	t.Run("weight NaN/Inf 拒绝", func(t *testing.T) {
		for _, val := range []float64{math.NaN(), math.Inf(1), -0.01, 1.6} {
			req := JobRequest{
				Mode:            JobModeGenerate,
				Prompt:          "test",
				Width:           512,
				Height:          512,
				ReferenceImage:  strings.Repeat("x", 100),
				ReferenceWeight: val,
			}
			_, err := req.normalize("")
			if err == nil || !strings.Contains(err.Error(), "INVALID_REFERENCE") {
				t.Errorf("weight=%v 应拒绝，got error = %v", val, err)
			}
		}
	})
}

func TestQueueReferenceRoundtrip(t *testing.T) {
	root := t.TempDir()
	var seen JobRequest
	provider := &fakeProvider{images: [][]byte{tinyPNG(t)}}
	manager := NewManager(
		func() Settings { return defaults() },
		func(jobID, file string) string { return "/pb-gen/" + jobID + "/" + file },
		nil,
	)
	manager.providerFn = func(Settings, string) (Provider, error) { return provider, nil }
	t.Cleanup(manager.Close)
	provider.onGen = nil

	refImage := strings.Repeat("ref", 50)
	req := JobRequest{
		Prompt:          "knight",
		Width:           512,
		Height:          512,
		Count:           2,
		Seed:            42,
		ReferenceImage:  refImage,
		ReferenceWeight: 0.9,
	}
	// 包一层 provider，记录执行时重建的 JobRequest。
	manager.providerFn = func(Settings, string) (Provider, error) {
		return &recordingProvider{inner: provider, seen: &seen}, nil
	}

	job, err := manager.Submit(root, req)
	if err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if job.ReferenceImage != refImage {
		t.Error("提交后 ReferenceImage 丢失")
	}
	if job.ReferenceWeight != 0.9 {
		t.Errorf("ReferenceWeight = %v, want 0.9", job.ReferenceWeight)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		current := manager.copyJob(job.ID)
		if current.State == JobDone {
			break
		}
		if current.State == JobFailed || current.State == JobCanceled || time.Now().After(deadline) {
			t.Fatalf("reference job did not finish: state=%s stage=%s error=%s", current.State, current.Stage, current.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 等 run 协程收尾，确保终态已经落盘，再检查磁盘上的参考图清理。
	manager.wg.Wait()
	if seen.ReferenceImage != refImage {
		t.Error("provider 收到的请求缺少 ReferenceImage")
	}
	if seen.ReferenceWeight != 0.9 {
		t.Errorf("provider 收到 ReferenceWeight = %v, want 0.9", seen.ReferenceWeight)
	}

	// 运行期间落盘 JSON 带上参考图；完成后只保留权重，图片本体清掉，
	// 否则每个任务文件都会永久多出几 MB base64。
	raw, err := os.ReadFile(filepath.Join(jobsDir(root), job.ID+".json"))
	if err != nil {
		t.Fatalf("读取落盘任务失败: %v", err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatalf("落盘 JSON 解析失败: %v", err)
	}
	if _, ok := persisted["referenceImage"]; ok {
		t.Error("完成后的任务文件不应保留参考图数据")
	}
	if persisted["referenceWeight"] != 0.9 {
		t.Errorf("落盘 referenceWeight = %v, want 0.9", persisted["referenceWeight"])
	}
}

// recordingProvider 记录执行时传给 provider 的请求。
type recordingProvider struct {
	inner Provider
	seen  *JobRequest
}

func (r *recordingProvider) ID() string { return r.inner.ID() }

func (r *recordingProvider) Test(ctx context.Context) (TestResult, error) {
	return r.inner.Test(ctx)
}

func (r *recordingProvider) Generate(ctx context.Context, req JobRequest, progress ProgressFunc) ([]GeneratedImage, error) {
	*r.seen = req
	return r.inner.Generate(ctx, req, progress)
}

func TestJobReferenceJSONOmitempty(t *testing.T) {
	job := Job{ID: "x", Prompt: "p"}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "referenceImage") {
		t.Error("空 ReferenceImage 不该出现在 JSON 里")
	}
	if strings.Contains(text, "referenceWeight") {
		t.Error("零 ReferenceWeight 不该出现在 JSON 里")
	}
}

func TestWireReferenceGraph(t *testing.T) {
	t.Run("SD1.5 单采样器", func(t *testing.T) {
		graph := map[string]any{
			"1": map[string]any{
				"class_type": "EmptyLatentImage",
				"_meta":      map[string]any{"title": "SIZE"},
				"inputs": map[string]any{
					"width":      512,
					"height":     512,
					"batch_size": 1,
				},
			},
			"2": map[string]any{
				"class_type": "CheckpointLoaderSimple",
				"inputs":     map[string]any{"ckpt_name": "v1-5-pruned-emaonly.safetensors"},
			},
			"3": map[string]any{
				"class_type": "KSampler",
				"inputs": map[string]any{
					"model":        []any{"2", 0},
					"latent_image": []any{"1", 0},
					"seed":         123,
				},
			},
			"4": map[string]any{
				"class_type": "VAEDecode",
				"inputs": map[string]any{
					"samples": []any{"3", 0},
					"vae":     []any{"5", 0},
				},
			},
			"5": map[string]any{
				"class_type": "VAELoader",
				"inputs":     map[string]any{"vae_name": "vae.safetensors"},
			},
		}
		models := ipAdapterModels{ipadapter: "ip-adapter_sd15.safetensors", clipVision: "CLIP-ViT-H-14.safetensors"}
		req := JobRequest{ReferenceName: "ref.png", ReferenceWeight: 0.8}
		if err := wireReferenceGraph(graph, req, models); err != nil {
			t.Fatalf("wireReferenceGraph() error = %v", err)
		}

		// 验证 latent_image 仍指向原 SIZE 节点。
		sampler := graph["3"].(map[string]any)
		inputs := sampler["inputs"].(map[string]any)
		latentLink := inputs["latent_image"].([]any)
		if latentLink[0] != "1" {
			t.Errorf("latent_image 应仍指向 SIZE 节点 1，got %v", latentLink)
		}

		// 验证 model 改接 IPAdapter。
		modelLink := inputs["model"].([]any)
		adapterID := modelLink[0].(string)
		adapter := graph[adapterID].(map[string]any)
		if adapter["class_type"] != "IPAdapterAdvanced" {
			t.Errorf("采样器 model 应接 IPAdapterAdvanced，got %v", adapter["class_type"])
		}

		// 验证 IPAdapter 的 weight 与 v2 必填项。
		adapterInputs := adapter["inputs"].(map[string]any)
		if adapterInputs["weight"] != 0.8 {
			t.Errorf("IPAdapter weight = %v, want 0.8", adapterInputs["weight"])
		}
		if adapterInputs["weight_type"] != "linear" || adapterInputs["combine_embeds"] != "concat" || adapterInputs["embeds_scaling"] != "V only" {
			t.Errorf("IPAdapterAdvanced v2 required inputs missing: %+v", adapterInputs)
		}

		// 验证参考图 LoadImage 存在。
		imageLink := adapterInputs["image"].([]any)
		imageID := imageLink[0].(string)
		imageNode := graph[imageID].(map[string]any)
		if imageNode["class_type"] != "LoadImage" {
			t.Error("IPAdapter 应接 LoadImage")
		}
		imageInputs := imageNode["inputs"].(map[string]any)
		if imageInputs["image"] != "ref.png" {
			t.Errorf("LoadImage image = %v, want ref.png", imageInputs["image"])
		}

		// 验证没有 VAEEncode / RepeatLatentBatch。
		for _, node := range graph {
			if m, ok := node.(map[string]any); ok {
				class := m["class_type"]
				if class == "VAEEncode" || class == "RepeatLatentBatch" {
					t.Errorf("不应出现 %v（img2img 节点）", class)
				}
			}
		}
	})

	t.Run("SD1.5 pack 双采样器（hi-res）", func(t *testing.T) {
		graph := map[string]any{
			"1": map[string]any{
				"class_type": "CheckpointLoaderSimple",
				"inputs":     map[string]any{"ckpt_name": "v1-5.safetensors"},
			},
			"2": map[string]any{
				"class_type": "EmptyLatentImage",
				"_meta":      map[string]any{"title": "SIZE"},
				"inputs":     map[string]any{"width": 512, "height": 512, "batch_size": 1},
			},
			"3": map[string]any{
				"class_type": "KSampler",
				"inputs": map[string]any{
					"model":        []any{"1", 0},
					"latent_image": []any{"2", 0},
				},
			},
			"4": map[string]any{
				"class_type": "LatentUpscale",
				"inputs": map[string]any{
					"samples": []any{"3", 0},
					"width":   768,
					"height":  768,
				},
			},
			"5": map[string]any{
				"class_type": "KSampler",
				"inputs": map[string]any{
					"model":        []any{"1", 0},
					"latent_image": []any{"4", 0},
				},
			},
			"6": map[string]any{
				"class_type": "VAEDecode",
				"inputs": map[string]any{
					"samples": []any{"5", 0},
					"vae":     []any{"1", 2},
				},
			},
		}
		models := ipAdapterModels{ipadapter: "ip-adapter_sd15.safetensors", clipVision: "CLIP-ViT-H-14.safetensors"}
		req := JobRequest{ReferenceName: "ref.png", ReferenceWeight: 0}
		if err := wireReferenceGraph(graph, req, models); err != nil {
			t.Fatalf("wireReferenceGraph() error = %v", err)
		}

		// 两段采样器的 model 都应改接同一个 IPAdapter。
		sampler1 := graph["3"].(map[string]any)["inputs"].(map[string]any)
		sampler2 := graph["5"].(map[string]any)["inputs"].(map[string]any)
		adapterID1 := sampler1["model"].([]any)[0].(string)
		adapterID2 := sampler2["model"].([]any)[0].(string)
		if adapterID1 != adapterID2 {
			t.Errorf("两段采样器应接同一 IPAdapter，got %v vs %v", adapterID1, adapterID2)
		}

		adapter := graph[adapterID1].(map[string]any)
		if adapter["class_type"] != "IPAdapterAdvanced" {
			t.Error("应接 IPAdapterAdvanced")
		}

		// weight=0 应回退默认 0.7。
		adapterInputs := adapter["inputs"].(map[string]any)
		if adapterInputs["weight"] != 0.7 {
			t.Errorf("weight=0 应回退 0.7，got %v", adapterInputs["weight"])
		}

		// 验证 latent_image 未被改写。
		if sampler1["latent_image"].([]any)[0] != "2" {
			t.Error("第一段 latent_image 应仍指向 SIZE")
		}
		if sampler2["latent_image"].([]any)[0] != "4" {
			t.Error("第二段 latent_image 应仍指向 LatentUpscale")
		}
	})

	t.Run("无采样器报错", func(t *testing.T) {
		graph := map[string]any{
			"1": map[string]any{"class_type": "EmptyLatentImage", "inputs": map[string]any{}},
		}
		models := ipAdapterModels{ipadapter: "ip.safetensors", clipVision: "clip.safetensors"}
		err := wireReferenceGraph(graph, JobRequest{ReferenceName: "ref.png"}, models)
		if err == nil || !strings.Contains(err.Error(), "PROVIDER_WORKFLOW") {
			t.Errorf("无采样器应报错 PROVIDER_WORKFLOW，got %v", err)
		}
	})

	t.Run("多 model 源不一致报错", func(t *testing.T) {
		graph := map[string]any{
			"1": map[string]any{"class_type": "CheckpointLoaderSimple", "inputs": map[string]any{}},
			"2": map[string]any{"class_type": "CheckpointLoaderSimple", "inputs": map[string]any{}},
			"3": map[string]any{
				"class_type": "KSampler",
				"inputs":     map[string]any{"model": []any{"1", 0}},
			},
			"4": map[string]any{
				"class_type": "KSampler",
				"inputs":     map[string]any{"model": []any{"2", 0}},
			},
		}
		models := ipAdapterModels{ipadapter: "ip.safetensors", clipVision: "clip.safetensors"}
		err := wireReferenceGraph(graph, JobRequest{ReferenceName: "ref.png"}, models)
		if err == nil || !strings.Contains(err.Error(), "model 输入源不一致") {
			t.Errorf("多 model 源不一致应报错，got %v", err)
		}
	})
}

func TestDetectIPAdapterModels(t *testing.T) {
	t.Run("节点缺失", func(t *testing.T) {
		info := objectInfo{}
		_, err := detectIPAdapterModels(info, EngineSDXL, "v1-5-pruned-emaonly.safetensors")
		if err == nil || !strings.Contains(err.Error(), "COMFY_DEPENDENCY") {
			t.Errorf("缺少内置工作流依赖应报错，got %v", err)
		}
	})

	t.Run("模型文件为空", func(t *testing.T) {
		info := objectInfo{
			"IPAdapterAdvanced":    objectNode{},
			"IPAdapterModelLoader": objectNode{},
			"CLIPVisionLoader":     objectNode{},
		}
		_, err := detectIPAdapterModels(info, EngineSDXL, "v1-5-pruned-emaonly.safetensors")
		if err == nil || !strings.Contains(err.Error(), "COMFY_DEPENDENCY") {
			t.Errorf("模型文件为空应报错，got %v", err)
		}
	})

	t.Run("优选 SD1.5 模型", func(t *testing.T) {
		info := objectInfo{
			"IPAdapterAdvanced": objectNode{},
			"IPAdapterModelLoader": objectNode{
				Input: objectInput{
					Required: map[string]json.RawMessage{
						"ipadapter_file": json.RawMessage(`[["ip-adapter-plus_sdxl_vit-h.safetensors"]]`),
					},
				},
			},
			"CLIPVisionLoader": objectNode{
				Input: objectInput{
					Required: map[string]json.RawMessage{
						"clip_name": json.RawMessage(`[["CLIP-ViT-H-14-laion2B-s32B-b79K.safetensors"]]`),
					},
				},
			},
		}
		models, err := detectIPAdapterModels(info, EngineSDXL, FixedSDXLCheckpoint)
		if err != nil {
			t.Fatalf("detectIPAdapterModels() error = %v", err)
		}
		if models.ipadapter != sdxlReferenceAdapter {
			t.Errorf("adapter = %v, want the fixed SDXL adapter", models.ipadapter)
		}
	})

	t.Run("缺少固定适配器时报错", func(t *testing.T) {
		info := objectInfo{
			"IPAdapterAdvanced": objectNode{},
			"IPAdapterModelLoader": objectNode{
				Input: objectInput{
					Required: map[string]json.RawMessage{
						"ipadapter_file": json.RawMessage(`[["ip-adapter_sd15.safetensors"]]`),
					},
				},
			},
			"CLIPVisionLoader": objectNode{
				Input: objectInput{
					Required: map[string]json.RawMessage{
						"clip_name": json.RawMessage(`[["CLIP-ViT-H-14-laion2B-s32B-b79K.safetensors"]]`),
					},
				},
			},
		}
		if _, err := detectIPAdapterModels(info, EngineSDXL, FixedSDXLCheckpoint); err == nil {
			t.Fatal("missing fixed adapter must fail")
		}
	})
}

func TestOpenAIReference(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/images/edits" {
			if err := r.ParseMultipartForm(32 << 20); err != nil {
				t.Errorf("ParseMultipartForm error: %v", err)
				http.Error(w, err.Error(), 500)
				return
			}
			form := r.MultipartForm
			if len(form.File["image"]) == 0 {
				t.Error("应有 image 字段")
			}
			if len(form.File["mask"]) > 0 {
				t.Error("参考图不应有 mask 字段")
			}
			if form.Value["n"][0] != "2" {
				t.Errorf("n = %v, want 2", form.Value["n"][0])
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="},{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="}]}`)
			return
		}
		http.Error(w, "not found", 404)
	}))
	defer server.Close()

	o := &openAI{
		base:      server.URL,
		editBase:  server.URL,
		editModel: "gpt-image-1",
		editKey:   "test-key",
		client:    &http.Client{Timeout: 5 * time.Second},
	}

	refDataURL := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	req := JobRequest{
		Prompt:          "knight",
		Width:           512,
		Height:          512,
		Count:           2,
		ReferenceImage:  refDataURL,
		ReferenceWeight: 0.9,
	}

	images, err := o.reference(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("reference() error = %v", err)
	}
	if len(images) != 2 {
		t.Errorf("返回 %d 张图，want 2", len(images))
	}
}

func TestOpenAIReferenceUsesGenerationsWithoutRef(t *testing.T) {
	generationsCalled := false
	editsCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/images/generations" {
			generationsCalled = true
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":[{"b64_json":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="}]}`)
			return
		}
		if r.URL.Path == "/images/edits" {
			editsCalled = true
			return
		}
		http.Error(w, "not found", 404)
	}))
	defer server.Close()

	o := &openAI{
		base:   server.URL,
		model:  "gpt-image-1",
		key:    "test-key",
		client: &http.Client{Timeout: 5 * time.Second},
	}

	req := JobRequest{
		Mode:   JobModeGenerate,
		Prompt: "knight",
		Width:  512,
		Height: 512,
		Count:  1,
	}

	_, err := o.Generate(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !generationsCalled {
		t.Error("无参考图应调用 /images/generations")
	}
	if editsCalled {
		t.Error("无参考图不应调用 /images/edits")
	}
}

// TestComfyReferenceEndToEnd 走完整的 SD1.5 ComfyUI 提交链路：上传参考图、
// 校验我们声明的依赖、把 IP-Adapter 接进内置工作流、提交 /prompt、轮询
// history 并下载结果。用假服务，不连真实 ComfyUI。
func TestComfyReferenceEndToEnd(t *testing.T) {
	png := tinyPNG(t)
	var uploaded string
	var submitted map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/upload/image":
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				t.Errorf("upload multipart: %v", err)
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("image")
			if err != nil {
				t.Errorf("upload missing file: %v", err)
				http.Error(w, "no file", http.StatusBadRequest)
				return
			}
			_, _ = io.ReadAll(file)
			uploaded = header.Filename
			_ = json.NewEncoder(w).Encode(map[string]string{"name": "reference-1.png"})
		case r.URL.Path == "/object_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"CheckpointLoaderSimple": ipadapterInfo("ckpt_name", []string{"v1-5-pruned-emaonly-fp16.safetensors"}),
				"CLIPTextEncode":         map[string]any{}, "CLIPSetLastLayer": map[string]any{}, "EmptyLatentImage": map[string]any{},
				"KSampler": map[string]any{}, "VAEDecode": map[string]any{}, "ImageScale": map[string]any{}, "SaveImage": map[string]any{}, "LoadImage": map[string]any{},
				"IPAdapterAdvanced":    map[string]any{},
				"IPAdapterModelLoader": ipadapterInfo("ipadapter_file", []string{"ip-adapter_sd15.safetensors"}),
				"CLIPVisionLoader":     ipadapterInfo("clip_name", []string{"CLIP-ViT-H-14-laion2B-s32B-b79K.safetensors"}),
			})
		case r.URL.Path == "/prompt" && r.Method == http.MethodPost:
			var payload struct {
				Prompt map[string]any `json:"prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("prompt payload: %v", err)
			}
			submitted = payload.Prompt
			_ = json.NewEncoder(w).Encode(map[string]string{"prompt_id": "p-ref"})
		case r.URL.Path == "/history/p-ref":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"p-ref": map[string]any{
					"status": map[string]any{"status_str": "success", "completed": true},
					"outputs": map[string]any{
						"9":  map[string]any{"images": []map[string]string{{"filename": "out.png", "type": "output"}}},
						"17": map[string]any{"images": []map[string]string{{"filename": "source.png", "type": "output"}}},
					},
				},
			})
		case r.URL.Path == "/view":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(png)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// 复现线上配置：队列对每个任务都会解析 Z-Image 模型，即使本次
	// 实际跑 SD1.5。参考图能力必须按 engine 判断，不能因为 ZImage
	// 配置非空就误拒 SD1.5。
	c := &comfy{
		base:     server.URL,
		workflow: sdxlWorkflow,
		bindings: &ProfileBindings{},
		engine:   EngineSDXL,
		client:   httpClient(10 * time.Second),
	}
	images, err := c.Generate(context.Background(), JobRequest{
		Mode: JobModeGenerate, Prompt: "coastal village", Width: 512, Height: 512, Count: 1,
		ReferenceImage: dataURL(png), ReferenceWeight: 0.8,
	}, nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(images) != 1 {
		t.Fatalf("images = %d, want 1", len(images))
	}
	if string(images[0].SourceData) != string(png) || images[0].SourceNode != "17" {
		t.Fatal("reference generation lost its paired VAEDecode source")
	}
	if uploaded != "pixelbench-reference.png" {
		t.Errorf("uploaded filename = %q", uploaded)
	}
	if submitted == nil {
		t.Fatal("no workflow submitted")
	}

	// 采样器仍是文生图：latent 指向原 SIZE 节点，denoise 不改。
	sampler, _ := submitted["3"].(map[string]any)
	inputs, _ := sampler["inputs"].(map[string]any)
	if latent, _ := inputs["latent_image"].([]any); len(latent) != 2 || latent[0] != "5" {
		t.Errorf("latent_image = %v, want [5 0]", inputs["latent_image"])
	}
	if denoise, ok := inputs["denoise"].(float64); !ok || denoise != 1 {
		t.Errorf("denoise = %v, want 1", inputs["denoise"])
	}
	// 采样器 model 改接 IP-Adapter。
	modelLink, _ := inputs["model"].([]any)
	if len(modelLink) != 2 || modelLink[1] != float64(0) {
		t.Fatalf("model link = %v", inputs["model"])
	}
	adapter, _ := submitted[modelLink[0].(string)].(map[string]any)
	if adapter == nil || adapter["class_type"] != "IPAdapterAdvanced" {
		t.Fatalf("model source = %v", adapter)
	}
	adapterInputs, _ := adapter["inputs"].(map[string]any)
	if weight, _ := adapterInputs["weight"].(float64); weight != 0.8 {
		t.Errorf("weight = %v, want 0.8", adapterInputs["weight"])
	}
	// 参考图用新建的 LoadImage，原来的 IMAGE 节点不被改写。
	refLink, _ := adapterInputs["image"].([]any)
	refNode, _ := submitted[refLink[0].(string)].(map[string]any)
	refInputs, _ := refNode["inputs"].(map[string]any)
	if refInputs["image"] != "reference-1.png" {
		t.Errorf("reference image = %v", refInputs["image"])
	}
	for id, raw := range submitted {
		node, _ := raw.(map[string]any)
		if node["class_type"] != "LoadImage" || nodeTitle(node) == "REFERENCE_IMAGE" {
			continue
		}
		inputs, _ := node["inputs"].(map[string]any)
		if inputs["image"] != "" || id != "11" && id != "12" {
			t.Errorf("unrelated LoadImage changed: %s %v", id, node)
		}
	}
	// 没有生成任何 mask 或 VAE 重绘节点。
	for id, raw := range submitted {
		node, _ := raw.(map[string]any)
		class, _ := node["class_type"].(string)
		if class == "VAEEncode" || class == "VAEEncodeForInpaint" || class == "RepeatLatentBatch" {
			t.Fatalf("reference graph contains %s at node %s", class, id)
		}
	}
}

// ipadapterInfo 组装 /object_info 里模型加载节点的枚举输入。
func ipadapterInfo(input string, values []string) map[string]any {
	raw, _ := json.Marshal([]any{values})
	return map[string]any{
		"input": map[string]any{"required": map[string]json.RawMessage{input: raw}},
	}
}
