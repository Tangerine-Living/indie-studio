package generate

import (
	"context"
	"encoding/json"
	"errors"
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

func writeTranslationReply(w http.ResponseWriter, content, finish string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
		"finish_reason": finish, "message": map[string]any{"content": content},
	}}})
}

func TestStrictTranslationLocalNeverCallsText(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "must not call", 500)
	}))
	defer server.Close()
	settings := testOpenAISettings(t, server.URL, "local-test-key", "image")
	for _, pair := range [][2]string{
		{"a knight, (red armor:1.2), 4 columns, 16 colors", "low quality, watermark"},
		{"像素风，16色以内, (red armor:1.2), 4 columns", "模糊，水印"},
	} {
		got, err := TranslatePrompt(settings, pair[0], pair[1])
		if err != nil || got.Source != "dictionary" || hasCJK(got.Prompt+got.Negative) {
			t.Fatalf("local result=%+v err=%v", got, err)
		}
		for _, constraint := range []string{"16 colors", "(red armor:1.2)", "4 columns"} {
			if !strings.Contains(got.Prompt, constraint) {
				t.Fatalf("lost %q in %q", constraint, got.Prompt)
			}
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("local path made %d calls", calls.Load())
	}
}

func TestStrictTranslationUsesCompleteOriginalAndSelectedCredentials(t *testing.T) {
	for _, mode := range []string{TextProviderShared, TextProviderOwn} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			var expected translationPayload
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/v1/chat/completions" {
					t.Errorf("path=%q", r.URL.Path)
				}
				wantKey := "shared-test-key"
				if mode == TextProviderOwn {
					wantKey = "own-test-key"
				}
				if r.Header.Get("Authorization") != "Bearer "+wantKey {
					t.Error("wrong selected credential")
				}
				var payload struct {
					Model    string `json:"model"`
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if payload.Model != "synthetic-chat" || len(payload.Messages) != 2 {
					t.Errorf("wrong text payload model/messages")
					return
				}
				var sent translationPayload
				if err := json.Unmarshal([]byte(payload.Messages[1].Content), &sent); err != nil || sent != expected {
					t.Errorf("must send full original: got=%+v want=%+v err=%v", sent, expected, err)
				}
				writeTranslationReply(w, `{"prompt":"a glass-masked clockmaker, (red coat:1.2), 2 figures","negative":"no glass shards, blurry"}`, "stop")
			}))
			defer server.Close()
			settings := testOpenAISettings(t, server.URL+"/v1", "shared-test-key", "image")
			settings.OpenAI.TextModel = "synthetic-chat"
			settings.OpenAI.TextProvider = mode
			settings.OpenAI.TextBaseURL = server.URL + "/v1"
			enc, err := secure.Protect("own-test-key")
			if err != nil {
				t.Fatal(err)
			}
			settings.OpenAI.TextAPIKeyEnc = enc
			if mode == TextProviderOwn {
				settings.OpenAI.BaseURL = "http://127.0.0.1:1/unused-image"
			}
			for _, pair := range [][2]string{
				{strings.Repeat("像素风角色，硬边，", 10) + "魇, (red coat:1.2), 2 figures", "模糊"},
				{"a clockmaker, (red coat:1.2), 2 figures", "不要琉璃碎片，模糊"},
			} {
				expected = translationPayload{Prompt: pair[0], Negative: pair[1]}
				got, err := TranslatePrompt(settings, "  "+pair[0]+"  ", pair[1])
				if err != nil || got.Source != "api" || got.Negative == "" || hasCJK(got.Prompt+got.Negative) {
					t.Fatalf("got=%+v err=%v", got, err)
				}
			}
			if calls.Load() != 2 {
				t.Fatalf("calls=%d", calls.Load())
			}
		})
	}
}

