package generate

import (
	"os"
	"path/filepath"
	"strings"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
	"pixelbench/internal/secure"
)

// 服务提供方标识。
const (
	ProviderComfyUI = "comfyui"
	ProviderOpenAI  = "openai"

	// TextProviderShared 让对话请求复用图像接口的地址与密钥。
	TextProviderShared = "shared"
	// TextProviderOwn 为对话请求使用独立的 base URL 与密钥。
	TextProviderOwn = "own"

	// EditProviderShared 让编辑请求复用图像接口的地址与密钥。
	EditProviderShared = "shared"
	// EditProviderOwn 为编辑请求使用独立的地址与密钥，绝不回退。
	EditProviderOwn = "own"
)

// ComfyConfig 是可编辑的 ComfyUI 连接与工作流模板。
// Bindings 承载项目解析后的生成档案；它只存在于
// 内存中，绝不写入 ai.json 或项目文件。
// WorkflowTemplate 是模板库里的一套工作流。
type ComfyConfig struct {
	BaseURL string `json:"baseUrl"`
	// InstallPath 是 ComfyUI 根目录（包含 main.py），用于一键安装
	// 节点与模型；留空时自动探测常见位置。不写入模型文件内部。
	InstallPath string           `json:"installPath,omitempty"`
	Workflow    string           `json:"workflow"`
	Bindings    *ProfileBindings `json:"-"`
	// Engine 是本次任务实际路由到的引擎，只用于运行时校验产品能力
	// （例如参考图仅支持 SD1.5），不写入设置。
	Engine Engine `json:"-"`
}

// OpenAIPublic 是界面上展示的 OpenAI 兼容视图；它绝不包含
// 密钥本身。
type OpenAIPublic struct {
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	// 蒙版编辑可选的模型；留空则复用 Model。
	EditModel    string `json:"editModel"`
	EditProvider string `json:"editProvider"`
	EditBaseURL  string `json:"editBaseUrl"`
	EditHasKey   bool   `json:"editHasKey"`
	TextModel    string `json:"textModel"`
	Size         string `json:"size"`
	HasKey       bool   `json:"hasKey"`
	TextProvider string `json:"textProvider"`
	TextBaseURL  string `json:"textBaseUrl"`
	TextHasKey   bool   `json:"textHasKey"`
}

// SettingsView 是发给前端的脱敏设置数据。
type SettingsView struct {
	DefaultProvider string       `json:"defaultProvider"`
	Comfy           ComfyConfig  `json:"comfy"`
	OpenAI          OpenAIPublic `json:"openai"`
}

// OpenAIInput 是设置表单提交的内容。APIKey 留空表示
// 保留已保存的密钥；ClearKey 则将其删除。
type OpenAIInput struct {
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	EditModel string `json:"editModel,omitempty"`
	// EditProvider 取值为 "shared" 或 "own"；留空保留已有模式，旧配置按独立字段推断。
	EditProvider string `json:"editProvider,omitempty"`
	EditBaseURL  string `json:"editBaseUrl,omitempty"`
	EditAPIKey   string `json:"editApiKey,omitempty"`
	EditClearKey bool   `json:"editClearKey,omitempty"`
	TextModel    string `json:"textModel"`
	Size         string `json:"size"`
	APIKey       string `json:"apiKey"`
	ClearKey     bool   `json:"clearKey"`
	// TextProvider 取值为 "shared" 或 "own"；留空则保留已保存的模式。
	TextProvider string `json:"textProvider,omitempty"`
	TextBaseURL  string `json:"textBaseUrl,omitempty"`
	TextAPIKey   string `json:"textApiKey,omitempty"`
	TextClearKey bool   `json:"textClearKey,omitempty"`
}

// SettingsInput 是设置表单的完整提交内容。
type SettingsInput struct {
	DefaultProvider string      `json:"defaultProvider"`
	Comfy           ComfyConfig `json:"comfy"`
	OpenAI          OpenAIInput `json:"openai"`
}

type storedOpenAI struct {
	BaseURL       string `json:"baseUrl"`
	Model         string `json:"model"`
	EditModel     string `json:"editModel,omitempty"`
	EditProvider  string `json:"editProvider,omitempty"`
	EditBaseURL   string `json:"editBaseUrl,omitempty"`
	EditAPIKeyEnc string `json:"editApiKeyEnc,omitempty"`
	TextModel     string `json:"textModel,omitempty"`
	Size          string `json:"size"`
	APIKeyEnc     string `json:"apiKeyEnc,omitempty"`
	// TextProvider、TextBaseURL 与 TextAPIKeyEnc 让文本模型可以
	// 使用与图像模型不同的服务商。模式为空表示旧的 "shared"。
	TextProvider  string `json:"textProvider,omitempty"`
	TextBaseURL   string `json:"textBaseUrl,omitempty"`
	TextAPIKeyEnc string `json:"textApiKeyEnc,omitempty"`
}

