package generate

import (
	"strconv"
	"strings"

	"pixelbench/internal/project"
)

// styleGlossary 是项目风格指南里固定的中文锚点到英文的映射，与前端
// promptGlossary 保持一致。只处理应用自己产出的词，不碰用户手写的
// 提示词——那是「翻译提示词」按钮的事。
var styleGlossary = map[string]string{
	"高清像素":       "high resolution pixel art",
	"像素密度":       "pixel density",
	"明暗层次":       "value layering",
	"主体边缘干净":     "clean subject edges",
	"场景光影":       "scene lighting",
	"平滑渐变":       "smooth gradients",
	"照片写实":       "photorealistic",
	"3D 渲染":      "3d render",
	"多余肢体":       "extra limbs",
	"柔和阴影":       "soft shadows",
	"多余细节":       "excessive detail",
	"写实光影":       "realistic lighting",
	"过度锐化":       "over-sharpened",
	"噪点":         "noise",
	"无描边":        "no outline",
	"深色描边":       "dark outline",
	"同色系描边":      "outline tinted by shading",
	"受光来自左上":     "light from the upper left",
	"受光来自右上":     "light from the upper right",
	"受光来自顶部":     "light from the top",
	"3/4 俯视（正交）": "three-quarter top-down view",
	"正俯视":        "top-down view",
	"侧视":         "side view",
	"像素风":        "pixel art",
	"像素":         "pixel art",
}

// applyGlossary 把风格指南里出现的中文锚点翻译成英文。
func applyGlossary(text string) string {
	lower := strings.ToLower(text)
	for zh, en := range styleGlossary {
		if strings.Contains(lower, strings.ToLower(zh)) && !strings.Contains(lower, strings.ToLower(en)) {
			lower += ", " + en
		}
	}
	return lower
}

// englishFragment 提取风格指南里的英文片段：锚点词逐个翻译后拼接。
func englishFragment(guide project.StyleGuide) string {
	parts := []string{}
	if outline := styleOutline(guide.Outline); outline != "" {
		parts = append(parts, outline)
	}
	if light := styleLight(guide.Light); light != "" {
		parts = append(parts, light)
	}
	if guide.MaxColors > 0 {
		parts = append(parts, strings.Join([]string{strconv.Itoa(guide.MaxColors), "colors or fewer"}, " "))
	}
	if perspective := stylePerspective(guide.Perspective); perspective != "" {
		parts = append(parts, perspective)
	}
	if extra := strings.TrimSpace(guide.StylePrompt); extra != "" {
		parts = append(parts, applyGlossary(extra))
	}
	return strings.Join(parts, ", ")
}

func styleOutline(v string) string {
	switch strings.TrimSpace(v) {
	case "1px-dark":
		return "1px dark outline"
	case "none":
		return "no outline"
	case "tinted":
		return "outline tinted by shading"
	}
	return ""
}

func styleLight(v string) string {
	switch strings.TrimSpace(v) {
	case "top-left":
		return "light from the upper left"
	case "top-right":
		return "light from the upper right"
	case "top":
		return "light from the top"
	}
	return ""
}

func stylePerspective(v string) string {
	switch strings.TrimSpace(v) {
	case "3/4-topdown-orthographic":
		return "three-quarter top-down view"
	case "top-down":
		return "top-down view"
	case "side":
		return "side view"
	}
	return ""
}

// ApplyStyle 把项目风格指南追加到提示词末尾；局部重绘跳过，因为
// 蒙版外的内容应该保持原样。
func ApplyStyle(req JobRequest, guide project.StyleGuide) JobRequest {
	if req.PromptsPrepared || req.Mode == JobModeInpaint || strings.TrimSpace(guide.StylePrompt) == "" {
		return req
	}
	fragment := englishFragment(guide)
	if fragment == "" {
		return req
	}
	if strings.Contains(strings.ToLower(req.Prompt), strings.ToLower(fragment)) {
		return req
	}
	req.Prompt = strings.TrimRight(req.Prompt, " ,") + ", " + fragment
	return req
}
