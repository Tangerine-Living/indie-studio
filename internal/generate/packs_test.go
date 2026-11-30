package generate

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestDropEmptyLoraPreservesModelAndCLIPOutputs(t *testing.T) {
	for _, tc := range []struct {
		name        string
		model, clip any
	}{
		{"json numbers", json.Number("0"), json.Number("1")},
		{"unmarshaled floats", float64(0), float64(1)},
		{"constructed integers", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modelSource := []any{"checkpoint", 0}
			clipSource := []any{"checkpoint", 1}
			modelInputs := map[string]any{"model": []any{"lora", tc.model}}
			clipInputs := map[string]any{"clip": []any{"lora", tc.clip}}
			graph := map[string]any{
				"lora": map[string]any{
					"class_type": "LoraLoader",
					"_meta":      map[string]any{"title": "LORA"},
					"inputs":     map[string]any{"lora_name": "", "model": modelSource, "clip": clipSource},
				},
				"sampler":     map[string]any{"inputs": modelInputs},
				"textEncoder": map[string]any{"inputs": clipInputs},
			}
			dropEmptyLora(graph)
			if _, exists := graph["lora"]; exists {
				t.Fatal("empty LoRA loader was not removed")
			}
			if !reflect.DeepEqual(modelInputs["model"], modelSource) {
				t.Fatalf("MODEL source = %v, want %v", modelInputs["model"], modelSource)
			}
			if !reflect.DeepEqual(clipInputs["clip"], clipSource) {
				t.Fatalf("CLIP source = %v, want %v", clipInputs["clip"], clipSource)
			}
		})
	}
}
