package generate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pixelbench/internal/secure"
)

func withTempConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PIXELBENCH_CONFIG_DIR", dir)
	return dir
}

func TestSettingsEditModelRoundTrip(t *testing.T) {
	withTempConfig(t)
	if _, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		OpenAI: OpenAIInput{
			BaseURL:   "https://img.example.com/v1",
			Model:     "img-model",
			EditModel: "edit-model",
			TextModel: "chat-model",
			APIKey:    "image-secret",
		},
	}); err != nil {
		t.Fatal(err)
	}
	loaded := LoadSettings()
	if loaded.OpenAI.EditModel != "edit-model" {
		t.Fatalf("edit model = %q", loaded.OpenAI.EditModel)
	}
	if view := View(loaded); view.OpenAI.EditModel != "edit-model" {
		t.Fatalf("view edit model = %q", view.OpenAI.EditModel)
	}

	// Clearing the field falls back to the image model.
	if _, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		OpenAI: OpenAIInput{
			BaseURL:   "https://img.example.com/v1",
			Model:     "img-model",
			EditModel: "",
			TextModel: "chat-model",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if loaded := LoadSettings(); loaded.OpenAI.EditModel != "" {
		t.Fatalf("cleared edit model = %q", loaded.OpenAI.EditModel)
	}
}

func TestSettingsOwnTextProviderRoundTrip(t *testing.T) {
	dir := withTempConfig(t)
	view, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		Comfy:           ComfyConfig{BaseURL: "http://127.0.0.1:9000"},
		OpenAI: OpenAIInput{
			BaseURL:      "https://img.example.com/v1",
			Model:        "img-model",
			TextModel:    "chat-model",
			Size:         "1024x1024",
			APIKey:       "image-secret",
			TextProvider: TextProviderOwn,
			TextBaseURL:  "https://text.example.com/v1/",
			TextAPIKey:   "text-secret",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.OpenAI.TextProvider != TextProviderOwn || !view.OpenAI.TextHasKey {
		t.Fatalf("view = %+v", view.OpenAI)
	}
	if view.OpenAI.TextBaseURL != "https://text.example.com/v1" {
		t.Fatalf("text base = %q", view.OpenAI.TextBaseURL)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ai.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "image-secret") || strings.Contains(string(raw), "text-secret") {
		t.Fatal("a key was written in plain text")
	}

	loaded := LoadSettings()
	if loaded.TextProviderMode() != TextProviderOwn {
		t.Fatalf("mode = %q", loaded.TextProviderMode())
	}
	if loaded.TextBaseURL() != "https://text.example.com/v1" {
		t.Fatalf("resolved text base = %q", loaded.TextBaseURL())
	}
	textKey, err := loaded.TextKey()
	if err != nil || textKey != "text-secret" {
		t.Fatalf("text key = %q err = %v", textKey, err)
	}
	imageKey, err := loaded.APIKey()
	if err != nil || imageKey != "image-secret" {
		t.Fatalf("image key = %q err = %v", imageKey, err)
	}

	// Switching back to shared keeps the image endpoint for chat.
	if _, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		OpenAI: OpenAIInput{
			BaseURL:      "https://img.example.com/v1",
			TextModel:    "chat-model",
			TextProvider: TextProviderShared,
		},
	}); err != nil {
		t.Fatal(err)
	}
	shared := LoadSettings()
	if shared.TextProviderMode() != TextProviderShared || shared.TextBaseURL() != "https://img.example.com/v1" {
		t.Fatalf("shared = %+v", shared.OpenAI)
	}
}

