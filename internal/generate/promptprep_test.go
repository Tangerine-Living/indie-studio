package generate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
)

func prepSnapshot(settings Settings) PromptSnapshot {
	return NewPromptSnapshot("synthetic-project", project.Settings{}, settings)
}

func prepRequest(input LocalPromptInput, id string) JobRequest {
	return JobRequest{Prompt: input.Prompt, NegativePrompt: input.NegativePrompt, Mode: input.Mode, PreparedPromptID: id, Provider: ProviderComfyUI, Width: 512, Height: 512, Count: 1}
}

func mustPrepare(t *testing.T, p *PromptPreparer, input LocalPromptInput, snapshot PromptSnapshot) PreparedLocalPrompt {
	t.Helper()
	view, err := p.Prepare(input, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestPreparedPromptContractNoNetworkAndRedactedTarget(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "must not call", 500) }))
	defer server.Close()
	settings := testOpenAISettings(t, strings.Replace(server.URL, "://", "://synthetic-user:synthetic-password@", 1)+"/v1?token=query-secret#fragment-secret", "synthetic-key", "image")
	settings.OpenAI.TextModel = "synthetic-chat"
	p := NewPromptPreparer()
	snapshot := prepSnapshot(settings)
	snapshot.style.StylePrompt = "琉璃质感"
	snapshot.profile.Trigger = "clockwork-trigger"
	view := mustPrepare(t, p, LocalPromptInput{Prompt: "  像素风角色  ", NegativePrompt: "  模糊  "}, snapshot)
	if view.OriginalPrompt != "像素风角色" || view.OriginalNegative != "模糊" || !view.NeedsTranslation || view.Prompt != "" || view.Negative != "" {
		t.Fatalf("view=%+v", view)
	}
	if !strings.Contains(view.EffectivePrompt, "琉璃质感") || !strings.HasPrefix(view.EffectivePrompt, "clockwork-trigger, ") || view.EffectiveNegative != "模糊" {
		t.Fatalf("effective=%q / %q", view.EffectivePrompt, view.EffectiveNegative)
	}
	if view.TextTarget.BaseURL != server.URL+"/v1" || view.TextTarget.Model != "synthetic-chat" {
		t.Fatalf("target=%+v", view.TextTarget)
	}
	expires, err := time.Parse(time.RFC3339Nano, view.ExpiresAt)
	if err != nil || time.Until(expires) < 5*time.Minute || time.Until(expires) > 10*time.Minute {
		t.Fatalf("expires=%q err=%v", view.ExpiresAt, err)
	}
	raw := string(mustJSON(t, view))
	for _, secret := range []string{"synthetic-user", "synthetic-password", "query-secret", "fragment-secret", "synthetic-key", "APIKey"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("view leaks %s", secret)
		}
	}
	var fields map[string]any
	_ = json.Unmarshal([]byte(raw), &fields)
	for _, field := range []string{"preparedId", "originalPrompt", "originalNegative", "effectivePrompt", "effectiveNegative", "prompt", "negative", "needsTranslation", "source", "textTarget", "expiresAt"} {
		if _, ok := fields[field]; !ok {
			t.Fatalf("missing contract field %q", field)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("Prepare made a network request")
	}
	inpaint := mustPrepare(t, p, LocalPromptInput{Prompt: "knight", Mode: " INPAINT "}, snapshot)
	if inpaint.EffectivePrompt != "clockwork-trigger, knight" || inpaint.NeedsTranslation {
		t.Fatalf("inpaint applied project style: %+v", inpaint)
	}
}

func TestPreparedPromptLocalConsumeAndReplay(t *testing.T) {
	p := NewPromptPreparer()
	snapshot := prepSnapshot(defaults())
	snapshot.style = project.StyleGuide{Outline: "1px-dark", StylePrompt: "pixel art"}
	snapshot.profile = project.GenerationProfile{Trigger: "clockwork-trigger", Seed: 128}
	input := LocalPromptInput{Prompt: "  骑士, (red coat:1.2), 2 figures ", NegativePrompt: " 模糊 "}
	view := mustPrepare(t, p, input, snapshot)
	if view.NeedsTranslation || view.Source != "dictionary" || hasCJK(view.Prompt+view.Negative) {
		t.Fatalf("view=%+v", view)
	}
	reused, err := p.Translate(view.PreparedID, func() (PromptSnapshot, error) { return snapshot, nil })
	if err != nil || reused != view {
		t.Fatalf("local reuse=%+v err=%v", reused, err)
	}
	req, err := p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot)
	if err != nil || !req.PromptsPrepared || req.PreparedPromptID != "" || req.Prompt != view.Prompt || req.NegativePrompt != view.Negative || req.Seed != 128 {
		t.Fatalf("consume=%+v err=%v", req, err)
	}
	req = ApplyStyle(req, snapshot.style)
	req = decorateRequest(req, &ProfileBindings{Trigger: snapshot.profile.Trigger})
	if req.Prompt != view.Prompt || strings.Count(req.Prompt, "clockwork-trigger") != 1 || strings.Count(req.Prompt, "pixel art") != 1 {
		t.Fatalf("style/trigger duplicated: %q", req.Prompt)
	}
	if _, err := p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot); !apperr.Is(err, "PREPARED_PROMPT_NOT_FOUND") {
		t.Fatalf("replay=%v", err)
	}
	if _, err := p.Translate(view.PreparedID, func() (PromptSnapshot, error) { return snapshot, nil }); !apperr.Is(err, "PREPARED_PROMPT_NOT_FOUND") {
		t.Fatalf("translate replay=%v", err)
	}
	var forged JobRequest
	if err := json.Unmarshal([]byte(`{"prompt":"knight","promptsPrepared":true,"PromptsPrepared":true}`), &forged); err != nil || forged.PromptsPrepared {
		t.Fatalf("frontend could forge internal marker: err=%v", err)
	}
}

