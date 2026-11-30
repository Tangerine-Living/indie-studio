package generate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pixelbench/internal/apperr"
)

// TextRequest 是一次对话补全：一个 system 角色加上用户内容。
type TextRequest struct {
	System      string  `json:"system"`
	User        string  `json:"user"`
	MaxTokens   int     `json:"maxTokens,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`
}

// TextResult 是模型的回复，已去除首尾空白。
type TextResult struct {
	Text         string `json:"text"`
	Model        string `json:"model"`
	FinishReason string `json:"finishReason,omitempty"`
}

// GenerateText 通过 OpenAI 兼容的对话接口起草文案或图像提示词。
// 它使用与图像生成相同的 base URL 和密钥，以及设置中指定的
// 文本模型。
func GenerateText(settings Settings, req TextRequest) (TextResult, error) {
	return GenerateTextContext(context.Background(), settings, req)
}

// GenerateTextContext 保留调用方取消，并限制单次 HTTP 等待时间。
func GenerateTextContext(ctx context.Context, settings Settings, req TextRequest) (TextResult, error) {
	if err := ctx.Err(); err != nil {
		return TextResult{}, err
	}
	textBase := settings.TextBaseURL()
	if textBase == "" {
		if settings.TextProviderMode() == TextProviderOwn {
			return TextResult{}, apperr.New("PROVIDER_AUTH", "文本接口是独立配置，但还没填地址").
				WithDetail("到「设置 → AI 生成 → 文本模型」填好文本接口地址，或改成沿用图像接口。")
		}
	}
	endpoint, err := url.Parse(strings.TrimRight(textBase, "/"))
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" {
		return TextResult{}, apperr.New("PROVIDER_WORKFLOW", "文本接口地址必须是有效的 http:// 或 https:// 地址")
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/chat/completions"
	endpoint.RawPath = ""
	endpoint.Fragment = ""
	key, err := settings.TextKey()
	if err != nil {
		return TextResult{}, err
	}
	if strings.TrimSpace(key) == "" {
		if settings.TextProviderMode() == TextProviderOwn {
			return TextResult{}, apperr.New("PROVIDER_AUTH", "文本接口是独立配置，但还没填 API Key").
				WithDetail("到「设置 → AI 生成 → 文本模型」填好文本接口的 API Key，或改成沿用图像接口。")
		}
		return TextResult{}, apperr.New("PROVIDER_AUTH", "写文案和 AI 起稿需要 OpenAI 兼容接口的 API Key，先在「设置 → AI 生成」里填写")
	}
	safeDetail := func(detail string) string {
		// URL 错误和供应商错误可能回显地址或凭据，不能进入 UI 或日志。
		for _, secret := range []string{key, settings.OpenAI.APIKeyEnc, settings.OpenAI.TextAPIKeyEnc, endpoint.RawQuery} {
			if secret != "" {
				detail = strings.ReplaceAll(detail, secret, "[redacted]")
			}
		}
		if endpoint.User != nil {
			detail = strings.ReplaceAll(detail, endpoint.User.String(), "[redacted]")
			if password, ok := endpoint.User.Password(); ok && password != "" {
				detail = strings.ReplaceAll(detail, password, "[redacted]")
			}
		}
		for _, values := range endpoint.Query() {
			for _, value := range values {
				if value != "" {
					detail = strings.ReplaceAll(detail, value, "[redacted]")
				}
			}
		}
		return detail
	}
	model := strings.TrimSpace(settings.OpenAI.TextModel)
	if model == "" {
		model = "gpt-4o-mini"
	}
	user := strings.TrimSpace(req.User)
	if user == "" {
		return TextResult{}, apperr.New("INVALID_TEXT", "没有可交给模型的内容")
	}
	temperature := req.Temperature
	if temperature <= 0 {
		temperature = 0.7
	}
	temperature = clampFloat(temperature, 0, 2)
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 1200
	}
	maxTokens = clampInt(maxTokens, 128, 4096)

	payload, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": strings.TrimSpace(req.System)},
			{"role": "user", "content": user},
		},
		"temperature": temperature,
		"max_tokens":  maxTokens,
	})
	if err != nil {
		return TextResult{}, apperr.Wrap("PROVIDER_ERROR", "无法组装文本请求", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return TextResult{}, apperr.New("PROVIDER_UNAVAILABLE", "接口地址无效").WithDetail(safeDetail(err.Error()))
	}
	httpReq.Header.Set("Authorization", "Bearer "+key)
	httpReq.Header.Set("Content-Type", "application/json")
	client := httpClient(100 * time.Second)
	// 确认过的文字不得由 307/308 重定向静默发送到另一个地址。
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return TextResult{}, ctx.Err()
		}
		return TextResult{}, apperr.New("PROVIDER_UNAVAILABLE", "无法连接文本接口").WithDetail(safeDetail(err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		if ctx.Err() != nil {
			return TextResult{}, ctx.Err()
		}
		return TextResult{}, apperr.New("PROVIDER_ERROR", "读取文本接口响应失败").WithDetail(safeDetail(err.Error()))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, code := parseAPIError(raw)
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return TextResult{}, apperr.New("PROVIDER_AUTH", "API Key 无效或没有权限").WithDetail(safeDetail(message))
		}
		if message == "" {
			message = readSnippet(bytes.NewReader(raw))
		}
		detail := fmt.Sprintf("HTTP %d %s: %s", resp.StatusCode, code, message)
		if isModelNotFound(code, message) {
			detail += fmt.Sprintf("\n文本模型「%s」在这个接口不可用，请到「设置 → AI 生成」改填该接口支持的对话模型。", model)
		}
		return TextResult{}, apperr.New("PROVIDER_ERROR", "文本接口返回错误").WithDetail(safeDetail(detail))
	}
	var response struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          json.RawMessage `json:"content"`
				ReasoningContent string          `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return TextResult{}, apperr.New("PROVIDER_ERROR", "无法解析文本接口响应").
			WithDetail(safeDetail(readSnippet(bytes.NewReader(raw))))
	}
	if len(response.Choices) == 0 {
		return TextResult{}, apperr.New("PROVIDER_ERROR", "文本接口没有返回内容")
	}
	choice := response.Choices[0]
	content := strings.TrimSpace(decodeTextContent(choice.Message.Content))
	if content == "" {
		// 推理模型会把输出预算花在 reasoning_content 上，可能
		// 结束时始终没有输出正文。
		if choice.Message.ReasoningContent != "" || choice.FinishReason == "length" {
			return TextResult{}, apperr.New("PROVIDER_ERROR", "模型只返回了推理内容，没有正文").
				WithDetail("当前文本模型是推理模型，输出预算被推理耗尽。请改用更快的对话模型（如 glm-5.3-flash、deepseek-v4-flash），或换一个推理开销更低的模型。")
		}
		return TextResult{}, apperr.New("PROVIDER_ERROR", "文本接口返回了空内容")
	}
	return TextResult{Text: content, Model: model, FinishReason: choice.FinishReason}, nil
}

// decodeTextContent 同时接受纯字符串与部分网关使用的
// 分段数组形式。
func decodeTextContent(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var out strings.Builder
	for _, part := range parts {
		if part.Text != "" {
			out.WriteString(part.Text)
		}
	}
	return out.String()
}

func clampFloat(value, min, max float64) float64 {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