func TestSettingsDefaultsAndKeyRoundTrip(t *testing.T) {
	dir := withTempConfig(t)
	settings := LoadSettings()
	if settings.DefaultProvider != ProviderComfyUI {
		t.Fatalf("default provider = %q", settings.DefaultProvider)
	}
	if settings.Comfy.BaseURL != "http://127.0.0.1:8188" {
		t.Fatalf("default comfy url = %q", settings.Comfy.BaseURL)
	}

	view, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		Comfy:           ComfyConfig{BaseURL: "http://127.0.0.1:9000"},
		OpenAI: OpenAIInput{
			BaseURL: "https://api.siliconflow.cn/v1",
			Model:   "qwen-image",
			Size:    "1024x1024",
			APIKey:  "test-key-value-123",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if view.DefaultProvider != ProviderOpenAI || !view.OpenAI.HasKey {
		t.Fatalf("view = %+v", view)
	}
	if view.OpenAI.Model != "qwen-image" {
		t.Fatalf("model = %q", view.OpenAI.Model)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "ai.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "test-key-value-123") {
		t.Fatal("API key was written in plain text")
	}

	loaded := LoadSettings()
	key, err := loaded.APIKey()
	if err != nil {
		t.Fatal(err)
	}
	if key != "test-key-value-123" {
		t.Fatalf("key round trip = %q", key)
	}

	// A blank key keeps the stored one.
	if _, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		OpenAI:          OpenAIInput{BaseURL: "https://api.siliconflow.cn/v1"},
	}); err != nil {
		t.Fatal(err)
	}
	if key, _ := LoadSettings().APIKey(); key != "test-key-value-123" {
		t.Fatalf("blank key replaced stored key: %q", key)
	}

	// ClearKey removes it.
	if _, err := SaveSettings(SettingsInput{
		DefaultProvider: ProviderOpenAI,
		OpenAI:          OpenAIInput{ClearKey: true},
	}); err != nil {
		t.Fatal(err)
	}
	if key, _ := LoadSettings().APIKey(); key != "" {
		t.Fatalf("key was not cleared: %q", key)
	}
}

func TestSettingsEditProviderMigration(t *testing.T) {
	imageEnc, err := secure.Protect("image-test-key")
	if err != nil {
		t.Fatal(err)
	}
	editEnc, err := secure.Protect("edit-test-key")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, mode, base, key       string
		wantMode, wantBase, wantKey string
	}{
		{"legacy empty", "", "", "", EditProviderShared, "https://image.example/v1", "image-test-key"},
		{"legacy own", "", "https://edit.example/v1/", editEnc, EditProviderOwn, "https://edit.example/v1", "edit-test-key"},
		{"legacy address only", "", "https://edit.example/v1/", "", EditProviderOwn, "https://edit.example/v1", ""},
		{"legacy key only", "", "", editEnc, EditProviderOwn, "", "edit-test-key"},
		{"explicit shared", EditProviderShared, "https://edit.example/v1/", editEnc, EditProviderShared, "https://image.example/v1", "image-test-key"},
		{"shared ignores corrupt edit key", " SHARED ", "not-a-url", "invalid-encrypted-key", EditProviderShared, "https://image.example/v1", "image-test-key"},
		{"explicit own empty", " OWN ", "", "", EditProviderOwn, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := withTempConfig(t)
			legacy := storedSettings{OpenAI: storedOpenAI{
				BaseURL: "https://image.example/v1", APIKeyEnc: imageEnc,
				EditProvider: tt.mode, EditBaseURL: tt.base, EditAPIKeyEnc: tt.key,
				EditModel: "edit-model",
			}}
			raw, err := json.Marshal(legacy)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "ai.json")
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			assertResolved := func(s Settings) {
				t.Helper()
				if s.EditProviderMode() != tt.wantMode || View(s).OpenAI.EditProvider != tt.wantMode || s.EditBaseURL() != tt.wantBase {
					t.Fatalf("mode=%q view=%q base=%q", s.EditProviderMode(), View(s).OpenAI.EditProvider, s.EditBaseURL())
				}
				if key, err := s.EditKey(); err != nil || key != tt.wantKey {
					t.Fatalf("edit key=%q err=%v", key, err)
				}
			}
			assertResolved(LoadSettings())
			// An older client omits editProvider and the independent address/key.
			view, err := SaveSettings(SettingsInput{OpenAI: OpenAIInput{EditModel: "edit-model"}})
			if err != nil {
				t.Fatal(err)
			}
			if view.OpenAI.EditProvider != tt.wantMode || view.OpenAI.EditModel != "edit-model" {
				t.Fatalf("saved view=%+v", view.OpenAI)
			}
			assertResolved(LoadSettings())
			raw, err = os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var saved storedSettings
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			if saved.OpenAI.EditProvider != tt.wantMode || saved.OpenAI.EditAPIKeyEnc != tt.key {
				t.Fatalf("persisted mode=%q key preserved=%v", saved.OpenAI.EditProvider, saved.OpenAI.EditAPIKeyEnc == tt.key)
			}
		})
	}
}

