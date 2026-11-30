package generate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pixelbench/internal/fsutil"
)

func TestBuiltinSDXLDualOutputKeepsCandidateCount(t *testing.T) {
	target := tinyPNG(t)
	source := sourcePNGMetadata(target, "source-marker")
	var downloaded []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			io.WriteString(w, `{"prompt_id":"p1"}`)
		case "/history/p1":
			io.WriteString(w, `{"p1":{"status":{"completed":true},"outputs":{"01-preview":{"images":[{"filename":"preview.png","type":"output"}]},"17":{"images":[{"filename":"s0.png","type":"output"},{"filename":"s1.png","type":"output"}]},"9":{"images":[{"filename":"t0.png","type":"output"},{"filename":"t1.png","type":"output"}]}}}}`)
		case "/view":
			name := r.URL.Query().Get("filename")
			downloaded = append(downloaded, name)
			if name[0] == 's' {
				w.Write(source)
			} else {
				w.Write(target)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := newComfy(ComfyConfig{BaseURL: server.URL, Workflow: sdxlWorkflow})
	if err != nil {
		t.Fatal(err)
	}
	images, err := c.Generate(context.Background(), JobRequest{Prompt: "a shop", Width: 64, Height: 64, Count: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 || !bytes.Equal(images[0].Data, target) || !bytes.Equal(images[1].Data, target) {
		t.Fatalf("dual outputs replaced candidates: images=%d downloads=%v", len(images), downloaded)
	}
	for i, item := range images {
		if !bytes.Equal(item.SourceData, source) || item.SourceNode != "17" {
			t.Fatalf("candidate %d lost paired source; downloads=%v", i, downloaded)
		}
	}
	if len(downloaded) != 4 {
		t.Fatalf("downloads=%v; want only two pairs", downloaded)
	}
}

// Insert a valid ancillary tEXt chunk before IEND, as ComfyUI does for prompts.
func sourcePNGMetadata(data []byte, text string) []byte {
	payload := []byte("Comment\x00" + text)
	chunk := make([]byte, 12+len(payload))
	binary.BigEndian.PutUint32(chunk[:4], uint32(len(payload)))
	copy(chunk[4:8], "tEXt")
	copy(chunk[8:], payload)
	binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
	out := append([]byte(nil), data[:len(data)-12]...)
	out = append(out, chunk...)
	return append(out, data[len(data)-12:]...)
}

func TestStoreImagesRetainsOriginalPNG(t *testing.T) {
	root := t.TempDir()
	target := tinyPNG(t)
	source := sourcePNGMetadata(target, "original-metadata")
	item := GeneratedImage{Data: target, Format: "png", SourceData: source, SourceNode: "source-node"}
	saved, err := (&Manager{}).storeImages(root, "test", []GeneratedImage{item}, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(generatedDir(root, "test"), "000.source.png"))
	if err != nil {
		t.Fatalf("original source was not stored: %v", err)
	}
	if !bytes.Equal(data, source) {
		t.Fatal("original PNG bytes changed")
	}
	raw, _ := json.Marshal(saved[0])
	var meta map[string]any
	json.Unmarshal(raw, &meta)
	if meta["sourceFile"] != "000.source.png" {
		t.Fatalf("missing source contract: %s", raw)
	}
	wantHash := sha256.Sum256(source)
	if saved[0].SourceHash != fmt.Sprintf("%x", wantHash) || saved[0].SourceNode != "source-node" || saved[0].SourceWidth != 8 || saved[0].SourceHeight != 6 {
		t.Fatalf("source metadata = %+v", saved[0])
	}
	for _, key := range []string{"sourceFile", "sourceWidth", "sourceHeight", "sourceHash", "sourceNode"} {
		if _, ok := meta[key]; !ok {
			t.Fatalf("missing JSON field %s", key)
		}
	}
	plain, _ := json.Marshal(JobImage{})
	if strings.Contains(string(plain), "source") {
		t.Fatalf("optional fields not omitted: %s", plain)
	}
}

func TestBuiltinSDXLMissingSourcesFailBeforeDownload(t *testing.T) {
	for _, outputs := range []string{
		`{}`,
		`{"9":{"images":[{"filename":"result.png"}]}}`,
		`{"9":{"images":[{"filename":"result.png"},{"filename":"other.png"}]},"17":{"images":[{"filename":"source.png"}]}}`,
	} {
		t.Run(outputs, func(t *testing.T) {
			var downloads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/prompt":
					io.WriteString(w, `{"prompt_id":"p"}`)
				case "/history/p":
					io.WriteString(w, `{"p":{"status":{"completed":true},"outputs":`+outputs+`}}`)
				case "/view":
					downloads.Add(1)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			c, err := newComfy(ComfyConfig{BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			images, err := c.Generate(ctx, JobRequest{Prompt: "a shop", Width: 64, Height: 64, Count: 1}, nil)
			if err == nil || images != nil || downloads.Load() != 0 || (!strings.Contains(err.Error(), "缺少") && !strings.Contains(err.Error(), "数量不匹配")) {
				t.Fatalf("missing/mismatched source: images=%+v err=%v downloads=%d", images, err, downloads.Load())
			}
		})
	}
}

func TestComfyPairsUseRolesAndBatchOrder(t *testing.T) {
	workflow := []byte(`{"zz":{"class_type":"SaveImage","_meta":{"title":"PIXELBENCH_RESULT"}},"aa":{"class_type":"SaveImage","_meta":{"title":"PIXELBENCH_SOURCE"}},"00":{"class_type":"SaveImage","_meta":{"title":"preview"}}}`)
	var entry comfyHistoryEntry
	if err := json.Unmarshal([]byte(`{"outputs":{"zz":{"images":[{"filename":"result-7.png"},{"filename":"result-1.png"}]},"aa":{"images":[{"filename":"source-9.png"},{"filename":"source-2.png"}]},"00":{"images":[{"filename":"preview.png"}]}}}`), &entry); err != nil {
		t.Fatal(err)
	}
	pairs, err := collectComfyImagePairs(workflow, entry, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 || pairs[0].result.Filename != "result-7.png" || pairs[0].source.Filename != "source-9.png" || pairs[1].source.Filename != "source-2.png" || pairs[0].sourceNode != "aa" {
		t.Fatalf("pairs=%+v", pairs)
	}
	for _, tc := range []struct {
		name, outputs string
		count         int
	}{
		{"missing source", `{"zz":{"images":[{"filename":"r.png"}]}}`, 1},
		{"missing result", `{"aa":{"images":[{"filename":"s.png"}]}}`, 1},
		{"unequal", `{"zz":{"images":[{"filename":"r.png"},{"filename":"r2.png"}]},"aa":{"images":[{"filename":"s.png"}]}}`, 2},
		{"wrong batch", `{"zz":{"images":[{"filename":"r.png"}]},"aa":{"images":[{"filename":"s.png"}]}}`, 2},
		{"empty member", `{"zz":{"images":[{"filename":"r.png"},{}]},"aa":{"images":[{"filename":"s.png"},{"filename":"s2.png"}]}}`, 2},
		{"temp member", `{"zz":{"images":[{"filename":"r.png"}]},"aa":{"images":[{"filename":"s.png","type":"temp"}]}}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bad comfyHistoryEntry
			json.Unmarshal([]byte(`{"outputs":`+tc.outputs+`}`), &bad)
			if _, err := collectComfyImagePairs(workflow, bad, tc.count); err == nil {
				t.Fatal("expected explicit pairing error")
			}
		})
	}
	duplicate := bytes.Replace(workflow, []byte(`"preview"`), []byte(`"PIXELBENCH_SOURCE"`), 1)
	if _, err := collectComfyImagePairs(duplicate, entry, 2); err == nil {
		t.Fatal("duplicate role accepted")
	}
	missing := bytes.Replace(workflow, []byte(`"PIXELBENCH_SOURCE"`), []byte(`"unmarked"`), 1)
	if _, err := collectComfyImagePairs(missing, entry, 2); err == nil {
		t.Fatal("missing role accepted")
	}
	// The old collector remains a sorted, filtered single-output path.
	if got := collectComfyImages(entry); len(got) != 5 || got[0].Filename != "preview.png" {
		t.Fatalf("legacy collector changed: %+v", got)
	}
}

func TestBuiltinSDXLSourceBypassScopeAndWiring(t *testing.T) {
	for _, tc := range []struct {
		name       string
		req        JobRequest
		wantSource bool
	}{
		{"generate", JobRequest{}, true},
		{"explicit generate", JobRequest{Mode: JobModeGenerate}, true},
		{"reference", JobRequest{ReferenceName: "ref.png"}, true},
		{"inpaint", JobRequest{Mode: JobModeInpaint, ImageName: "base.png", MaskName: "mask.png"}, false},
		{"map", JobRequest{MapID: "map"}, false},
		{"map purpose", JobRequest{MapPurpose: "tile"}, false},
		{"outpaint", JobRequest{Mode: JobModeInpaint, MapPurpose: "outpaint", ImageName: "base.png", MaskName: "mask.png"}, false},
		{"stitch", JobRequest{StitchWorkspaceID: "workspace"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			req.Prompt = "a shop"
			req.Width = 64
			req.Height = 80
			req.Count = 2
			raw, err := rewriteWorkflow(sdxlWorkflow, req, nil)
			if err != nil {
				t.Fatal(err)
			}
			if req.ReferenceName != "" {
				c := &comfy{}
				raw, err = c.applyReferenceGraph(raw, req)
				if err != nil {
					t.Fatal(err)
				}
			}
			var graph map[string]any
			json.Unmarshal(raw, &graph)
			samplers, decoders, sources := 0, 0, 0
			for _, value := range graph {
				node, _ := value.(map[string]any)
				switch classOf(node) {
				case "KSampler":
					samplers++
				case "VAEDecode":
					decoders++
				}
				if nodeTitle(node) == comfySourceTitle {
					sources++
					if !linksTo(node, "images", "8") {
						t.Fatal("source is not directly linked to VAEDecode")
					}
				}
			}
			if samplers != 1 || decoders != 1 || (sources == 1) != tc.wantSource {
				t.Fatalf("samplers=%d decoders=%d sources=%d", samplers, decoders, sources)
			}
			result := graph["9"].(map[string]any)
			if !linksTo(result, "images", "16") {
				t.Fatal("target output path changed")
			}
			down := nodeInputs(graph["16"].(map[string]any))
			if down["width"] != float64(64) || down["height"] != float64(80) {
				t.Fatalf("target dimensions changed: %+v", down)
			}
		})
	}
	custom := `{"1":{"class_type":"CLIPTextEncode","_meta":{"title":"PROMPT"},"inputs":{"text":"old"}},"2":{"class_type":"SaveImage","inputs":{"images":["3",0]}}}`
	out, err := rewriteWorkflow(custom, JobRequest{Prompt: "a shop"}, nil)
	if err != nil || bytes.Contains(out, []byte(comfySourceTitle)) || builtinSDXLSource(custom, JobRequest{}) {
		t.Fatalf("custom workflow opted into source: %s, %v", out, err)
	}
}

func TestLegacyComfyModesDoNotDownloadSource(t *testing.T) {
	custom := `{"6":{"class_type":"CLIPTextEncode","_meta":{"title":"PROMPT"},"inputs":{"text":""}},"9":{"class_type":"SaveImage","inputs":{"images":["8",0]}}}`
	for _, tc := range []struct {
		name, workflow string
		req            JobRequest
	}{
		{"custom", custom, JobRequest{}},
		{"map", sdxlWorkflow, JobRequest{MapID: "map"}},
		{"inpaint", sdxlWorkflow, JobRequest{Mode: JobModeInpaint, BaseImage: dataURL(tinyPNG(t)), Mask: dataURL(tinyPNG(t))}},
		{"outpaint", sdxlWorkflow, JobRequest{Mode: JobModeInpaint, MapPurpose: "outpaint", BaseImage: dataURL(tinyPNG(t)), Mask: dataURL(tinyPNG(t))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var views atomic.Int32
			png := tinyPNG(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/upload/image":
					io.WriteString(w, `{"name":"uploaded.png"}`)
				case "/prompt":
					var payload struct {
						Prompt map[string]any `json:"prompt"`
					}
					json.NewDecoder(r.Body).Decode(&payload)
					for _, raw := range payload.Prompt {
						node, _ := raw.(map[string]any)
						if nodeTitle(node) == comfySourceTitle {
							t.Error("legacy request submitted source SaveImage")
						}
					}
					io.WriteString(w, `{"prompt_id":"p"}`)
				case "/history/p":
					io.WriteString(w, `{"p":{"status":{"completed":true},"outputs":{"9":{"images":[{"filename":"result.png","type":"output"}]}}}}`)
				case "/view":
					views.Add(1)
					w.Write(png)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			c, err := newComfy(ComfyConfig{BaseURL: server.URL, Workflow: tc.workflow})
			if err != nil {
				t.Fatal(err)
			}
			req := tc.req
			req.Prompt = "a shop"
			req.Width = 64
			req.Height = 64
			req.Count = 1
			images, err := c.Generate(context.Background(), req, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(images) != 1 || images[0].SourceData != nil || views.Load() != 1 {
				t.Fatalf("legacy images=%+v views=%d", images, views.Load())
			}
		})
	}
}

func sourcePNGWithBounds(t *testing.T, width, height uint32) []byte {
	t.Helper()
	data := append([]byte(nil), tinyPNG(t)...)
	binary.BigEndian.PutUint32(data[16:20], width)
	binary.BigEndian.PutUint32(data[20:24], height)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	return data
}

func TestStoreImagesRejectsInvalidSourceAndRollsBack(t *testing.T) {
	png := tinyPNG(t)
	var jpg bytes.Buffer
	img, _, _ := image.Decode(bytes.NewReader(png))
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"missing", nil}, {"empty", []byte{}}, {"jpeg", jpg.Bytes()}, {"garbage", []byte("not PNG")},
		{"truncated", png[:40]}, {"byte budget", make([]byte, maxSourceBytes+1)},
		{"side budget", sourcePNGWithBounds(t, 8193, 1)}, {"pixel budget", sourcePNGWithBounds(t, 8192, 8192)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := generatedDir(root, "test")
			os.MkdirAll(dir, 0o755)
			sentinel := filepath.Join(dir, "keep.txt")
			os.WriteFile(sentinel, []byte("keep"), 0o644)
			images := []GeneratedImage{{Data: png, SourceData: png, SourceNode: "17"}, {Data: png, SourceData: tc.data, SourceNode: "17"}}
			saved, err := (&Manager{}).storeImages(root, "test", images, 2)
			if err == nil || saved != nil {
				t.Fatalf("bad source accepted: %+v, %v", saved, err)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 1 || entries[0].Name() != "keep.txt" {
				t.Fatalf("partial files leaked / unrelated file removed: %v", entries)
			}
		})
	}
}

func TestStoreImagesPairWriteFailurePreservesExistingFiles(t *testing.T) {
	root := t.TempDir()
	dir := generatedDir(root, "test")
	os.MkdirAll(dir, 0o755)
	collision := filepath.Join(dir, "000.source.png")
	original := []byte("pre-existing source")
	os.WriteFile(collision, original, 0o644)
	saved, err := (&Manager{}).storeImages(root, "test", []GeneratedImage{{Data: tinyPNG(t), SourceData: tinyPNG(t)}}, 1)
	if err == nil || saved != nil {
		t.Fatalf("expected write failure: %+v, %v", saved, err)
	}
	data, _ := os.ReadFile(collision)
	if !bytes.Equal(data, original) {
		t.Fatal("pre-existing file changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "000.png")); !os.IsNotExist(err) {
		t.Fatalf("half pair survived: %v", err)
	}
}

func TestStoreImagesJPEGResultStillBecomesPNG(t *testing.T) {
	pngBytes := tinyPNG(t)
	img, _, _ := image.Decode(bytes.NewReader(pngBytes))
	var jpg bytes.Buffer
	jpeg.Encode(&jpg, img, nil)
	root := t.TempDir()
	saved, err := (&Manager{}).storeImages(root, "test", []GeneratedImage{{Data: jpg.Bytes(), Format: "jpeg", SourceData: pngBytes}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(generatedDir(root, "test"), saved[0].File))
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if saved[0].SourceNode != "" || saved[0].SourceFile != "000.source.png" {
		t.Fatalf("source node must remain optional: %+v", saved[0])
	}
	// With no source, preserve the legacy behavior and omit all source JSON fields.
	legacy, err := (&Manager{}).storeImages(t.TempDir(), "test", []GeneratedImage{{Data: jpg.Bytes(), Format: "jpeg"}}, 1)
	if err != nil || legacy[0].SourceFile != "" {
		t.Fatalf("legacy=%+v err=%v", legacy, err)
	}
}

type pairedSourceProvider struct {
	image   GeneratedImage
	started chan struct{}
	release chan struct{}
	ctx     context.Context
}

func (p *pairedSourceProvider) ID() string { return ProviderOpenAI }
func (p *pairedSourceProvider) Test(context.Context) (TestResult, error) {
	return TestResult{OK: true}, nil
}
func (p *pairedSourceProvider) Generate(ctx context.Context, _ JobRequest, _ ProgressFunc) ([]GeneratedImage, error) {
	p.ctx = ctx
	if p.started != nil {
		close(p.started)
		<-p.release
	} // Intentionally ignore cancellation to test queue guards.
	return []GeneratedImage{p.image}, nil
}

func TestManagerPersistsRestoresAndDeletesSourcePair(t *testing.T) {
	root := t.TempDir()
	data := tinyPNG(t)
	manager := testManager(t, &pairedSourceProvider{image: GeneratedImage{Data: data, SourceData: data, SourceNode: "17"}})
	job, err := manager.Submit(root, JobRequest{Provider: ProviderOpenAI, Prompt: "a shop", Count: 1})
	if err != nil {
		t.Fatal(err)
	}
	done := waitFor(t, manager, job.ID, JobDone)
	manager.wg.Wait()
	restored := testManager(t, &fakeProvider{})
	jobs := restored.Restore(root)
	if len(jobs) != 1 || len(jobs[0].Images) != 1 || jobs[0].Images[0].SourceHash != done.Images[0].SourceHash || jobs[0].Images[0].SourceNode != "17" {
		t.Fatalf("restored source=%+v", jobs)
	}
	path, err := GeneratedFile(root, job.ID, done.Images[0].SourceFile)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); !bytes.Equal(raw, data) {
		t.Fatal("restored original changed")
	}
	if err := restored.Delete(job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(generatedDir(root, job.ID)); !os.IsNotExist(err) {
		t.Fatalf("source pair survived delete: %v", err)
	}
}

// Cancel deterministically at storage boundaries, including between the two
// writes. Wrapping a real context keeps Done/Err behavior consistent thereafter.
type cancelAtSourceCheck struct {
	context.Context
	cancel context.CancelFunc
	checks int
	at     int
}

func (c *cancelAtSourceCheck) Err() error {
	c.checks++
	if c.checks == c.at {
		c.cancel()
	}
	return c.Context.Err()
}

func TestStoreImagesCancellationRollsBackOnlyCreatedFiles(t *testing.T) {
	for _, at := range []int{1, 5, 7} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &cancelAtSourceCheck{Context: base, cancel: cancel, at: at}
			root := t.TempDir()
			dir := generatedDir(root, "test")
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0o644)
			data := tinyPNG(t)
			item := GeneratedImage{Data: data, SourceData: data, SourceNode: "17"}
			saved, err := (&Manager{}).storeImagesContext(ctx, root, "test", []GeneratedImage{item, item}, 2)
			if !errors.Is(err, context.Canceled) || saved != nil {
				t.Fatalf("cancellation at check %d: saved=%+v err=%v", at, saved, err)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 1 || entries[0].Name() != "keep.txt" {
				t.Fatalf("cancellation leaked files: %v", entries)
			}
		})
	}
}

func TestFailedSourcePairNeverAppearsInJobResults(t *testing.T) {
	root := t.TempDir()
	manager := testManager(t, &pairedSourceProvider{image: GeneratedImage{Data: tinyPNG(t), SourceData: []byte("broken"), SourceNode: "17"}})
	job, err := manager.Submit(root, JobRequest{Provider: ProviderOpenAI, Prompt: "a shop", Count: 1})
	if err != nil {
		t.Fatal(err)
	}
	failed := waitFor(t, manager, job.ID, JobFailed)
	manager.wg.Wait()
	if len(failed.Images) != 0 || failed.Error == "" {
		t.Fatalf("partial failed result published: %+v", failed)
	}
	var persisted Job
	if err := fsutil.ReadJSON(filepath.Join(jobsDir(root), job.ID+".json"), &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.State != JobFailed || len(persisted.Images) != 0 {
		t.Fatalf("partial failed result persisted: %+v", persisted)
	}
}

func TestCanceledDeletedOrDetachedJobCannotPublishSourcePair(t *testing.T) {
	for _, action := range []string{"cancel", "delete", "detach"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			data := tinyPNG(t)
			provider := &pairedSourceProvider{image: GeneratedImage{Data: data, SourceData: data, SourceNode: "17"}, started: make(chan struct{}), release: make(chan struct{})}
			manager := testManager(t, provider)
			job, err := manager.Submit(root, JobRequest{Provider: ProviderOpenAI, Prompt: "a shop", Count: 1})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-provider.started:
			case <-time.After(3 * time.Second):
				t.Fatal("provider not started")
			}
			if action == "detach" {
				detached := make(chan struct{})
				go func() { manager.Detach(); close(detached) }()
				// Detach must cancel before waiting for the deliberately uncooperative provider.
				select {
				case <-provider.ctx.Done():
				case <-time.After(3 * time.Second):
					t.Fatal("detach did not cancel run")
				}
				close(provider.release)
				<-detached
			} else {
				if _, err := manager.Cancel(job.ID); err != nil {
					t.Fatal(err)
				}
				if action == "delete" {
					if err := manager.Delete(job.ID); err != nil {
						t.Fatal(err)
					}
				}
				close(provider.release)
			}
			manager.wg.Wait()
			for _, current := range manager.List() {
				if current.State == JobDone || len(current.Images) != 0 {
					t.Fatalf("canceled task revived: %+v", current)
				}
			}
			entries, _ := os.ReadDir(generatedDir(root, job.ID))
			if len(entries) != 0 {
				t.Fatalf("canceled source files survived: %v", entries)
			}
		})
	}
}
