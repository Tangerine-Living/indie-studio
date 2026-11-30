package generate

import (
	"testing"
)

func TestDetectModelFamily(t *testing.T) {
	cases := map[string]ModelFamily{
		"v1-5-pruned-emaonly.safetensors": FamilySD15,
		"z-image-turbo.safetensors":       FamilyZImage,
		"z_image_turbo_bf16.safetensors":  FamilyZImage,
		"qwen-image-20b.safetensors":      FamilyQwen,
		"flux1-dev.safetensors":           FamilyFlux,
		"dreamshaper_8.safetensors":       FamilySD15,
		"":                                FamilyUnknown,
	}
	for name, want := range cases {
		if got := DetectModelFamily(name); got != want {
			t.Fatalf("DetectModelFamily(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestTuningForDistilledModelsUsesFewSteps(t *testing.T) {
	turbo := TuningFor(FamilyTurbo)
	if turbo.Steps > 12 || turbo.CFG > 2 {
		t.Fatalf("turbo tuning = %+v, want few steps and low cfg", turbo)
	}
	flux := TuningFor(FamilyFlux)
	if flux.CFG > 2 {
		t.Fatalf("flux tuning = %+v, want cfg near 1", flux)
	}
	sd15 := TuningFor(FamilySD15)
	if sd15.Steps < 20 || sd15.CFG < 5 {
		t.Fatalf("sd15 tuning = %+v, want 28 steps and cfg 7", sd15)
	}
}
