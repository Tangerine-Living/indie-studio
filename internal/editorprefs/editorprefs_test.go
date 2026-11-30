package editorprefs

import "testing"

func TestDefaultsAndRoundTrip(t *testing.T) {
	t.Setenv("PIXELBENCH_CONFIG_DIR", t.TempDir())

	initial := Load()
	if !initial.ShowGrid || initial.OpenMode != OpenFit {
		t.Fatalf("defaults = %+v", initial)
	}

	if _, err := Save(Settings{ShowGrid: false, OpenMode: OpenActual}); err != nil {
		t.Fatal(err)
	}
	loaded := Load()
	if loaded.ShowGrid || loaded.OpenMode != OpenActual {
		t.Fatalf("loaded = %+v", loaded)
	}

	if _, err := Save(Settings{ShowGrid: true, OpenMode: "bogus"}); err != nil {
		t.Fatal(err)
	}
	if loaded := Load(); loaded.OpenMode != OpenFit {
		t.Fatalf("bad mode normalized to %q", loaded.OpenMode)
	}
}

func TestGenerationDefaultsAndRoundTrip(t *testing.T) {
	t.Setenv("PIXELBENCH_CONFIG_DIR", t.TempDir())

	initial := Load()
	if !initial.ConfirmDeleteJob {
		t.Fatalf("confirmDeleteJob default = %v, want true", initial.ConfirmDeleteJob)
	}
	if initial.StitchOverlap != 15 || initial.StitchFeather != 10 {
		t.Fatalf("stitch defaults = %d/%d", initial.StitchOverlap, initial.StitchFeather)
	}
	if initial.StitchProvider != "" {
		t.Fatalf("stitchProvider default = %q, want empty", initial.StitchProvider)
	}

	if _, err := Save(Settings{
		ShowGrid:         true,
		OpenMode:         OpenFit,
		ConfirmDeleteJob: false,
		StitchOverlap:    33,
		StitchFeather:    22,
		StitchProvider:   " OpenAI ",
	}); err != nil {
		t.Fatal(err)
	}
	loaded := Load()
	if loaded.ConfirmDeleteJob || loaded.StitchOverlap != 33 || loaded.StitchFeather != 22 {
		t.Fatalf("loaded = %+v", loaded)
	}
	if loaded.StitchProvider != StitchProviderOpenAI {
		t.Fatalf("stitchProvider = %q, want openai", loaded.StitchProvider)
	}
}

func TestGenerationNormalizationClamps(t *testing.T) {
	t.Setenv("PIXELBENCH_CONFIG_DIR", t.TempDir())

	saved, err := Save(Settings{
		ShowGrid:       true,
		OpenMode:       OpenFit,
		StitchOverlap:  99,
		StitchFeather:  -4,
		StitchProvider: "comfyui",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.StitchOverlap != 50 {
		t.Fatalf("overlap = %d, want clamp to 50", saved.StitchOverlap)
	}
	if saved.StitchFeather != 0 {
		t.Fatalf("feather = %d, want clamp to 0", saved.StitchFeather)
	}
	if saved.StitchProvider != StitchProviderComfyUI {
		t.Fatalf("provider = %q", saved.StitchProvider)
	}

	loaded := Load()
	if loaded.StitchOverlap != 50 || loaded.StitchFeather != 0 || loaded.StitchProvider != StitchProviderComfyUI {
		t.Fatalf("loaded = %+v", loaded)
	}

	if _, err := Save(Settings{ShowGrid: true, OpenMode: OpenFit, StitchProvider: "aws"}); err != nil {
		t.Fatal(err)
	}
	if loaded := Load(); loaded.StitchProvider != "" {
		t.Fatalf("unknown provider should fall back to empty, got %q", loaded.StitchProvider)
	}
}

func TestShortcutRoundTripAndNormalization(t *testing.T) {
	t.Setenv("PIXELBENCH_CONFIG_DIR", t.TempDir())

	if _, err := Save(Settings{
		ShowGrid: true,
		OpenMode: OpenFit,
		Shortcuts: map[string]string{
			"tool.pencil": " Q ",
			"tool.eraser": "  ",
			"":            "x",
		},
	}); err != nil {
		t.Fatal(err)
	}
	loaded := Load()
	if got := loaded.Shortcuts["tool.pencil"]; got != "q" {
		t.Fatalf("shortcut = %q, want normalized q", got)
	}
	if _, ok := loaded.Shortcuts["tool.eraser"]; ok {
		t.Fatal("empty key should be dropped")
	}
	if len(loaded.Shortcuts) != 1 {
		t.Fatalf("shortcuts = %+v", loaded.Shortcuts)
	}
}
