// Package editorprefs 存储应用级的像素编辑器偏好。它们与
// 其他用户配置文件放在一起，绝不在项目内部。
package editorprefs

import (
	"os"
	"path/filepath"
	"strings"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
)

// 素材首次查看时使用的打开模式。
const (
	OpenFit    = "fit"
	OpenActual = "actual"
)

// 拼接任务的默认生成来源；空字符串表示跟随 aiSettings.defaultProvider。
const (
	StitchProviderDefault = ""
	StitchProviderComfyUI = "comfyui"
	StitchProviderOpenAI  = "openai"
)

// 拼接默认重叠/羽化百分比的取值范围。
const (
	StitchPercentMin = 0
	StitchPercentMax = 50
)

const (
	defaultStitchOverlap = 15
	defaultStitchFeather = 10
)

type Settings struct {
	ShowGrid bool   `json:"showGrid"`
	OpenMode string `json:"openMode"`
	// Shortcuts 是编辑器可重绑的单键：动作 ID → 归一化按键。
	Shortcuts map[string]string `json:"shortcuts,omitempty"`
	// ConfirmDeleteJob 控制删除/清空生成任务前是否二次确认。
	ConfirmDeleteJob bool `json:"confirmDeleteJob"`
	// StitchOverlap / StitchFeather 是拼接任务的默认重叠与羽化百分比。
	StitchOverlap int `json:"stitchOverlap"`
	StitchFeather int `json:"stitchFeather"`
	// StitchProvider 是拼接任务的默认生成来源，空表示跟随 aiSettings.defaultProvider。
	StitchProvider string `json:"stitchProvider"`
}

func DefaultSettings() Settings {
	return Settings{
		ShowGrid:         true,
		OpenMode:         OpenFit,
		ConfirmDeleteJob: true,
		StitchOverlap:    defaultStitchOverlap,
		StitchFeather:    defaultStitchFeather,
		StitchProvider:   StitchProviderDefault,
	}
}

func settingsFile() (string, error) {
	dir, err := project.ConfigDir()
	if err != nil {
		return "", apperr.Wrap("CONFIG", "无法定位应用配置目录", err)
	}
	return filepath.Join(dir, "editor.json"), nil
}

// Load 读取 editor.json，文件缺失或损坏时回退到默认值。
func Load() Settings {
	settings := DefaultSettings()
	file, err := settingsFile()
	if err != nil {
		return settings
	}
	if err := fsutil.ReadJSON(file, &settings); err != nil && !os.IsNotExist(err) {
		return DefaultSettings()
	}
	settings.normalize()
	return settings
}

// Save 规范化并原子持久化偏好。
func Save(settings Settings) (Settings, error) {
	settings.normalize()
	file, err := settingsFile()
	if err != nil {
		return Settings{}, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return Settings{}, apperr.Wrap("CONFIG", "无法创建应用配置目录", err)
	}
	if err := fsutil.WriteJSONAtomic(file, settings, 0o600); err != nil {
		return Settings{}, apperr.Wrap("CONFIG", "无法保存编辑器设置", err)
	}
	return settings, nil
}

func (s *Settings) normalize() {
	if strings.EqualFold(strings.TrimSpace(s.OpenMode), OpenActual) {
		s.OpenMode = OpenActual
	} else {
		s.OpenMode = OpenFit
	}
	shortcuts := make(map[string]string, len(s.Shortcuts))
	for id, key := range s.Shortcuts {
		id = strings.TrimSpace(id)
		key = strings.ToLower(strings.TrimSpace(key))
		if id == "" || key == "" || len(id) > 64 || len(key) > 24 {
			continue
		}
		if len(shortcuts) >= 200 {
			break
		}
		shortcuts[id] = key
	}
	if len(shortcuts) > 0 {
		s.Shortcuts = shortcuts
	} else {
		s.Shortcuts = nil
	}
	s.StitchOverlap = clampPercent(s.StitchOverlap)
	s.StitchFeather = clampPercent(s.StitchFeather)
	switch strings.ToLower(strings.TrimSpace(s.StitchProvider)) {
	case StitchProviderComfyUI:
		s.StitchProvider = StitchProviderComfyUI
	case StitchProviderOpenAI:
		s.StitchProvider = StitchProviderOpenAI
	default:
		s.StitchProvider = StitchProviderDefault
	}
}

func clampPercent(value int) int {
	if value < StitchPercentMin {
		return StitchPercentMin
	}
	if value > StitchPercentMax {
		return StitchPercentMax
	}
	return value
}
