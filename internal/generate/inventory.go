package generate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"pixelbench/internal/apperr"
)

var (
	objectInfoMu    sync.Mutex
	objectInfoCache = map[string]cachedObjectInfo{}
)

type cachedObjectInfo struct {
	at   time.Time
	info objectInfo
}

// loadObjectInfo 读取并短缓存 ComfyUI 的节点信息；参考图接线
// 用它确认固定依赖是否可用。
func loadObjectInfo(ctx context.Context, client *http.Client, base string, force bool) (objectInfo, error) {
	objectInfoMu.Lock()
	if entry, ok := objectInfoCache[base]; ok && !force && time.Since(entry.at) < 45*time.Second {
		objectInfoMu.Unlock()
		return entry.info, nil
	}
	objectInfoMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/object_info", nil)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "ComfyUI 地址无效", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法连接 ComfyUI，请确认它已启动并监听 "+base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, apperr.New("PROVIDER_UNAVAILABLE", "无法读取 ComfyUI 节点信息").
			WithDetail(fmt.Sprintf("HTTP %d: %s", resp.StatusCode, readSnippet(resp.Body)))
	}
	var info objectInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "ComfyUI 节点信息不是有效的 JSON", err)
	}
	objectInfoMu.Lock()
	objectInfoCache[base] = cachedObjectInfo{at: time.Now(), info: info}
	objectInfoMu.Unlock()
	return info, nil
}

// enumOptions 从 /object_info 提取某个输入的枚举列表。缺失的
// 节点类或纯文本输入会得到空列表。
func enumOptions(node objectNode, input string) []string {
	raw, ok := node.Input.Required[input]
	if !ok {
		return []string{}
	}
	var spec []json.RawMessage
	if err := json.Unmarshal(raw, &spec); err != nil || len(spec) == 0 {
		return []string{}
	}
	var options []string
	if err := json.Unmarshal(spec[0], &options); err != nil {
		return []string{}
	}
	out := make([]string, 0, len(options))
	seen := map[string]bool{}
	for _, option := range options {
		name := strings.TrimSpace(option)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
