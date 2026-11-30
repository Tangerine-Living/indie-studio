package generate

import (
	"strings"
	"testing"
)

func TestDictionaryTranslateCoversStyleVocabulary(t *testing.T) {
	got, rest := dictionaryTranslate("像素风游戏角色单帧立绘，全身，正面站姿，纯色背景，轮廓清晰")
	for _, want := range []string{"pixel art", "character", "full body", "front standing pose", "solid color background"} {
		if !strings.Contains(got, want) {
			t.Fatalf("dictionary %q missing %q", got, want)
		}
	}
	if rest > 0.2 {
		t.Fatalf("rest ratio %.2f, want the dictionary to cover this sentence", rest)
	}
}

func TestPrepareComfyPromptPreservesEnglishAndNumericConstraints(t *testing.T) {
	for _, input := range []string{"a red knight, (pixel art:1.2), 16 colors, 4 columns", "", "low quality, watermark"} {
		got, err := prepareComfyPrompt(input, "提示词")
		if err != nil || got != input {
			t.Fatalf("English changed: %q -> %q, %v", input, got, err)
		}
	}
	got, err := prepareComfyPrompt("像素风，16色以内, (red armor:1.2), 4 columns", "提示词")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pixel art", "16 colors or fewer", "(red armor:1.2)", "4 columns"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lost %q in %q", want, got)
		}
	}
	if _, err := prepareComfyPrompt("像素风，不能识别的主体名称", "提示词"); err == nil {
		t.Fatal("unknown subject must not be silently dropped")
	}
	if _, err := prepareComfyPrompt("不可识别的排除要求", "负面提示词"); err == nil {
		t.Fatal("unknown negative constraints must stop submission")
	}
}

func TestTranslatePromptFallsBackToDictionaryWithoutTextModel(t *testing.T) {
	result, err := TranslatePrompt(Settings{}, "像素风角色，硬边", "模糊")
	if err != nil {
		t.Fatal(err)
	}
	if result.Source != "dictionary" || !strings.Contains(result.Prompt, "pixel art") {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Negative, "blurry") {
		t.Fatalf("negative = %q", result.Negative)
	}
}

func TestTranslatePromptRejectsPartialWhenNoTextConfig(t *testing.T) {
	long := strings.Repeat("这是一段词典完全没有覆盖的复杂描述，", 6)
	result, err := TranslatePrompt(Settings{}, long+", 像素风", "")
	if err == nil || result.Prompt != "" || result.Source == "partial" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}
