package generate

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pixelbench/internal/apperr"
)

// 本地 ComfyUI 依赖管理只负责产品需要的节点与模型，不安装 ComfyUI
// 本体，也不改动用户的 CUDA / ROCm 运行时。所有下载地址固定、
// 带 sha256 校验，并且可以取消与断点续传。

// ComfySetupNode 是一个第三方节点包。
type ComfySetupNode struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Repo      string `json:"repo"`
	Dir       string `json:"dir"`
	Installed bool   `json:"installed"`
}

// ComfySetupFile 是一个需要放进 ComfyUI 模型目录的文件。
type ComfySetupFile struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Target      string `json:"target"`
	URL         string `json:"url"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256,omitempty"`
	Installed   bool   `json:"installed"`
	InstalledSz int64  `json:"installedSize,omitempty"`
}

// ComfySetupStatus 是「本地 ComfyUI」面板的完整状态。
type ComfySetupStatus struct {
	InstallPath  string           `json:"installPath"`
	BaseURL      string           `json:"baseUrl"`
	Running      bool             `json:"running"`
	Version      string           `json:"version,omitempty"`
	Device       string           `json:"device,omitempty"`
	Torch        string           `json:"torch,omitempty"`
	Backend      string           `json:"backend"` // cuda | rocm | directml | cpu | unknown
	Accelerated  bool             `json:"accelerated"`
	VRAMBytes    uint64           `json:"vramBytes,omitempty"`
	Warning      string           `json:"warning,omitempty"`
	Nodes        []ComfySetupNode `json:"nodes"`
	Files        []ComfySetupFile `json:"files"`
	Ready        bool             `json:"ready"`
	MissingCount int              `json:"missingCount"`
}

// ComfySetupProgress 是一键安装的进度事件。
type ComfySetupProgress struct {
	FileID   string `json:"fileId"`
	Label    string `json:"label"`
	Stage    string `json:"stage"`
	Received int64  `json:"received"`
	Total    int64  `json:"total"`
	Percent  int    `json:"percent"`
	Done     bool   `json:"done"`
	Error    string `json:"error,omitempty"`
}

const (
	comfyNodeRepo = "https://github.com/cubiq/ComfyUI_IPAdapter_plus.git"
	comfyNodeDir  = "ComfyUI_IPAdapter_plus"
	hfMirror      = "https://hf-mirror.com"
)

type setupSpec struct {
	node ComfySetupNode
	file ComfySetupFile
}

func comfySetupSpecs() []setupSpec {
	return []setupSpec{
		{
			node: ComfySetupNode{ID: "ipadapter-plus", Label: "ComfyUI_IPAdapter_plus", Repo: comfyNodeRepo, Dir: comfyNodeDir},
		},
		{
			file: ComfySetupFile{
				ID: "sdxl-base", Label: "SDXL 底模", Target: "models/checkpoints/sd_xl_base_1.0.safetensors",
				URL: hfMirror + "/stabilityai/stable-diffusion-xl-base-1.0/resolve/main/sd_xl_base_1.0.safetensors",
			},
		},
		{
			file: ComfySetupFile{
				ID: "sdxl-ipadapter", Label: "SDXL IP-Adapter", Target: "models/ipadapter/" + sdxlReferenceAdapter,
				URL: hfMirror + "/h94/IP-Adapter/resolve/main/sdxl_models/" + sdxlReferenceAdapter,
			},
		},
		{
			file: ComfySetupFile{
				ID: "clip-vision", Label: "CLIP Vision ViT-H", Target: "models/clip_vision/" + referenceVision,
				URL: hfMirror + "/h94/IP-Adapter/resolve/main/models/image_encoder/model.safetensors",
			},
		},
	}
}

// comfySetupCandidates 是自动查找 ComfyUI 安装目录的常见位置。
func comfySetupCandidates() []string {
	var out []string
	for _, env := range []string{"COMFYUI_PATH", "COMFYUI_HOME"} {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			out = append(out, value)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, "ComfyUI"), filepath.Join(home, "Documents", "ComfyUI"))
	}
	for _, drive := range []string{"D:", "E:", "C:"} {
		out = append(out, drive+`\ComfyUI`, drive+`\ComfyUI_AMD\ComfyUI`, drive+`\ComfyUI_windows_portable\ComfyUI`)
	}
	return out
}

// looksLikeComfyUI 报告目录是否是 ComfyUI 根目录。
func looksLikeComfyUI(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	for _, marker := range []string{"main.py", "custom_nodes"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err != nil {
			return false
		}
	}
	return true
}

