package generate

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"pixelbench/internal/apperr"
)

// TestResult 是一次服务连通性检查的结果。
type TestResult struct {
	OK      bool        `json:"ok"`
	Message string      `json:"message"`
	Detail  string      `json:"detail,omitempty"`
	Text    *TestResult `json:"text,omitempty"`
}

// GeneratedImage 是服务方的一次输出，仍为编码格式（PNG 或 JPEG）。
type GeneratedImage struct {
	Data   []byte
	Format string
	// SourceData 可选，内置 SDXL 的 VAEDecode 原始 PNG；不占候选数量。
	SourceData []byte
	// SourceNode 是原图输出的 ComfyUI 节点 ID，用于来源记录。
	SourceNode string
}

// ProgressFunc 向任务队列报告粗略的任务进度。
type ProgressFunc func(percent int, stage string)

// Provider 是一个可插拔的图像后端。实现必须在每次网络调用中
// 遵循 ctx 的取消。
type Provider interface {
	ID() string
	Test(ctx context.Context) (TestResult, error)
	Generate(ctx context.Context, req JobRequest, progress ProgressFunc) ([]GeneratedImage, error)
}

// NewProvider 根据已保存的设置解析服务方 id。
func NewProvider(settings Settings, id string) (Provider, error) {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "":
		return NewProvider(settings, settings.DefaultProvider)
	case ProviderComfyUI:
		return newComfy(settings.Comfy)
	case ProviderOpenAI:
		return newOpenAI(settings)
	default:
		return nil, apperr.New("PROVIDER_UNKNOWN", "未知的生成服务").WithDetail(id)
	}
}

func httpClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

// readSnippet 把错误响应体截短，便于界面与日志展示。
func readSnippet(body io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(body, 4096))
	text := strings.TrimSpace(string(raw))
	if len(text) > 400 {
		text = text[:400] + "…"
	}
	return text
}

// baseName 去掉模型文件名的目录部分，用于展示。
func baseName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
		return name[idx+1:]
	}
	return name
}

// containsString 报告清单里是否有这个文件名。
func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func validateHTTPURL(raw, label string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		return "", apperr.New("PROVIDER_WORKFLOW", label+" 未填写地址")
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return "", apperr.New("PROVIDER_WORKFLOW", label+" 地址必须以 http:// 或 https:// 开头").WithDetail(base)
	}
	return base, nil
}
