package generate

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/secure"
)

func testMaskPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func asNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

func dataURL(raw []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
}

func TestDecodeImageDataURL(t *testing.T) {
	raw := testMaskPNG(t)
	if out, err := decodeImageDataURL(dataURL(raw)); err != nil || !bytes.Equal(out, raw) {
		t.Fatalf("decode data url: %v", err)
	}
	if out, err := decodeImageDataURL(base64.StdEncoding.EncodeToString(raw)); err != nil || !bytes.Equal(out, raw) {
		t.Fatalf("decode bare base64: %v", err)
	}
	if _, err := decodeImageDataURL("   "); !apperr.Is(err, "INVALID_INPAINT") {
		t.Fatalf("empty error = %v", err)
	}
}

func TestInpaintUsesDedicatedEditModel(t *testing.T) {
	var model string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/edits" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err == nil {
			model = r.FormValue("model")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(tinyPNG(t))}},
		})
	}))
	defer server.Close()

	settings := testOpenAISettings(t, server.URL, "key", "generate-model")
	settings.OpenAI.EditModel = "edit-model"
	provider, err := newOpenAI(settings)
	if err != nil {
		t.Fatal(err)
	}
	images, err := provider.inpaint(context.Background(), JobRequest{
		Prompt:    "把手改成握着灯笼",
		Width:     64,
		Height:    64,
		Count:     1,
		BaseImage: dataURL(tinyPNG(t)),
		Mask:      dataURL(testMaskPNG(t)),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || model != "edit-model" {
		t.Fatalf("images = %d model = %q", len(images), model)
	}
}

func TestOpenAIExplainsUnsupportedMaskEdits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/edits" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"MiniMax Image does not support mask edits"}}`)
	}))
	defer server.Close()

	settings := testOpenAISettings(t, server.URL, "key", "minimax-image")
	provider, err := newOpenAI(settings)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.inpaint(context.Background(), JobRequest{
		Prompt:    "把手改成握着灯笼",
		Width:     64,
		Height:    64,
		Count:     1,
		BaseImage: dataURL(tinyPNG(t)),
		Mask:      dataURL(testMaskPNG(t)),
	}, nil)
	if !apperr.Is(err, "PROVIDER_EDITS_UNSUPPORTED") {
		t.Fatalf("err = %v", err)
	}
	var target *apperr.Error
	if !errors.As(err, &target) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(target.Detail, "minimax-image") || !strings.Contains(target.Detail, "ComfyUI") {
		t.Fatalf("detail = %q", target.Detail)
	}
}

func TestMaskConventions(t *testing.T) {
	raw := testMaskPNG(t)
	openAI, err := maskForOpenAI(raw)
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(openAI))
	if err != nil {
		t.Fatal(err)
	}
	nrgba := asNRGBA(img)
	// 被涂抹的白色变成完全透明（需编辑）；黑色保持不透明。
	if got := nrgba.NRGBAAt(0, 0); got.A != 0 {
		t.Fatalf("openai painted alpha = %d, want 0", got.A)
	}
	if got := nrgba.NRGBAAt(1, 0); got.A != 255 {
		t.Fatalf("openai untouched alpha = %d, want 255", got.A)
	}

	comfy, err := maskForComfy(raw)
	if err != nil {
		t.Fatal(err)
	}
	cimg, _, err := image.Decode(bytes.NewReader(comfy))
	if err != nil {
		t.Fatal(err)
	}
	cn := asNRGBA(cimg)
	// ComfyUI 的 LoadImage 用 1 - alpha 生成蒙版：要重绘的位置必须透明。
	if cn.NRGBAAt(0, 0).A != 0 {
		t.Fatalf("comfy painted alpha = %d, want 0", cn.NRGBAAt(0, 0).A)
	}
	if cn.NRGBAAt(1, 0).A != 255 {
		t.Fatalf("comfy untouched alpha = %d, want 255", cn.NRGBAAt(1, 0).A)
	}
}