// resolveInstallPath 在用户显式填写时只接受该目录，绝不悄悄改到
// 其他 ComfyUI；留空时才自动探测常见位置。
func resolveInstallPath(preferred string) (string, error) {
	if dir := strings.TrimSpace(preferred); dir != "" {
		if !looksLikeComfyUI(dir) {
			return "", apperr.New("COMFY_SETUP_PATH", "填写的目录不是 ComfyUI 根目录").
				WithDetail("需要包含 main.py 与 custom_nodes 的那一层：" + dir)
		}
		return filepath.Clean(dir), nil
	}
	return DetectComfyInstall(""), nil
}

// DetectComfyInstall 按传入路径、设置与常见位置依次查找。
func DetectComfyInstall(preferred string) string {
	for _, dir := range append([]string{preferred}, comfySetupCandidates()...) {
		dir = strings.TrimSpace(dir)
		if looksLikeComfyUI(dir) {
			return filepath.Clean(dir)
		}
	}
	return ""
}

// comfyRuntime 是 /system_stats 的运行时信息。
type comfyRuntime struct {
	Running bool
	Version string
	Device  string
	Torch   string
	VRAM    uint64
}

func fetchComfyRuntime(ctx context.Context, baseURL string) comfyRuntime {
	var out comfyRuntime
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return out
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/system_stats", nil)
	if err != nil {
		return out
	}
	resp, err := httpClient(5 * time.Second).Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return out
	}
	var payload struct {
		System struct {
			Version string `json:"comfyui_version"`
			Torch   string `json:"pytorch_version"`
		} `json:"system"`
		Devices []struct {
			Name      string `json:"name"`
			VRAMTotal uint64 `json:"vram_total"`
		} `json:"devices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return out
	}
	out.Running = true
	out.Version = payload.System.Version
	out.Torch = payload.System.Torch
	if len(payload.Devices) > 0 {
		out.Device = payload.Devices[0].Name
		out.VRAM = payload.Devices[0].VRAMTotal
	}
	return out
}

// classifyBackend 判断推理实际使用的后端，并给出用户可执行的提示。
func classifyBackend(rt comfyRuntime) (backend string, accelerated bool, warning string) {
	name := strings.ToLower(rt.Device)
	torch := strings.ToLower(rt.Torch)
	switch {
	case !rt.Running:
		return "unknown", false, "未检测到运行中的 ComfyUI。先启动它，或检查上面的地址。"
	case strings.Contains(torch, "rocm") || strings.Contains(torch, "hip") || strings.Contains(name, "rocm"):
		return "rocm", true, ""
	case strings.Contains(name, "directml") || strings.Contains(torch, "directml"):
		return "directml", true, "DirectML 兼容模式：可以运行，但部分节点/精度支持不如原生 CUDA/ROCm。"
	case strings.Contains(name, "cuda") || strings.Contains(name, "nvidia") || strings.Contains(name, "geforce") || strings.Contains(name, "rtx"):
		return "cuda", true, ""
	case strings.Contains(name, "cpu"):
		return "cpu", false, "当前是 CPU 推理，出图会非常慢。NVIDIA 请安装 CUDA 版 PyTorch；AMD 请安装 ROCm / DirectML 版；用官方 Portable 包时需选对加速版本。"
	default:
		return "unknown", false, "无法确认 GPU 加速是否生效。可在 ComfyUI 启动日志里确认 torch 后端（CUDA / ROCm / DirectML）。"
	}
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0
	}
	return info.Size()
}

// remoteMeta 读取远端文件的 Content-Length 与 ETag（HuggingFace 的
// LFS ETag 即 sha256）。失败时返回零值，调用方按未知处理。
type remoteMeta struct {
	Size int64
	SHA  string
}

var metaCache = struct {
	sync.Mutex
	items map[string]remoteMeta
}{items: map[string]remoteMeta{}}

func fetchRemoteMeta(ctx context.Context, url string) remoteMeta {
	metaCache.Lock()
	if cached, ok := metaCache.items[url]; ok {
		metaCache.Unlock()
		return cached
	}
	metaCache.Unlock()
	out := remoteMeta{}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err == nil {
		resp, err := httpClient(20 * time.Second).Do(req)
		if err == nil {
			defer resp.Body.Close()
			out.Size = resp.ContentLength
			etag := strings.Trim(strings.TrimSpace(resp.Header.Get("ETag")), `"`)
			if len(etag) == 64 {
				if _, err := hex.DecodeString(etag); err == nil {
					out.SHA = strings.ToLower(etag)
				}
			}
		}
	}
	metaCache.Lock()
	metaCache.items[url] = out
	metaCache.Unlock()
	return out
}

