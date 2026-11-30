package generate

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestClassifyBackend(t *testing.T) {
	cases := []struct {
		name        string
		rt          comfyRuntime
		backend     string
		accelerated bool
		warn        bool
	}{
		{"NVIDIA CUDA", comfyRuntime{Running: true, Device: "cuda:0 NVIDIA GeForce RTX 4070", Torch: "2.5.1+cu124"}, "cuda", true, false},
		{"AMD ROCm", comfyRuntime{Running: true, Device: "cuda:0 AMD Radeon RX 9070 XT : native", Torch: "2.14.0+rocm10.1.0"}, "rocm", true, false},
		{"DirectML", comfyRuntime{Running: true, Device: "privateuseone:0 DirectML", Torch: "2.4.0"}, "directml", true, true},
		{"CPU", comfyRuntime{Running: true, Device: "cpu", Torch: "2.5.0"}, "cpu", false, true},
		{"离线", comfyRuntime{}, "unknown", false, true},
	}
	for _, c := range cases {
		backend, accelerated, warning := classifyBackend(c.rt)
		if backend != c.backend || accelerated != c.accelerated || (warning != "") != c.warn {
			t.Errorf("%s: got (%q,%v,%q)", c.name, backend, accelerated, warning)
		}
	}
}

func TestComfySetupStatusDetectsInstalledPieces(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"main.py", "custom_nodes/ComfyUI_IPAdapter_plus/__init__.py"} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 安装一个合法的 safetensors 占位文件，验证“已安装”判定。
	ipadapterPath := filepath.Join(root, "models", "ipadapter", sdxlReferenceAdapter)
	if err := os.MkdirAll(filepath.Dir(ipadapterPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ipadapterPath, tinySafetensors(t), 0o644); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/system_stats" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"system":  map[string]any{"comfyui_version": "0.46.3", "pytorch_version": "2.14.0+rocm10.1.0"},
			"devices": []map[string]any{{"name": "cuda:0 AMD Radeon RX 9070 XT : native", "vram_total": 17 << 30}},
		})
	}))
	defer server.Close()

	status := ComfySetupStatusFor(context.Background(), ComfyConfig{BaseURL: server.URL, InstallPath: root})
	if status.InstallPath != root || !status.Running || status.Backend != "rocm" || !status.Accelerated {
		t.Fatalf("status = %+v", status)
	}
	if len(status.Nodes) != 1 || !status.Nodes[0].Installed {
		t.Fatalf("node status = %+v", status.Nodes)
	}
	var adapter ComfySetupFile
	for _, file := range status.Files {
		if file.ID == "sdxl-ipadapter" {
			adapter = file
		}
	}
	if !adapter.Installed || adapter.InstalledSz == 0 {
		t.Fatalf("adapter should be detected as installed: %+v", adapter)
	}
	if status.Ready {
		t.Fatal("SDXL 底模与 CLIP Vision 缺失时不应报告 ready")
	}
	if status.MissingCount == 0 {
		t.Fatal("missing count should reflect absent files")
	}
}

func TestInstallComfyDependenciesRequiresInstallPath(t *testing.T) {
	err := InstallComfyDependencies(context.Background(), ComfyConfig{InstallPath: filepath.Join(t.TempDir(), "missing")}, nil)
	if err == nil {
		t.Fatal("missing ComfyUI path must fail")
	}
}

func TestValidateSafetensors(t *testing.T) {
	valid := filepath.Join(t.TempDir(), "ok.safetensors")
	if err := os.WriteFile(valid, tinySafetensors(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateSafetensors(valid); err != nil {
		t.Fatalf("valid file rejected: %v", err)
	}
	truncated := filepath.Join(t.TempDir(), "bad.safetensors")
	if err := os.WriteFile(truncated, []byte("not a model"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateSafetensors(truncated); err == nil {
		t.Fatal("truncated file must be rejected")
	}
}

// TestLiveComfySetup 对真实 ComfyUI 目录执行一次依赖安装，
// 用于人工验收下载/校验/落盘链路。默认跳过。
// 运行：PB_LIVE_SETUP=1 PB_LIVE_SETUP_ROOT=D:\ComfyUI_AMD\ComfyUI go test ./internal/generate -run TestLiveComfySetup -v -timeout 3h
func TestLiveComfySetup(t *testing.T) {
	if os.Getenv("PB_LIVE_SETUP") != "1" {
		t.Skip("set PB_LIVE_SETUP=1 to install against a real ComfyUI")
	}
	root := os.Getenv("PB_LIVE_SETUP_ROOT")
	cfg := ComfyConfig{BaseURL: "http://127.0.0.1:8188", InstallPath: root}
	last := ""
	err := InstallComfyDependencies(context.Background(), cfg, func(p ComfySetupProgress) {
		if p.Stage != last {
			last = p.Stage
			t.Logf("%s %d%% %d/%d", p.Stage, p.Percent, p.Received, p.Total)
		}
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	status := ComfySetupStatusFor(context.Background(), cfg)
	if status.MissingCount != 0 || !status.Ready {
		t.Fatalf("dependencies incomplete: %+v", status)
	}
	t.Logf("backend=%s device=%s", status.Backend, status.Device)
}

// tinySafetensors 生成一个合法的最小 safetensors（一个空张量）。
func tinySafetensors(t *testing.T) []byte {
	t.Helper()
	header, _ := json.Marshal(map[string]any{
		"w": map[string]any{"dtype": "F32", "shape": []int{1}, "data_offsets": []int{0, 4}},
	})
	out := make([]byte, 8+len(header)+4)
	binary.LittleEndian.PutUint64(out[:8], uint64(len(header)))
	copy(out[8:], header)
	return out
}
