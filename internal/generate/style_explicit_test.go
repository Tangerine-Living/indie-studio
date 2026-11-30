package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pixelbench/internal/project"
)

func TestNoExplicitStylePreservesPreparedAndSubmittedText(t *testing.T) {
	for _, anchor := range []string{"", " \t "} {
		t.Run(anchor, func(t *testing.T) {
			snapshot := prepSnapshot(defaults())
			snapshot.style = project.StyleGuide{Outline: "1px-dark", Light: "top-left", Perspective: "3/4-topdown-orthographic", MaxColors: 16, StylePrompt: anchor, NegativePrompt: "blurry, text"}
			input := LocalPromptInput{Prompt: "a wooden barrel", NegativePrompt: ""}
			preparer := NewPromptPreparer()
			view := mustPrepare(t, preparer, input, snapshot)
			if view.EffectivePrompt != input.Prompt || view.Prompt != input.Prompt || view.EffectiveNegative != "" || view.Negative != "" {
				t.Fatalf("hidden defaults: %+v", view)
			}
			req, err := preparer.Consume(view.PreparedID, prepRequest(input, view.PreparedID), snapshot)
			if err != nil {
				t.Fatal(err)
			}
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
					if payload.Prompt["6"].Inputs["text"] != input.Prompt || payload.Prompt["7"].Inputs["text"] != "" {
						t.Errorf("unexpected CLIP text: %+v / %+v", payload.Prompt["6"], payload.Prompt["7"])
					}
					submitted = true
					_, _ = w.Write([]byte(`{"prompt_id":"explicit-only"}`))
				case "/history/explicit-only":
					_, _ = w.Write([]byte(`{"explicit-only":{"status":{"status_str":"success","completed":true},"outputs":{"9":{"images":[{"filename":"result.png","type":"output"}]},"17":{"images":[{"filename":"source.png","type":"output"}]}}}}`))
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
			req.Seed = 1
			if _, err = provider.Generate(context.Background(), req, nil); err != nil {
				t.Fatal(err)
			}
			if !submitted {
				t.Fatal("no workflow submitted")
			}
		})
	}
}

func TestExplicitStyleAndIndependentTriggerRemainOptIn(t *testing.T) {
	snapshot := prepSnapshot(defaults())
	snapshot.style = project.StyleGuide{Outline: "1px-dark", Light: "top-left", MaxColors: 16, StylePrompt: "custom watercolor texture", NegativePrompt: "style negative must not be hidden"}
	snapshot.profile.Trigger = "explicit-trigger"
	input := LocalPromptInput{Prompt: "a wooden barrel", NegativePrompt: "no lettering"}
	p := NewPromptPreparer()
	active := mustPrepare(t, p, input, snapshot)
	if strings.Count(active.Prompt, "custom watercolor texture") != 1 || !strings.HasPrefix(active.Prompt, "explicit-trigger, ") || active.Negative != "no lettering" {
		t.Fatalf("explicit style lost: %+v", active)
	}
	snapshot.style.StylePrompt = ""
	cleared := mustPrepare(t, p, input, snapshot)
	if cleared.Prompt != "explicit-trigger, a wooden barrel" || cleared.Negative != "no lettering" {
		t.Fatalf("style survived cancellation: %+v", cleared)
	}
	if _, err := p.Consume(active.PreparedID, prepRequest(input, active.PreparedID), snapshot); err == nil {
		t.Fatal("old style approval must be invalid")
	}
}
