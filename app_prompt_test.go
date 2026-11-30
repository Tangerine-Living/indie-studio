package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pixelbench/internal/apperr"
	assetlib "pixelbench/internal/assets"
	"pixelbench/internal/generate"
	"pixelbench/internal/project"
)

func promptTestApp(t *testing.T, baseURL string) *App {
	t.Helper()
	t.Setenv("PIXELBENCH_CONFIG_DIR", t.TempDir())
	a := NewApp()
	t.Cleanup(func() { _ = a.CloseProject(); a.gen.Close() })
	_, err := a.CreateProject(project.CreateOptions{ParentDir: t.TempDir(), Name: "Synthetic prompt test", Engine: "godot", TileSize: 32, Template: "town-square"})
	if err != nil {
		t.Fatal(err)
	}
	p := a.currentStore().Session().Project
	p.Settings.StyleGuide = project.StyleGuide{}
	p.Settings.Generation = project.GenerationProfile{}
	if _, err := a.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveAISettings(generate.SettingsInput{DefaultProvider: generate.ProviderComfyUI, Comfy: generate.ComfyConfig{BaseURL: baseURL}, OpenAI: generate.OpenAIInput{BaseURL: baseURL, TextProvider: generate.TextProviderShared, TextModel: "synthetic-chat", APIKey: strings.Join([]string{"synthetic", "test-credential"}, "-")}}); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAppPreparedPromptInvalidSubmitMakesNoRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "must not call", 500) }))
	defer server.Close()
	a := promptTestApp(t, server.URL)
	for _, action := range []string{"missing", "cancel", "notReady", "textChanged", "modeChanged", "styleChanged", "profileChanged", "textConfigChanged", "projectChanged"} {
		t.Run(action, func(t *testing.T) {
			input := generate.LocalPromptInput{Prompt: "knight", NegativePrompt: "blurry"}
			if action == "notReady" {
				input.Prompt = "琉璃面具"
			}
			view, err := a.PrepareLocalPrompt(input)
			if err != nil {
				t.Fatal(err)
			}
			req := generate.JobRequest{Provider: generate.ProviderComfyUI, Prompt: input.Prompt, NegativePrompt: input.NegativePrompt, PreparedPromptID: view.PreparedID, Width: 512, Height: 512, Count: 1}
			code := "PREPARED_PROMPT_MISMATCH"
			switch action {
			case "missing":
				req.PreparedPromptID = "not-a-valid-id"
				code = "PREPARED_PROMPT_NOT_FOUND"
			case "cancel":
				if err := a.CancelPreparedPrompt(view.PreparedID); err != nil {
					t.Fatal(err)
				}
				code = "PREPARED_PROMPT_NOT_FOUND"
			case "notReady":
				code = "PREPARED_PROMPT_NOT_READY"
			case "textChanged":
				req.Prompt += " changed"
			case "modeChanged":
				req.Mode = generate.JobModeInpaint
			case "styleChanged", "profileChanged":
				p := a.currentStore().Session().Project
				if action == "styleChanged" {
					p.Settings.StyleGuide.StylePrompt += " synthetic style"
				} else {
					p.Settings.Generation.Trigger += " synthetic trigger"
				}
				if _, err := a.SaveProject(p); err != nil {
					t.Fatal(err)
				}
				code = "PREPARED_PROMPT_CONFIG_CHANGED"
			case "textConfigChanged":
				if _, err := a.SaveAISettings(generate.SettingsInput{OpenAI: generate.OpenAIInput{TextModel: "new-synthetic-chat"}}); err != nil {
					t.Fatal(err)
				}
				code = "PREPARED_PROMPT_CONFIG_CHANGED"
			case "projectChanged":
				if _, err := a.CreateProject(project.CreateOptions{ParentDir: t.TempDir(), Name: "Another synthetic project", Engine: "godot", TileSize: 32, Template: "town-square"}); err != nil {
					t.Fatal(err)
				}
				code = "PREPARED_PROMPT_NOT_FOUND"
			}
			if _, err := a.SubmitAIJob(req); !apperr.Is(err, code) {
				t.Fatalf("submit=%v want=%s", err, code)
			}
			jobs, err := a.ListAIJobs()
			if err != nil || len(jobs) != 0 {
				t.Fatalf("invalid request created jobs=%d err=%v", len(jobs), err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid submit made %d HTTP calls", calls.Load())
	}
}

func TestAppPreparedPromptLifecycleCancelsHTTP(t *testing.T) {
	for _, action := range []string{"cancel", "close", "switch", "shutdown", "style", "settings"} {
		t.Run(action, func(t *testing.T) {
			started, disconnected := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(started)
				<-r.Context().Done()
				close(disconnected)
			}))
			defer server.Close()
			a := promptTestApp(t, server.URL)
			view, err := a.PrepareLocalPrompt(generate.LocalPromptInput{Prompt: "琉璃面具"})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { _, err := a.TranslatePreparedPrompt(view.PreparedID); done <- err }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("translation never started")
			}
			switch action {
			case "cancel":
				err = a.CancelPreparedPrompt(view.PreparedID)
			case "close":
				err = a.CloseProject()
			case "switch":
				_, err = a.CreateProject(project.CreateOptions{ParentDir: t.TempDir(), Name: "Other synthetic project", Engine: "godot", TileSize: 32, Template: "town-square"})
			case "shutdown":
				a.shutdown(context.Background())
			case "style":
				p := a.currentStore().Session().Project
				p.Settings.StyleGuide.StylePrompt = "new synthetic style"
				_, err = a.SaveProject(p)
			case "settings":
				_, err = a.SaveAISettings(generate.SettingsInput{OpenAI: generate.OpenAIInput{TextModel: "new-synthetic-chat"}})
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("canceled result returned success")
				}
				if (action == "style" || action == "settings") && !apperr.Is(err, "PREPARED_PROMPT_CONFIG_CHANGED") {
					t.Fatalf("config cancellation=%v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("lifecycle change deadlocked translation")
			}
			select {
			case <-disconnected:
			case <-time.After(3 * time.Second):
				t.Fatal("HTTP request not canceled")
			}
			if _, err := a.TranslatePreparedPrompt(view.PreparedID); err == nil {
				t.Fatal("canceled record reused")
			}
		})
	}
}