func TestOpenAIInpaintPostsMultipart(t *testing.T) {
	pngBytes := tinyPNG(t)
	maskBytes := testMaskPNG(t)
	var seen struct {
		Model, Prompt, Size, N string
		ImageLen, MaskLen      int
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/edits" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Errorf("multipart: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		seen.Model = r.FormValue("model")
		seen.Prompt = r.FormValue("prompt")
		seen.Size = r.FormValue("size")
		seen.N = r.FormValue("n")
		if file, _, err := r.FormFile("image"); err == nil {
			data, _ := io.ReadAll(file)
			seen.ImageLen = len(data)
		}
		if file, _, err := r.FormFile("mask"); err == nil {
			data, _ := io.ReadAll(file)
			seen.MaskLen = len(data)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(pngBytes)}},
		})
	}))
	defer server.Close()

	provider, err := newOpenAI(testOpenAISettings(t, server.URL, "test-key", "gpt-image-1"))
	if err != nil {
		t.Fatal(err)
	}
	images, err := provider.Generate(context.Background(), JobRequest{
		Mode:      JobModeInpaint,
		Prompt:    "把这只手修好",
		Width:     1024,
		Height:    1024,
		Count:     1,
		BaseImage: dataURL(pngBytes),
		Mask:      dataURL(maskBytes),
	}, nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(images) != 1 || len(images[0].Data) == 0 {
		t.Fatalf("images = %+v", images)
	}
	if seen.Model != "gpt-image-1" || seen.Prompt != "把这只手修好" || seen.N != "1" {
		t.Fatalf("form = %+v", seen)
	}
	if seen.Size != "1024x1024" {
		t.Fatalf("size = %q", seen.Size)
	}
	if seen.ImageLen == 0 || seen.MaskLen == 0 {
		t.Fatalf("missing file parts: image=%d mask=%d", seen.ImageLen, seen.MaskLen)
	}
}

func TestComfyInpaintWorkflowSubstitution(t *testing.T) {
	workflow := `{
	  "1":{"class_type":"LoadImage","_meta":{"title":"IMAGE"},"inputs":{"image":"old.png"}},
	  "2":{"class_type":"LoadImageMask","_meta":{"title":"MASK"},"inputs":{"image":"old-mask.png","channel":"red"}},
	  "3":{"class_type":"CLIPTextEncode","_meta":{"title":"PROMPT"},"inputs":{"text":""}}
	}`
	out, err := rewriteWorkflow(workflow, JobRequest{
		Mode:      JobModeInpaint,
		Prompt:    "修手",
		ImageName: "base-1.png",
		MaskName:  "mask-1.png",
	}, nil)
	if err != nil {
		t.Fatalf("rewriteWorkflow: %v", err)
	}
	var graph map[string]struct {
		Inputs map[string]any `json:"inputs"`
	}
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	if graph["1"].Inputs["image"] != "base-1.png" {
		t.Fatalf("image node = %+v", graph["1"].Inputs)
	}
	if graph["2"].Inputs["image"] != "mask-1.png" {
		t.Fatalf("mask node = %+v", graph["2"].Inputs)
	}
	if graph["3"].Inputs["text"] != "修手" {
		t.Fatalf("prompt = %+v", graph["3"].Inputs)
	}

	if _, err := rewriteWorkflow(`{"1":{"inputs":{"text":""},"_meta":{"title":"PROMPT"}}}`, JobRequest{
		Mode:      JobModeInpaint,
		Prompt:    "x",
		ImageName: "a.png",
		MaskName:  "b.png",
	}, nil); !apperr.Is(err, "PROVIDER_WORKFLOW") {
		t.Fatalf("missing mask error = %v", err)
	}
}

func TestComfyUploadImage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/upload/image" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.FormValue("type") != "input" {
			t.Errorf("type field = %q", r.FormValue("type"))
		}
		file, header, err := r.FormFile("image")
		if err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		_, _ = io.ReadAll(file)
		if header.Filename != "pixelbench-base.png" {
			t.Errorf("filename = %q", header.Filename)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"name": "x.png", "subfolder": "sub"})
	}))
	defer server.Close()

	c := &comfy{base: server.URL, client: httpClient(5 * time.Second)}
	name, err := c.uploadImage(context.Background(), "pixelbench-base.png", []byte{1, 2, 3})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if name != "sub/x.png" {
		t.Fatalf("name = %q", name)
	}
}