func TestPreparedPromptInvalidationBeforeAnyRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "must not call", 500) }))
	defer server.Close()
	initial := prepSnapshot(testOpenAISettings(t, server.URL, "synthetic-key", "image"))
	for _, tc := range []struct {
		name, code string
		change     func(*PromptSnapshot)
	}{
		{"project", "PROJECT_CHANGED", func(s *PromptSnapshot) { s.root = "another-project" }},
		{"style", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.style.StylePrompt = "new style" }},
		{"profile", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.profile.Trigger = "new trigger" }},
		{"profileSeed", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.profile.Seed = 123 }},
		{"textURL", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.settings.OpenAI.BaseURL += "/new" }},
		{"textModel", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.settings.OpenAI.TextModel = "another-model" }},
		{"textMode", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.settings.OpenAI.TextProvider = TextProviderOwn }},
		{"key", "PREPARED_PROMPT_CONFIG_CHANGED", func(s *PromptSnapshot) { s.settings.OpenAI.APIKeyEnc = "changed-encrypted-value" }},
	} {
		for _, operation := range []string{"translate", "consume"} {
			t.Run(tc.name+"/"+operation, func(t *testing.T) {
				p := NewPromptPreparer()
				input := LocalPromptInput{Prompt: "琉璃面具", NegativePrompt: "模糊"}
				if operation == "consume" {
					input.Prompt = "knight"
				}
				view := mustPrepare(t, p, input, initial)
				changed := initial
				tc.change(&changed)
				var err error
				if operation == "translate" {
					_, err = p.Translate(view.PreparedID, func() (PromptSnapshot, error) { return changed, nil })
				} else {
					_, err = p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), changed)
				}
				if !apperr.Is(err, tc.code) {
					t.Fatalf("error=%v want=%s", err, tc.code)
				}
				if len(p.records) != 0 {
					t.Fatal("invalid record was retained")
				}
			})
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("invalidated records made %d requests", calls.Load())
	}
}