type storedSettings struct {
	DefaultProvider string       `json:"defaultProvider"`
	Comfy           ComfyConfig  `json:"comfy"`
	OpenAI          storedOpenAI `json:"openai"`
}

// Settings 是解析后的运行时配置，包含已解密的密钥
// 持有者。它只留在 Go 进程内。
type Settings struct {
	DefaultProvider string
	Comfy           ComfyConfig
	OpenAI          storedOpenAI
}

// APIKey 解密 OpenAI 密钥。空字符串表示“未配置”。
func (s Settings) APIKey() (string, error) {
	if s.OpenAI.APIKeyEnc == "" {
		return "", nil
	}
	key, err := secure.Unprotect(s.OpenAI.APIKeyEnc)
	if err != nil {
		return "", apperr.Wrap("PROVIDER_AUTH", "无法读取已保存的 API Key，请重新填写", err)
	}
	return key, nil
}

// EditProviderMode 统一解析编辑接口来源。显式模式优先；缺少模式的旧
// 配置只要有独立地址或密钥就迁移为 own，避免把图像密钥发到独立地址。
func (s Settings) EditProviderMode() string {
	switch strings.ToLower(strings.TrimSpace(s.OpenAI.EditProvider)) {
	case EditProviderShared:
		return EditProviderShared
	case EditProviderOwn:
		return EditProviderOwn
	default:
		if strings.TrimSpace(s.OpenAI.EditBaseURL) != "" || s.OpenAI.EditAPIKeyEnc != "" {
			return EditProviderOwn
		}
		return EditProviderShared
	}
}

// EditBaseURL 是编辑请求实际使用的地址；own 模式不回退到图像地址。
func (s Settings) EditBaseURL() string {
	if s.EditProviderMode() == EditProviderOwn {
		return strings.TrimSpace(s.OpenAI.EditBaseURL)
	}
	return strings.TrimSpace(s.OpenAI.BaseURL)
}

// EditKey 解密编辑请求所用的密钥；own 模式绝不回退到图像密钥。
func (s Settings) EditKey() (string, error) {
	if s.EditProviderMode() != EditProviderOwn {
		return s.APIKey()
	}
	if s.OpenAI.EditAPIKeyEnc == "" {
		return "", nil
	}
	key, err := secure.Unprotect(s.OpenAI.EditAPIKeyEnc)
	if err != nil {
		return "", apperr.Wrap("PROVIDER_AUTH", "无法读取已保存的局部重绘 API Key，请重新填写", err)
	}
	return key, nil
}

// TextProviderMode 报告对话请求是否复用图像接口。
func (s Settings) TextProviderMode() string {
	if strings.EqualFold(strings.TrimSpace(s.OpenAI.TextProvider), TextProviderOwn) {
		return TextProviderOwn
	}
	return TextProviderShared
}

// TextBaseURL 是用于对话补全的接口地址。
func (s Settings) TextBaseURL() string {
	if s.TextProviderMode() == TextProviderOwn {
		return strings.TrimSpace(s.OpenAI.TextBaseURL)
	}
	return strings.TrimSpace(s.OpenAI.BaseURL)
}

// TextKey 解密对话补全所用的密钥；own 模式绝不回退
// 到图像密钥。
func (s Settings) TextKey() (string, error) {
	if s.TextProviderMode() != TextProviderOwn {
		return s.APIKey()
	}
	if s.OpenAI.TextAPIKeyEnc == "" {
		return "", nil
	}
	key, err := secure.Unprotect(s.OpenAI.TextAPIKeyEnc)
	if err != nil {
		return "", apperr.Wrap("PROVIDER_AUTH", "无法读取已保存的文本接口 API Key，请重新填写", err)
	}
	return key, nil
}

// SettingsPath 是应用级 AI 配置文件。
func SettingsPath() (string, error) {
	dir, err := project.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ai.json"), nil
}