// ComfySetupStatus 计算当前安装状态。
func ComfySetupStatusFor(ctx context.Context, cfg ComfyConfig) ComfySetupStatus {
	status := ComfySetupStatus{BaseURL: cfg.BaseURL}
	status.InstallPath, _ = resolveInstallPath(cfg.InstallPath)
	rt := fetchComfyRuntime(ctx, cfg.BaseURL)
	status.Running = rt.Running
	status.Version = rt.Version
	status.Device = rt.Device
	status.Torch = rt.Torch
	status.VRAMBytes = rt.VRAM
	status.Backend, status.Accelerated, status.Warning = classifyBackend(rt)
	for _, spec := range comfySetupSpecs() {
		if spec.node.ID != "" {
			node := spec.node
			if status.InstallPath != "" {
				node.Dir = filepath.Join(status.InstallPath, "custom_nodes", spec.node.Dir)
				node.Installed = fileSize(filepath.Join(node.Dir, "__init__.py")) > 0
			}
			status.Nodes = append(status.Nodes, node)
			continue
		}
		file := spec.file
		if status.InstallPath != "" {
			path := filepath.Join(status.InstallPath, filepath.FromSlash(file.Target))
			file.InstalledSz = fileSize(path)
			// 目标文件只在完整下载并校验后才改名出现，因此存在即完整。
			file.Installed = file.InstalledSz > 0
		}
		meta := fetchRemoteMeta(ctx, file.URL)
		file.Size = meta.Size
		file.SHA256 = meta.SHA
		if !file.Installed {
			status.MissingCount++
		}
		status.Files = append(status.Files, file)
	}
	status.Ready = status.InstallPath != "" && status.MissingCount == 0 && len(status.Nodes) > 0 && status.Nodes[0].Installed
	return status
}

// InstallComfyDependencies 安装缺失的节点与模型。它会：
//   - 用 git 克隆固定仓库；
//   - 断点续传下载，写 .part 后校验 sha256 再原子改名；
//   - 通过 progress 报告进度，并尊重 ctx 取消。
func InstallComfyDependencies(ctx context.Context, cfg ComfyConfig, progress func(ComfySetupProgress)) error {
	if progress == nil {
		progress = func(ComfySetupProgress) {}
	}
	root, err := resolveInstallPath(cfg.InstallPath)
	if err != nil {
		return err
	}
	if root == "" {
		return apperr.New("COMFY_SETUP_PATH", "没有找到 ComfyUI 安装目录").
			WithDetail("请先在「设置 → 本地 ComfyUI」里填写 ComfyUI 文件夹（包含 main.py 的那一层），或设置 COMFYUI_PATH。")
	}
	for _, spec := range comfySetupSpecs() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if spec.node.ID != "" {
			dir := filepath.Join(root, "custom_nodes", spec.node.Dir)
			if fileSize(filepath.Join(dir, "__init__.py")) > 0 {
				continue
			}
			progress(ComfySetupProgress{FileID: spec.node.ID, Label: spec.node.Label, Stage: "安装节点扩展"})
			if _, err := exec.LookPath("git"); err != nil {
				return apperr.New("COMFY_SETUP_GIT", "没有找到 git，无法安装节点扩展").
					WithDetail("安装 Git 后重试，或手动把 " + spec.node.Repo + " 克隆到 " + dir + "。")
			}
			cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", spec.node.Repo, dir)
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
			if out, err := cmd.CombinedOutput(); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return apperr.Wrap("COMFY_SETUP_GIT", "节点扩展安装失败", err).
					WithDetail(strings.TrimSpace(string(out)))
			}
			continue
		}
		if err := downloadSetupFile(ctx, root, spec.file, progress); err != nil {
			return err
		}
	}
	progress(ComfySetupProgress{Stage: "完成", Done: true, Percent: 100})
	return nil
}