func TestInpaintRequestValidation(t *testing.T) {
	if _, err := (JobRequest{Mode: JobModeInpaint, Prompt: "x"}).normalize(ProviderComfyUI); !apperr.Is(err, "INVALID_INPAINT") {
		t.Fatalf("missing masks error = %v", err)
	}
	if _, err := (JobRequest{Mode: "boss", Prompt: "x"}).normalize(ProviderComfyUI); !apperr.Is(err, "INVALID_MODE") {
		t.Fatalf("bad mode error = %v", err)
	}
	out, err := (JobRequest{
		Mode:      JobModeInpaint,
		Prompt:    "x",
		Width:     700,
		Height:    300,
		Count:     4,
		BaseImage: dataURL(testMaskPNG(t)),
		Mask:      dataURL(testMaskPNG(t)),
	}).normalize(ProviderOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if out.Width%8 != 0 || out.Height%8 != 0 || out.Count != 1 {
		t.Fatalf("normalized = %+v", out)
	}
}

func TestEditProviderRouting(t *testing.T) {
	pngBytes := tinyPNG(t)
	maskBytes := testMaskPNG(t)
	enc, err := secure.Protect("edit-test-key")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, mode, base, key, model string
		wantEndpoint, wantModel      string
		wantError                    bool
	}{
		{"shared ignores independent config", EditProviderShared, "edit", enc, "edit-model", "image", "edit-model", false},
		{"shared ignores invalid independent config", EditProviderShared, "not-a-url", "invalid-encrypted-key", "", "image", "image-model", false},
		{"own endpoint", EditProviderOwn, "edit", enc, "edit-model", "edit", "edit-model", false},
		{"own model fallback", EditProviderOwn, "edit", enc, "", "edit", "image-model", false},
		{"legacy endpoint", "", "edit", enc, "edit-model", "edit", "edit-model", false},
		{"own missing key", EditProviderOwn, "edit", "", "", "", "", true},
		{"own missing address", EditProviderOwn, "", enc, "", "", "", true},
		{"own empty", EditProviderOwn, "", "", "", "", "", true},
		{"legacy address only", "", "edit", "", "", "", "", true},
		{"legacy key only", "", "", enc, "", "", "", true},
		{"own invalid address", EditProviderOwn, "not-a-url", enc, "", "", "", true},
		{"own corrupt key", EditProviderOwn, "edit", "invalid-encrypted-key", "", "", "", true},
	} {
		for _, flow := range []string{"inpaint", "reference"} {
			t.Run(tt.name+"/"+flow, func(t *testing.T) {
				var imageHits, editHits atomic.Int32
				handler := func(endpoint, key string, hits *atomic.Int32) http.HandlerFunc {
					return func(w http.ResponseWriter, r *http.Request) {
						hits.Add(1)
						if endpoint != tt.wantEndpoint || r.URL.Path != "/images/edits" || r.Header.Get("Authorization") != "Bearer "+key {
							t.Errorf("unexpected endpoint=%q path=%q auth=%q", endpoint, r.URL.Path, r.Header.Get("Authorization"))
						}
						if err := r.ParseMultipartForm(8 << 20); err != nil {
							t.Errorf("multipart: %v", err)
						} else {
							defer r.MultipartForm.RemoveAll()
							if model := r.FormValue("model"); model != tt.wantModel {
								t.Errorf("edit model=%q want=%q", model, tt.wantModel)
							}
						}
						_ = json.NewEncoder(w).Encode(map[string]any{
							"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(pngBytes)}},
						})
					}
				}
				imageServer := httptest.NewServer(handler("image", "image-test-key", &imageHits))
				defer imageServer.Close()
				editServer := httptest.NewServer(handler("edit", "edit-test-key", &editHits))
				defer editServer.Close()
				settings := testOpenAISettings(t, imageServer.URL, "image-test-key", "image-model")
				settings.OpenAI.EditProvider, settings.OpenAI.EditModel = tt.mode, tt.model
				settings.OpenAI.EditBaseURL, settings.OpenAI.EditAPIKeyEnc = tt.base, tt.key
				if tt.base == "edit" {
					settings.OpenAI.EditBaseURL = editServer.URL
				}
				provider, err := newOpenAI(settings)
				if err != nil {
					t.Fatal(err)
				}
				req := JobRequest{Prompt: "edit", Count: 1, Width: 32, Height: 32}
				if flow == "inpaint" {
					req.Mode, req.BaseImage, req.Mask = JobModeInpaint, dataURL(pngBytes), dataURL(maskBytes)
				} else {
					req.ReferenceImage = dataURL(pngBytes)
				}
				images, err := provider.Generate(context.Background(), req, nil)
				if tt.wantError {
					if err == nil {
						t.Fatal("expected local configuration error")
					}
					if imageHits.Load() != 0 || editHits.Load() != 0 {
						t.Fatalf("incomplete own config sent requests: image=%d edit=%d", imageHits.Load(), editHits.Load())
					}
					return
				}
				if err != nil || len(images) != 1 {
					t.Fatalf("images=%d err=%v", len(images), err)
				}
				if tt.wantEndpoint == "image" && (imageHits.Load() != 1 || editHits.Load() != 0) || tt.wantEndpoint == "edit" && (editHits.Load() != 1 || imageHits.Load() != 0) {
					t.Fatalf("endpoint hits: image=%d edit=%d", imageHits.Load(), editHits.Load())
				}
			})
		}
	}
}