func TestPreparedPromptExpiryMismatchCancelAndLimit(t *testing.T) {
	snapshot := prepSnapshot(defaults())
	for _, operation := range []string{"translate", "consume"} {
		t.Run("expiry/"+operation, func(t *testing.T) {
			p := NewPromptPreparer()
			input := LocalPromptInput{Prompt: "knight"}
			view := mustPrepare(t, p, input, snapshot)
			p.now = func() time.Time { return time.Now().Add(8 * time.Minute) }
			var err error
			if operation == "translate" {
				_, err = p.Translate(view.PreparedID, func() (PromptSnapshot, error) { return snapshot, nil })
			} else {
				_, err = p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot)
			}
			if !apperr.Is(err, "PREPARED_PROMPT_EXPIRED") {
				t.Fatalf("expiry=%v", err)
			}
		})
	}
	for _, tc := range []struct {
		name   string
		change func(*JobRequest)
	}{
		{"prompt", func(r *JobRequest) { r.Prompt = "another knight" }},
		{"negative", func(r *JobRequest) { r.NegativePrompt = "watermark" }},
		{"mode", func(r *JobRequest) { r.Mode = JobModeInpaint }},
		{"cloud", func(r *JobRequest) { r.Provider = ProviderOpenAI }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewPromptPreparer()
			input := LocalPromptInput{Prompt: "knight"}
			view := mustPrepare(t, p, input, snapshot)
			req := prepRequest(input, view.PreparedID)
			tc.change(&req)
			if _, err := p.Consume(view.PreparedID, req, snapshot); !apperr.Is(err, "PREPARED_PROMPT_MISMATCH") {
				t.Fatalf("mismatch=%v", err)
			}
		})
	}
	p := NewPromptPreparer()
	view := mustPrepare(t, p, LocalPromptInput{Prompt: "琉璃面具"}, snapshot)
	if _, err := p.Consume(view.PreparedID, prepRequest(LocalPromptInput{Prompt: "琉璃面具"}, view.PreparedID), snapshot); !apperr.Is(err, "PREPARED_PROMPT_NOT_READY") {
		t.Fatalf("not ready=%v", err)
	}
	if err := p.Cancel(view.PreparedID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Translate(view.PreparedID, func() (PromptSnapshot, error) { return snapshot, nil }); !apperr.Is(err, "PREPARED_PROMPT_NOT_FOUND") {
		t.Fatalf("canceled=%v", err)
	}
	if err := p.Cancel(view.PreparedID); !apperr.Is(err, "PREPARED_PROMPT_NOT_FOUND") {
		t.Fatalf("double cancel=%v", err)
	}
	for i := 0; i < 32; i++ {
		mustPrepare(t, p, LocalPromptInput{Prompt: "knight"}, snapshot)
	}
	if _, err := p.Prepare(LocalPromptInput{Prompt: "knight"}, snapshot); !apperr.Is(err, "PREPARED_PROMPT_LIMIT") {
		t.Fatalf("limit=%v", err)
	}
	p.Clear()
	if len(p.records) != 0 {
		t.Fatal("clear did not release cache")
	}
	for _, input := range []LocalPromptInput{{}, {Prompt: "knight", Mode: "unknown"}} {
		if _, err := p.Prepare(input, snapshot); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}

func TestPreparedPromptTranslationConcurrentCancellationAndReuse(t *testing.T) {
	for _, action := range []string{"cancel", "clear", "reuse", "configAfter", "projectAfter", "failure"} {
		t.Run(action, func(t *testing.T) {
			started, release, disconnected := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				close(started)
				select {
				case <-r.Context().Done():
					close(disconnected)
					return
				case <-release:
				}
				if action == "failure" {
					http.Error(w, "synthetic error", 401)
					return
				}
				writeTranslationReply(w, `{"prompt":"glass mask","negative":"blurry"}`, "stop")
			}))
			defer server.Close()
			p := NewPromptPreparer()
			snapshot := prepSnapshot(testOpenAISettings(t, server.URL, "synthetic-key", "image"))
			var current atomic.Pointer[PromptSnapshot]
			current.Store(&snapshot)
			get := func() (PromptSnapshot, error) { return *current.Load(), nil }
			input := LocalPromptInput{Prompt: "琉璃面具", NegativePrompt: "模糊"}
			view := mustPrepare(t, p, input, snapshot)
			type outcome struct {
				view PreparedLocalPrompt
				err  error
			}
			done := make(chan outcome, 1)
			go func() { result, err := p.Translate(view.PreparedID, get); done <- outcome{result, err} }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("HTTP did not start")
			}
			if _, err := p.Translate(view.PreparedID, get); !apperr.Is(err, "PREPARED_PROMPT_BUSY") {
				t.Fatalf("duplicate=%v", err)
			}
			if _, err := p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot); !apperr.Is(err, "PREPARED_PROMPT_NOT_READY") {
				t.Fatalf("in-flight consume=%v", err)
			}
			switch action {
			case "cancel":
				if err := p.Cancel(view.PreparedID); err != nil {
					t.Fatal(err)
				}
			case "clear":
				p.Clear()
			case "configAfter":
				changed := snapshot
				changed.settings.OpenAI.TextModel = "new-model"
				current.Store(&changed)
				close(release)
			case "projectAfter":
				changed := snapshot
				changed.root = "new-project"
				current.Store(&changed)
				close(release)
			default:
				close(release)
			}
			var result outcome
			select {
			case result = <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("translation did not finish")
			}
			if action == "reuse" {
				if result.err != nil || result.view.NeedsTranslation || result.view.Source != "api" || result.view.Prompt != "glass mask" {
					t.Fatalf("translation=%+v err=%v", result.view, result.err)
				}
				again, err := p.Translate(view.PreparedID, get)
				if err != nil || again != result.view {
					t.Fatalf("reuse=%+v err=%v", again, err)
				}
				if _, err = p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot); err != nil {
					t.Fatal(err)
				}
			} else {
				code := "PREPARED_PROMPT_NOT_FOUND"
				switch action {
				case "configAfter":
					code = "PREPARED_PROMPT_CONFIG_CHANGED"
				case "projectAfter":
					code = "PROJECT_CHANGED"
				case "failure":
					code = "PROVIDER_AUTH"
				}
				if !apperr.Is(result.err, code) {
					t.Fatalf("result=%v want=%s", result.err, code)
				}
				if _, err := p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot); !apperr.Is(err, "PREPARED_PROMPT_NOT_FOUND") {
					t.Fatalf("invalid result was consumable: %v", err)
				}
			}
			if action == "cancel" || action == "clear" {
				select {
				case <-disconnected:
				case <-time.After(3 * time.Second):
					t.Fatal("HTTP not canceled")
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("duplicate paid calls=%d", calls.Load())
			}
		})
	}
}