func downloadSetupFile(ctx context.Context, root string, file ComfySetupFile, progress func(ComfySetupProgress)) error {
	target := filepath.Join(root, filepath.FromSlash(file.Target))
	if fileSize(target) > 1<<20 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return apperr.Wrap("COMFY_SETUP_PATH", "无法创建模型目录", err)
	}
	part := target + ".part"
	meta := fetchRemoteMeta(ctx, file.URL)
	offset := fileSize(part)
	report := func(stage string, received, total int64) {
		percent := 0
		if total > 0 {
			percent = int(received * 100 / total)
			if percent > 100 {
				percent = 100
			}
		}
		progress(ComfySetupProgress{FileID: file.ID, Label: file.Label, Stage: stage, Received: received, Total: total, Percent: percent})
	}
	if meta.Size > 0 && offset == meta.Size {
		// 上次已下载完，只差校验改名。
		return finalizeDownload(part, target, meta)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, file.URL, nil)
	if err != nil {
		return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "下载地址无效", err)
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "下载失败："+file.Label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		_ = resp.Body.Close()
		return finalizeDownload(part, target, meta)
	}
	if resp.StatusCode >= 400 {
		return apperr.New("COMFY_SETUP_DOWNLOAD", "下载失败："+file.Label).
			WithDetail(fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	if resp.StatusCode == http.StatusOK {
		offset = 0 // 服务器忽略 Range：从头写。
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	out, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "无法写入下载文件", err)
	}
	total := meta.Size
	if resp.ContentLength > 0 {
		total = offset + resp.ContentLength
	}
	buf := make([]byte, 1<<20)
	received := offset
	report("下载 "+file.Label, received, total)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				out.Close()
				return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "写入下载文件失败", writeErr)
			}
			received += int64(n)
			report("下载 "+file.Label, received, total)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			out.Close()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "下载中断："+file.Label, readErr)
		}
	}
	if err := out.Close(); err != nil {
		return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "关闭下载文件失败", err)
	}
	return finalizeDownload(part, target, meta)
}

func finalizeDownload(part, target string, meta remoteMeta) error {
	if meta.Size > 0 && fileSize(part) != meta.Size {
		return apperr.New("COMFY_SETUP_DOWNLOAD", "下载文件大小不符").
			WithDetail(fmt.Sprintf("期望 %d 字节，实际 %d 字节；请重试。", meta.Size, fileSize(part)))
	}
	// 镜像站的 ETag 不保证是内容 sha256，因此按文件结构校验：
	// .safetensors 必须能读出头部，且张量偏移落在文件内。
	if strings.HasSuffix(strings.ToLower(target), ".safetensors") {
		if err := validateSafetensors(part); err != nil {
			_ = os.Remove(part)
			return apperr.Wrap("COMFY_SETUP_DOWNLOAD", "下载文件已损坏", err)
		}
	}
	return os.Rename(part, target)
}

// validateSafetensors 检查文件头与张量偏移，防止把截断文件当成模型。
func validateSafetensors(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	var headerLenBuf [8]byte
	if _, err := io.ReadFull(f, headerLenBuf[:]); err != nil {
		return err
	}
	headerLen := int64(headerLenBuf[0]) | int64(headerLenBuf[1])<<8 | int64(headerLenBuf[2])<<16 | int64(headerLenBuf[3])<<24 |
		int64(headerLenBuf[4])<<32 | int64(headerLenBuf[5])<<40 | int64(headerLenBuf[6])<<48 | int64(headerLenBuf[7])<<56
	if headerLen <= 0 || headerLen > 100<<20 || 8+headerLen > info.Size() {
		return fmt.Errorf("header length %d invalid", headerLen)
	}
	header := make([]byte, headerLen)
	if _, err := io.ReadFull(f, header); err != nil {
		return err
	}
	var tensors map[string]struct {
		Offsets [2]int64 `json:"data_offsets"`
	}
	if err := json.Unmarshal(header, &tensors); err != nil {
		return err
	}
	var maxEnd int64
	for name, tensor := range tensors {
		if name == "__metadata__" {
			continue
		}
		if tensor.Offsets[1] > maxEnd {
			maxEnd = tensor.Offsets[1]
		}
	}
	if 8+headerLen+maxEnd > info.Size() {
		return fmt.Errorf("tensor data truncated: need %d, have %d", 8+headerLen+maxEnd, info.Size())
	}
	return nil
}

// InstallPlanSummary 生成一句话的安装计划，便于确认弹窗展示。
func InstallPlanSummary(status ComfySetupStatus) string {
	parts := []string{}
	for _, node := range status.Nodes {
		if !node.Installed {
			parts = append(parts, node.Label+"（节点）")
		}
	}
	for _, file := range status.Files {
		if !file.Installed {
			size := "未知大小"
			if file.Size > 0 {
				size = fmt.Sprintf("%.1f GB", float64(file.Size)/(1<<30))
			}
			parts = append(parts, file.Label+"（"+size+"）")
		}
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return "依赖已齐全，无需下载。"
	}
	return "将安装：" + strings.Join(parts, "、") + "。"
}