func TestEditModelErrorDiagnosisUsesEditCredentials(t *testing.T) {
	var imageHits, editHits, modelHits atomic.Int32
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		imageHits.Add(1)
		t.Error("edit diagnostics used image endpoint")
		http.Error(w, "unexpected image request", http.StatusBadRequest)
	}))
	defer imageServer.Close()
	editServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer edit-test-key" {
			t.Errorf("authorization=%q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/images/edits":
			editHits.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"model_not_found","message":"edit model not found"}}`)
		case "/models":
			modelHits.Add(1)
			_, _ = io.WriteString(w, `{"data":[{"id":"available-edit-model"}]}`)
		default:
			t.Errorf("unexpected edit path=%q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer editServer.Close()
	settings := testOpenAISettings(t, imageServer.URL, "image-test-key", "image-model")
	settings.OpenAI.EditProvider, settings.OpenAI.EditBaseURL = EditProviderOwn, editServer.URL
	settings.OpenAI.EditModel = "edit-model"
	enc, err := secure.Protect("edit-test-key")
	if err != nil {
		t.Fatal(err)
	}
	settings.OpenAI.EditAPIKeyEnc = enc
	provider, err := newOpenAI(settings)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.reference(context.Background(), JobRequest{ReferenceImage: dataURL(tinyPNG(t))}, nil)
	if !apperr.Is(err, "PROVIDER_MODEL") || imageHits.Load() != 0 || editHits.Load() != 1 || modelHits.Load() != 1 {
		t.Fatalf("err=%v image=%d edit=%d models=%d", err, imageHits.Load(), editHits.Load(), modelHits.Load())
	}
}

func TestInpaintUsesIndependentEditEndpointAndKey(t *testing.T) {
	generateHit := false
	genServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		generateHit = true
		http.Error(w, "generation is not used for inpaint", http.StatusBadRequest)
	}))
	defer genServer.Close()

	editHit := false
	var authorization string
	editServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/images/edits" {
			http.NotFound(w, r)
			return
		}
		editHit = true
		authorization = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(tinyPNG(t))}},
		})
	}))
	defer editServer.Close()

	settings := testOpenAISettings(t, genServer.URL, "image-key", "gen-model")
	settings.OpenAI.EditBaseURL = editServer.URL
	settings.OpenAI.EditModel = "edit-model"
	enc, err := secure.Protect("edit-key")
	if err != nil {
		t.Fatal(err)
	}
	settings.OpenAI.EditAPIKeyEnc = enc

	provider, err := newOpenAI(settings)
	if err != nil {
		t.Fatal(err)
	}
	images, err := provider.inpaint(context.Background(), JobRequest{
		Prompt:    "把灯笼点亮",
		Width:     64,
		Height:    64,
		Count:     1,
		BaseImage: dataURL(tinyPNG(t)),
		Mask:      dataURL(testMaskPNG(t)),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 {
		t.Fatalf("images = %d", len(images))
	}
	if !editHit {
		t.Fatal("edit endpoint was not called")
	}
	if generateHit {
		t.Fatal("image endpoint was called for an inpaint job")
	}
	if authorization != "Bearer edit-key" {
		t.Fatalf("authorization = %q", authorization)
	}
}
