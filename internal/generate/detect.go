package generate

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// ComfyDetection 是一次“找找本机有没有 ComfyUI”的结果。只检测服务
// 是否可达，不读取已安装模型；模型由产品内置并固定。
type ComfyDetection struct {
	BaseURL string   `json:"baseUrl"`
	Tried   []string `json:"tried"`
}

// comfyCandidates 依次是：用户填写的地址、ComfyUI 桌面版常见端口、
// 便携版默认端口。去重后逐個探测。
func comfyCandidates(preferred string) []string {
	out := make([]string, 0, 6)
	seen := map[string]bool{}
	add := func(raw string) {
		base := normalizeComfyBase(raw)
		if base == "" || seen[base] {
			return
		}
		seen[base] = true
		out = append(out, base)
	}
	add(preferred)
	add("http://127.0.0.1:8188")
	add("http://127.0.0.1:8000")
	add("http://127.0.0.1:8189")
	add("http://127.0.0.1:8080")
	add("http://localhost:8188")
	return out
}

// normalizeComfyBase 把 "127.0.0.1:8188" 这类写法补成完整地址，
// 并去掉末尾斜杠；空值返回空串。
func normalizeComfyBase(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if !strings.Contains(text, "://") {
		text = "http://" + text
	}
	text = strings.TrimRight(text, "/")
	if _, err := validateHTTPURL(text, "ComfyUI"); err != nil {
		return ""
	}
	return text
}

// DetectComfyUI 依次探测候选地址，返回第一个有响应的 ComfyUI。
// 只检测服务，不读取模型清单；探测失败不是错误，只返回空结果。
func DetectComfyUI(ctx context.Context, preferred string) ComfyDetection {
	result := ComfyDetection{}
	client := httpClient(3 * time.Second)
	for _, base := range comfyCandidates(preferred) {
		result.Tried = append(result.Tried, base)
		if !comfyResponds(ctx, client, base) {
			continue
		}
		result.BaseURL = base
		return result
	}
	return result
}

// comfyResponds 用 /system_stats 判断地址后面是不是一个 ComfyUI；
// 老版本没有该接口时退回 /queue。
func comfyResponds(ctx context.Context, client *http.Client, base string) bool {
	for _, path := range []string{"/system_stats", "/queue"} {
		probe, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
		req, err := http.NewRequestWithContext(probe, http.MethodGet, base+path, nil)
		if err != nil {
			cancel()
			return false
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			ok := resp.StatusCode < 400
			cancel()
			if ok {
				return true
			}
			continue
		}
		cancel()
	}
	return false
}