func TestAppPreparedPromptSurvivesUnchangedSave(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); http.Error(w, "must not call", 500) }))
	defer server.Close()
	a := promptTestApp(t, server.URL)
	input := generate.LocalPromptInput{Prompt: "knight", NegativePrompt: "blurry"}
	prepared, err := a.PrepareLocalPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	before := a.currentStore().Session().Project
	if _, err := a.SaveProject(before); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveAISettings(generate.SettingsInput{}); err != nil {
		t.Fatal(err)
	}
	reused, err := a.TranslatePreparedPrompt(prepared.PreparedID)
	if err != nil || reused != prepared {
		t.Fatalf("unchanged save invalidated prepared ID: result=%+v err=%v", reused, err)
	}
	if requests.Load() != 0 {
		t.Fatalf("unchanged save unexpectedly made %d requests", requests.Load())
	}
}

func TestAppPreparedPromptSubmitAndNoIDCompatibility(t *testing.T) {
	var submitted atomic.Int32
	var seenPrepared atomic.Bool
	var approvedPrompt, approvedNegative string
	var output bytes.Buffer
	if err := png.Encode(&output, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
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
			positive, _ := payload.Prompt["6"].Inputs["text"].(string)
			negative, _ := payload.Prompt["7"].Inputs["text"].(string)
			if submitted.Add(1) == 1 {
				seenPrepared.Store(positive == approvedPrompt && negative == approvedNegative)
			}
			_, _ = io.WriteString(w, `{"prompt_id":"app-synthetic"}`)
		case "/history/app-synthetic":
			_, _ = io.WriteString(w, `{"app-synthetic":{"status":{"status_str":"success","completed":true},"outputs":{"9":{"images":[{"filename":"synthetic.png","type":"output"}]},"17":{"images":[{"filename":"synthetic-source.png","type":"output"}]}}}}`)
		case "/view":
			_, _ = w.Write(output.Bytes())
		default:
			http.Error(w, "unexpected request", 500)
		}
	}))
	defer server.Close()
	a := promptTestApp(t, server.URL)
	p := a.currentStore().Session().Project
	p.Settings.StyleGuide.StylePrompt = "pixel art"
	p.Settings.Generation.Trigger = "clockwork-trigger"
	if _, err := a.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	view, err := a.PrepareLocalPrompt(generate.LocalPromptInput{Prompt: "骑士", NegativePrompt: "模糊"})
	if err != nil {
		t.Fatal(err)
	}
	approvedPrompt, approvedNegative = view.Prompt, view.Negative
	req := generate.JobRequest{Provider: generate.ProviderComfyUI, Prompt: "骑士", NegativePrompt: "模糊", PreparedPromptID: view.PreparedID, Width: 512, Height: 512, Count: 1}
	job, err := a.SubmitAIJob(req)
	if err != nil || !job.PromptsPrepared || job.Prompt != view.Prompt || job.NegativePrompt != view.Negative {
		t.Fatalf("submit=%+v err=%v", job, err)
	}
	waitAppPromptJob(t, a, job.ID)
	adopted, err := a.AdoptAIJobImage(job.ID, 0, "Synthetic original QA", "sprite")
	if err != nil {
		t.Fatal(err)
	}
	native, err := assetlib.InspectNativeSource(a.currentStore(), adopted.ID)
	if err != nil || native == nil || native.Width != 8 || native.Height != 8 {
		t.Fatalf("original lost during adoption: %+v %v", native, err)
	}
	reused, err := a.AdoptAIJobImage(job.ID, 0, "Synthetic original QA", "sprite")
	if err != nil || reused.ID != adopted.ID {
		t.Fatalf("repeat adoption duplicated asset: %v", err)
	}
	if !seenPrepared.Load() {
		t.Fatal("actual nodes did not equal approved prompt")
	}
	if _, err := a.SubmitAIJob(req); !apperr.Is(err, "PREPARED_PROMPT_NOT_FOUND") {
		t.Fatalf("replay=%v", err)
	}
	// 即使直接经 Go 设置内部标志，App 也会清除；无 ID 仍追加旧风格。
	legacy, err := a.SubmitAIJob(generate.JobRequest{Provider: generate.ProviderComfyUI, Prompt: "knight", Width: 512, Height: 512, Count: 1, PromptsPrepared: true})
	if err != nil || legacy.PromptsPrepared || !strings.Contains(legacy.Prompt, "pixel art") {
		t.Fatalf("legacy=%+v err=%v", legacy, err)
	}
	waitAppPromptJob(t, a, legacy.ID)
	if submitted.Load() != 2 {
		t.Fatalf("submissions=%d", submitted.Load())
	}
}

func waitAppPromptJob(t *testing.T, a *App, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		jobs, err := a.ListAIJobs()
		if err != nil {
			t.Fatal(err)
		}
		for _, job := range jobs {
			if job.ID == id {
				switch job.State {
				case generate.JobDone:
					return
				case generate.JobFailed, generate.JobCanceled:
					t.Fatalf("job failed: %s", job.Error)
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job never completed")
}
