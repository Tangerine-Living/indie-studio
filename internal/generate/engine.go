package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Engine 是本地出图引擎。模型内置且固定，只保留 SDXL 一个底座。
type Engine string

// EngineSDXL 是本地唯一的出图引擎：1024 原生，风格覆盖广，
// IP-Adapter / 局部重绘生态完整。
const EngineSDXL Engine = "sdxl"

// ResolveEngine 返回本地唯一的出图引擎。保留函数是为了让调用方
// 有统一入口，未来扩展其他底座时也收敛在这里。
func ResolveEngine() Engine {
	return EngineSDXL
}

// vramCache 缓存 ComfyUI 报告的显存，避免每个任务都多打一次接口。
var vramCache struct {
	mu    sync.Mutex
	base  string
	bytes uint64
	at    time.Time
}

// ComfyVRAM 读取 ComfyUI 的显存总量；失败时返回 0（按未知处理）。
func ComfyVRAM(ctx context.Context, cfg ComfyConfig) uint64 {
	vramCache.mu.Lock()
	if vramCache.base == cfg.BaseURL && time.Since(vramCache.at) < time.Minute {
		value := vramCache.bytes
		vramCache.mu.Unlock()
		return value
	}
	vramCache.mu.Unlock()

	base, err := validateHTTPURL(cfg.BaseURL, "ComfyUI")
	if err != nil {
		return 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/system_stats", nil)
	if err != nil {
		return 0
	}
	resp, err := httpClient(3 * time.Second).Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	var payload struct {
		Devices []struct {
			VRAMTotal uint64 `json:"vram_total"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || len(payload.Devices) == 0 {
		return 0
	}
	total := payload.Devices[0].VRAMTotal
	vramCache.mu.Lock()
	vramCache.base, vramCache.bytes, vramCache.at = cfg.BaseURL, total, time.Now()
	vramCache.mu.Unlock()
	return total
}

// FreeComfyMemory 让 ComfyUI 卸载已加载的模型并释放显存。
func FreeComfyMemory(ctx context.Context, cfg ComfyConfig) error {
	base, err := validateHTTPURL(cfg.BaseURL, "ComfyUI")
	if err != nil {
		return err
	}
	body := strings.NewReader(`{"unload_models":true,"free_memory":true}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/free", body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient(5 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil // 老版本没有 /free：忽略即可
	}
	return nil
}