func TestSettingsOwnEditProviderRoundTrip(t *testing.T) {
	dir := withTempConfig(t)
	view, err := SaveSettings(SettingsInput{OpenAI: OpenAIInput{
		BaseURL: "https://image.example/v1", Model: "image-model", APIKey: "image-test-key",
		EditProvider: EditProviderOwn, EditBaseURL: " https://edit.example/v1/ ",
		EditModel: "edit-model", EditAPIKey: "edit-test-key",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if view.OpenAI.EditProvider != EditProviderOwn || view.OpenAI.EditBaseURL != "https://edit.example/v1" || !view.OpenAI.EditHasKey {
		t.Fatalf("view=%+v", view.OpenAI)
	}
	original := LoadSettings().OpenAI.EditAPIKeyEnc
	// Switching modes without submitting hidden fields must preserve both.
	for _, mode := range []string{EditProviderShared, "", EditProviderOwn} {
		view, err = SaveSettings(SettingsInput{OpenAI: OpenAIInput{EditProvider: mode, EditModel: "edit-model"}})
		if err != nil {
			t.Fatal(err)
		}
		loaded := LoadSettings()
		if loaded.OpenAI.EditAPIKeyEnc != original || view.OpenAI.EditBaseURL != "https://edit.example/v1" || !view.OpenAI.EditHasKey || view.OpenAI.EditModel != "edit-model" {
			t.Fatalf("lost independent config in mode %q: %+v", mode, view.OpenAI)
		}
		wantBase, wantKey := "https://image.example/v1", "image-test-key"
		wantMode := EditProviderShared
		if mode == EditProviderOwn {
			wantBase, wantKey, wantMode = "https://edit.example/v1", "edit-test-key", EditProviderOwn
		}
		key, keyErr := loaded.EditKey()
		if loaded.EditProviderMode() != wantMode || loaded.EditBaseURL() != wantBase || key != wantKey || keyErr != nil {
			t.Fatalf("resolved mode=%q base=%q key=%q err=%v", loaded.EditProviderMode(), loaded.EditBaseURL(), key, keyErr)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ai.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "image-test-key") || strings.Contains(string(raw), "edit-test-key") {
		t.Fatal("a key was written in plain text")
	}
	// Clearing the independent key must not reactivate the image key.
	if _, err := SaveSettings(SettingsInput{OpenAI: OpenAIInput{EditClearKey: true}}); err != nil {
		t.Fatal(err)
	}
	loaded := LoadSettings()
	if key, err := loaded.EditKey(); err != nil || key != "" || loaded.EditProviderMode() != EditProviderOwn {
		t.Fatalf("cleared own key=%q mode=%q err=%v", key, loaded.EditProviderMode(), err)
	}
}

func TestSettingsEditProviderOmittedInputInfersIndependentFields(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input OpenAIInput
		want  string
	}{
		{"no independent fields", OpenAIInput{EditModel: "edit-only-model"}, EditProviderShared},
		{"address only", OpenAIInput{EditBaseURL: "https://edit.example/v1"}, EditProviderOwn},
		{"key only", OpenAIInput{EditAPIKey: "edit-test-key"}, EditProviderOwn},
		{"explicit shared", OpenAIInput{EditProvider: EditProviderShared, EditBaseURL: "https://edit.example/v1", EditAPIKey: "edit-test-key"}, EditProviderShared},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withTempConfig(t)
			view, err := SaveSettings(SettingsInput{OpenAI: tt.input})
			if err != nil {
				t.Fatal(err)
			}
			if view.OpenAI.EditProvider != tt.want || LoadSettings().EditProviderMode() != tt.want {
				t.Fatalf("view mode=%q loaded mode=%q", view.OpenAI.EditProvider, LoadSettings().EditProviderMode())
			}
		})
	}
}

func TestSettingsRejectsBadProviderID(t *testing.T) {
	withTempConfig(t)
	if _, err := NewProvider(LoadSettings(), "unknown"); err == nil {
		t.Fatal("expected unknown provider error")
	}
}