// 验证从批准结果、队列持久化、run 重建请求到最终节点的完整链路。
func TestPreparedPromptQueueSubmitsExactlyApprovedNode6And7(t *testing.T) {
	var node6, node7 string
	var textCalls atomic.Int32
	png := tinyPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat/completions":
			textCalls.Add(1)
			var payload struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if len(payload.Messages) != 2 || !strings.Contains(payload.Messages[1].Content, "琉璃质感") || !strings.Contains(payload.Messages[1].Content, "齿轮触发") {
				t.Error("style/trigger missing from full translation original")
			}
			writeTranslationReply(w, `{"prompt":"clockwork-trigger, glass knight, translucent texture, (red armor:1.2), 2 figures","negative":"blurry, no glass shards"}`, "stop")
		case "/free":
			w.WriteHeader(200)
		case "/prompt":
			var payload struct {
				Prompt map[string]struct {
					Inputs map[string]any `json:"inputs"`
				} `json:"prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			node6, _ = payload.Prompt["6"].Inputs["text"].(string)
			node7, _ = payload.Prompt["7"].Inputs["text"].(string)
			_, _ = io.WriteString(w, `{"prompt_id":"approved"}`)
		case "/history/approved":
			_, _ = io.WriteString(w, `{"approved":{"status":{"status_str":"success","completed":true},"outputs":{"9":{"images":[{"filename":"synthetic.png","type":"output"}]},"17":{"images":[{"filename":"source.png","type":"output"}]}}}}`)
		case "/view":
			_, _ = w.Write(png)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	settings := testOpenAISettings(t, server.URL, "synthetic-key", "image")
	settings.Comfy = ComfyConfig{BaseURL: server.URL, Workflow: sdxlWorkflow, Engine: EngineSDXL, Bindings: &ProfileBindings{Trigger: "齿轮触发"}}
	p := NewPromptPreparer()
	snapshot := prepSnapshot(settings)
	snapshot.profile.Trigger = "齿轮触发"
	snapshot.style.StylePrompt = "琉璃质感"
	input := LocalPromptInput{Prompt: "骑士, (red armor:1.2), 2 figures", NegativePrompt: "不要琉璃碎片，模糊"}
	view := mustPrepare(t, p, input, snapshot)
	approved, err := p.Translate(view.PreparedID, func() (PromptSnapshot, error) { return snapshot, nil })
	if err != nil {
		t.Fatal(err)
	}
	req, err := p.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(func() Settings { return settings }, nil, nil)
	defer manager.Close()
	root := t.TempDir()
	job, err := manager.Submit(root, req)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, manager, job.ID, JobDone)
	manager.wg.Wait()
	if node6 != approved.Prompt || node7 != approved.Negative || hasCJK(node6+node7) {
		t.Fatalf("actual nodes=%q/%q approved=%q/%q", node6, node7, approved.Prompt, approved.Negative)
	}
	if textCalls.Load() != 1 {
		t.Fatalf("text calls=%d", textCalls.Load())
	}
	var persisted Job
	if err := fsutil.ReadJSON(filepath.Join(jobsDir(root), job.ID+".json"), &persisted); err != nil {
		t.Fatal(err)
	}
	if !persisted.PromptsPrepared || persisted.Prompt != approved.Prompt || persisted.NegativePrompt != approved.Negative {
		t.Fatal("queue lost approved prompts/internal flag")
	}
	restored := NewManager(func() Settings { return settings }, nil, nil)
	defer restored.Close()
	jobs := restored.Restore(root)
	if len(jobs) != 1 || !jobs[0].PromptsPrepared {
		t.Fatal("restore lost prepared status")
	}
	var raw map[string]any
	_ = json.Unmarshal(mustJSON(t, persisted), &raw)
	if _, ok := raw["preparedPromptId"]; ok {
		t.Fatal("cache ID persisted")
	}
}

// 保留 provider 最终保护，即使内部标记为真也不能提交未知中文。
func TestPreparedFlagDoesNotBypassComfyLanguageGuard(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "must not call", 500) }))
	defer server.Close()
	provider, err := newComfy(ComfyConfig{BaseURL: server.URL, Workflow: sdxlWorkflow})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Generate(context.Background(), JobRequest{Prompt: "琉璃面具", PromptsPrepared: true, ReferenceImage: "invalid"}, nil)
	if !apperr.Is(err, "PROMPT_TRANSLATION_REQUIRED") || calls.Load() != 0 {
		t.Fatalf("guard=%v calls=%d", err, calls.Load())
	}
}