func defaults() Settings {
	return Settings{
		DefaultProvider: ProviderComfyUI,
		Comfy: ComfyConfig{
			BaseURL:  "http://127.0.0.1:8188",
			Workflow: sdxlWorkflow,
		},
		OpenAI: storedOpenAI{
			BaseURL:      "https://api.openai.com/v1",
			Model:        "gpt-image-1",
			TextModel:    "gpt-4o-mini",
			Size:         "1024x1024",
			TextProvider: TextProviderShared,
		},
	}
}

// LoadSettings 读取 ai.json，为缺失的字段填入默认值。
func LoadSettings() Settings {
	out := defaults()
	path, err := SettingsPath()
	if err != nil {
		return out
	}
	var stored storedSettings
	if err := fsutil.ReadJSON(path, &stored); err != nil {
		return out
	}
	if stored.DefaultProvider == ProviderComfyUI || stored.DefaultProvider == ProviderOpenAI {
		out.DefaultProvider = stored.DefaultProvider
	}
	if strings.TrimSpace(stored.Comfy.BaseURL) != "" {
		out.Comfy.BaseURL = strings.TrimSpace(stored.Comfy.BaseURL)
	}
	if strings.TrimSpace(stored.OpenAI.BaseURL) != "" {
		out.OpenAI.BaseURL = strings.TrimSpace(stored.OpenAI.BaseURL)
	}
	if strings.TrimSpace(stored.OpenAI.Model) != "" {
		out.OpenAI.Model = strings.TrimSpace(stored.OpenAI.Model)
	}
	out.OpenAI.EditModel = strings.TrimSpace(stored.OpenAI.EditModel)
	// 保留缺失模式的标记，让旧客户端提交独立字段时仍能兼容推断。
	// View 和请求路由统一通过 EditProviderMode 解析有效模式。
	out.OpenAI.EditProvider = strings.ToLower(strings.TrimSpace(stored.OpenAI.EditProvider))
	out.OpenAI.EditBaseURL = strings.TrimRight(strings.TrimSpace(stored.OpenAI.EditBaseURL), "/")
	out.OpenAI.EditAPIKeyEnc = stored.OpenAI.EditAPIKeyEnc
	if strings.TrimSpace(stored.OpenAI.TextModel) != "" {
		out.OpenAI.TextModel = strings.TrimSpace(stored.OpenAI.TextModel)
	}
	if strings.TrimSpace(stored.OpenAI.Size) != "" {
		out.OpenAI.Size = strings.TrimSpace(stored.OpenAI.Size)
	}
	out.OpenAI.APIKeyEnc = stored.OpenAI.APIKeyEnc
	out.OpenAI.TextProvider = stored.OpenAI.TextProvider
	if out.OpenAI.TextProvider == "" {
		out.OpenAI.TextProvider = TextProviderShared
	}
	out.OpenAI.TextBaseURL = strings.TrimSpace(stored.OpenAI.TextBaseURL)
	out.OpenAI.TextAPIKeyEnc = stored.OpenAI.TextAPIKeyEnc
	return out
}

// View 为界面展示而对设置做脱敏。
func View(settings Settings) SettingsView {
	return SettingsView{
		DefaultProvider: settings.DefaultProvider,
		Comfy:           settings.Comfy,
		OpenAI: OpenAIPublic{
			BaseURL:      settings.OpenAI.BaseURL,
			Model:        settings.OpenAI.Model,
			EditModel:    settings.OpenAI.EditModel,
			EditProvider: settings.EditProviderMode(),
			EditBaseURL:  settings.OpenAI.EditBaseURL,
			EditHasKey:   settings.OpenAI.EditAPIKeyEnc != "",
			TextModel:    settings.OpenAI.TextModel,
			Size:         settings.OpenAI.Size,
			HasKey:       settings.OpenAI.APIKeyEnc != "",
			TextProvider: settings.TextProviderMode(),
			TextBaseURL:  settings.OpenAI.TextBaseURL,
			TextHasKey:   settings.OpenAI.TextAPIKeyEnc != "",
		},
	}
}