func TestStrictTranslationRejectsInvalidReplies(t *testing.T) {
	for _, tc := range []struct{ name, content, finish string }{
		{"badJSON", `not JSON`, "stop"},
		{"fencedJSON", "```json\n{\"prompt\":\"knight\",\"negative\":\"blurry\"}\n```", "stop"},
		{"emptyPrompt", `{"prompt":"  ","negative":"blurry"}`, "stop"},
		{"emptyNegative", `{"prompt":"knight","negative":""}`, "stop"},
		{"missingNegative", `{"prompt":"knight"}`, "stop"},
		{"nullNegative", `{"prompt":"knight","negative":null}`, "stop"},
		{"wrongType", `{"prompt":4,"negative":"blurry"}`, "stop"},
		{"residualPositive", `{"prompt":"琉璃 knight","negative":"blurry"}`, "stop"},
		{"residualNegative", `{"prompt":"knight","negative":"琉璃"}`, "stop"},
		{"lengthWithValidJSON", `{"prompt":"knight","negative":"blurry"}`, "length"},
		{"filtered", `{"prompt":"knight","negative":"blurry"}`, "content_filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeTranslationReply(w, tc.content, tc.finish) }))
			defer server.Close()
			got, err := TranslatePrompt(testOpenAISettings(t, server.URL, "test-key", "image"), "琉璃面具", "模糊")
			if !apperr.Is(err, "PROMPT_TRANSLATION_INVALID") || got.Prompt != "" {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}

func TestStrictTranslationAllowsEmptyOriginalNegative(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTranslationReply(w, `{"prompt":"glass mask","negative":""}`, "stop")
	}))
	defer server.Close()
	got, err := TranslatePrompt(testOpenAISettings(t, server.URL, "test-key", "image"), "琉璃面具", "")
	if err != nil || got.Prompt != "glass mask" || got.Negative != "" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestStrictTranslationPropagatesProviderErrorsWithoutFallback(t *testing.T) {
	for _, status := range []int{401, 403, 404, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"message":"synthetic error"}}`)
			}))
			defer server.Close()
			got, err := TranslatePrompt(testOpenAISettings(t, server.URL, "test-key", "image"), "像素风琉璃面具", "模糊")
			code := "PROVIDER_ERROR"
			if status == 401 || status == 403 {
				code = "PROVIDER_AUTH"
			}
			if !apperr.Is(err, code) || got.Prompt != "" || calls.Load() != 1 {
				t.Fatalf("got=%+v err=%v calls=%d", got, err, calls.Load())
			}
		})
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "must not call", 500) }))
	settings := testOpenAISettings(t, server.URL, "shared-key", "image")
	settings.OpenAI.TextProvider = TextProviderOwn
	for _, base := range []string{"", server.URL} {
		settings.OpenAI.TextBaseURL = base
		if _, err := TranslatePrompt(settings, "琉璃面具", ""); !apperr.Is(err, "PROVIDER_AUTH") {
			t.Fatalf("missing own config=%v", err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("own config fell back or contacted endpoint without key")
	}
	server.Close()
	settings.OpenAI.TextProvider = TextProviderShared
	if _, err := TranslatePrompt(settings, "琉璃面具", ""); !apperr.Is(err, "PROVIDER_UNAVAILABLE") {
		t.Fatalf("closed endpoint=%v", err)
	}
}

func TestStrictTranslationContextCancelsHTTP(t *testing.T) {
	started, disconnected := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
		close(disconnected)
	}))
	defer server.Close()
	settings := testOpenAISettings(t, server.URL, "test-key", "image")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := TranslatePromptContext(ctx, settings, "琉璃面具", "模糊"); result <- err }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel=%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not return")
	}
	select {
	case <-disconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP context not canceled")
	}
	if _, err := TranslatePromptContext(ctx, settings, "knight", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled=%v", err)
	}
	deadline, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if _, err := GenerateTextContext(deadline, settings, TextRequest{User: "x"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline=%v", err)
	}
}

func TestStrictTranslationDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		writeTranslationReply(w, `{"prompt":"glass mask","negative":""}`, "stop")
	}))
	defer target.Close()
	for _, status := range []int{http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/chat/completions", status)
		}))
		settings := testOpenAISettings(t, server.URL, "synthetic-key", "image")
		_, err := TranslatePrompt(settings, "琉璃面具", "")
		server.Close()
		if !apperr.Is(err, "PROVIDER_ERROR") {
			t.Fatalf("redirect status=%d err=%v", status, err)
		}
	}
	if redirected.Load() != 0 {
		t.Fatalf("sent approved text to redirected destination %d times", redirected.Load())
	}
}

func TestTextErrorsRedactCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"error":{"message":"do not leak synthetic-secret or query-secret"}}`)
	}))
	defer server.Close()
	settings := testOpenAISettings(t, server.URL+"?token=query-secret", "synthetic-secret", "image")
	_, err := TranslatePrompt(settings, "琉璃面具", "")
	if !apperr.Is(err, "PROVIDER_AUTH") || strings.Contains(err.Error(), "synthetic-secret") || strings.Contains(err.Error(), "query-secret") {
		t.Fatalf("unsafe or missing error: %v", err)
	}
}