// SaveSettings 把表单写回磁盘，并对新提交的密钥做加密。
func SaveSettings(input SettingsInput) (SettingsView, error) {
	current := LoadSettings()
	next := current
	if input.DefaultProvider == ProviderComfyUI || input.DefaultProvider == ProviderOpenAI {
		next.DefaultProvider = input.DefaultProvider
	}
	if base := strings.TrimRight(strings.TrimSpace(input.Comfy.BaseURL), "/"); base != "" {
		next.Comfy.BaseURL = base
	}
	if base := strings.TrimRight(strings.TrimSpace(input.OpenAI.BaseURL), "/"); base != "" {
		next.OpenAI.BaseURL = base
	}
	if model := strings.TrimSpace(input.OpenAI.Model); model != "" {
		next.OpenAI.Model = model
	}
	next.OpenAI.EditModel = strings.TrimSpace(input.OpenAI.EditModel)
	switch strings.ToLower(strings.TrimSpace(input.OpenAI.EditProvider)) {
	case EditProviderOwn:
		next.OpenAI.EditProvider = EditProviderOwn
	case EditProviderShared:
		next.OpenAI.EditProvider = EditProviderShared
	default:
		// 缺少新字段的表单保留已有选择；旧 own 配置即使清空密钥
		// 也不能意外变成 shared。尚无独立字段时留待新增字段后推断。
		if current.EditProviderMode() == EditProviderOwn {
			next.OpenAI.EditProvider = EditProviderOwn
		}
	}
	// 切回 shared 或旧客户端省略地址时，不删除已存独立配置。
	if base := strings.TrimRight(strings.TrimSpace(input.OpenAI.EditBaseURL), "/"); base != "" {
		next.OpenAI.EditBaseURL = base
	}
	if textModel := strings.TrimSpace(input.OpenAI.TextModel); textModel != "" {
		next.OpenAI.TextModel = textModel
	}
	if size := strings.TrimSpace(input.OpenAI.Size); size != "" {
		next.OpenAI.Size = size
	}
	switch strings.ToLower(strings.TrimSpace(input.OpenAI.TextProvider)) {
	case TextProviderOwn:
		next.OpenAI.TextProvider = TextProviderOwn
	case TextProviderShared:
		next.OpenAI.TextProvider = TextProviderShared
	default:
		if next.OpenAI.TextProvider == "" {
			next.OpenAI.TextProvider = TextProviderShared
		}
	}
	if next.OpenAI.TextProvider == TextProviderOwn {
		next.OpenAI.TextBaseURL = strings.TrimRight(strings.TrimSpace(input.OpenAI.TextBaseURL), "/")
	}
	switch {
	case input.OpenAI.ClearKey:
		next.OpenAI.APIKeyEnc = ""
	case strings.TrimSpace(input.OpenAI.APIKey) != "":
		enc, err := secure.Protect(strings.TrimSpace(input.OpenAI.APIKey))
		if err != nil {
			return SettingsView{}, apperr.Wrap("PROVIDER_AUTH", "无法加密 API Key", err)
		}
		next.OpenAI.APIKeyEnc = enc
	}
	switch {
	case input.OpenAI.EditClearKey:
		next.OpenAI.EditAPIKeyEnc = ""
	case strings.TrimSpace(input.OpenAI.EditAPIKey) != "":
		enc, err := secure.Protect(strings.TrimSpace(input.OpenAI.EditAPIKey))
		if err != nil {
			return SettingsView{}, apperr.Wrap("PROVIDER_AUTH", "无法加密局部重绘接口的 API Key", err)
		}
		next.OpenAI.EditAPIKeyEnc = enc
	}
	switch {
	case input.OpenAI.TextClearKey:
		next.OpenAI.TextAPIKeyEnc = ""
	case strings.TrimSpace(input.OpenAI.TextAPIKey) != "":
		enc, err := secure.Protect(strings.TrimSpace(input.OpenAI.TextAPIKey))
		if err != nil {
			return SettingsView{}, apperr.Wrap("PROVIDER_AUTH", "无法加密文本接口的 API Key", err)
		}
		next.OpenAI.TextAPIKeyEnc = enc
	}

	// 首次保存把兼容推断结果持久化，以后不会被遗留字段改变模式。
	next.OpenAI.EditProvider = next.EditProviderMode()

	path, err := SettingsPath()
	if err != nil {
		return SettingsView{}, apperr.Wrap("IO", "无法定位应用配置目录", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return SettingsView{}, apperr.Wrap("IO", "无法创建应用配置目录", err)
	}
	stored := storedSettings{
		DefaultProvider: next.DefaultProvider,
		Comfy:           next.Comfy,
		OpenAI:          next.OpenAI,
	}
	if err := fsutil.WriteJSONAtomic(path, stored, 0o600); err != nil {
		return SettingsView{}, apperr.Wrap("IO", "无法保存 AI 配置", err)
	}
	return View(next), nil
}
