package generate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
)

// Manager 拥有生成任务队列。任务逐个运行，因此本地的
// ComfyUI 实例绝不会被并行的付费调用同时打到。
type Manager struct {
	mu sync.Mutex
	// persistMu 串行化任务文件的写入：旧快照绝不能落在
	// 新快照之后（迟到的 "done" 写入可能抹掉一次采纳记录）。
	persistMu  sync.Mutex
	jobs       map[string]*Job
	order      []string
	cancels    map[string]context.CancelFunc
	deleted    map[string]bool
	sem        chan struct{}
	settings   func() Settings
	providerFn func(Settings, string) (Provider, error)
	emit       func([]Job)
	link       func(jobID, file string) string
	root       string
	lastEmit   time.Time
	closed     bool
	wg         sync.WaitGroup
}

// NewManager 创建队列，从 settingsFn 读取设置。link 把已保存的
// 图片映射为 webview 可加载的 URL；emit 把任务推送到界面。
func NewManager(settings func() Settings, link func(jobID, file string) string, emit func([]Job)) *Manager {
	return &Manager{
		jobs:       map[string]*Job{},
		cancels:    map[string]context.CancelFunc{},
		deleted:    map[string]bool{},
		sem:        make(chan struct{}, 1),
		settings:   settings,
		providerFn: NewProvider,
		emit:       emit,
		link:       link,
	}
}

// comfyPlan 是一次 ComfyUI 任务的解析结果：最终配置、引擎，以及
// 本次实际使用的模型（用于确认弹窗与任务卡片）。
type comfyPlan struct {
	cfg    ComfyConfig
	engine Engine
	model  string
}

// PreviewModel 在不提交任务的情况下解析本次会用到的模型名，和真正
// 执行走同一条链路，避免弹窗里显示的和实际用的对不上。
func (m *Manager) PreviewModel(ctx context.Context, req JobRequest) (string, error) {
	plan, err := m.planComfy(ctx, req)
	if err != nil {
		return "", err
	}
	return plan.model, nil
}

// displayModel 把 ComfyUI 的文件名压成展示用的短名（去掉子目录）。
func displayModel(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return baseName(name)
}

// planComfy 使用产品内置、固定的一套本地模型：SDXL 底模、
// SDXL IP-Adapter 与 CLIP Vision。它不读取、也不枚举 ComfyUI
// 上已安装的模型，更不会在不同模型之间做选择。
func (m *Manager) planComfy(ctx context.Context, req JobRequest) (comfyPlan, error) {
	resolved := m.settings().Comfy
	resolved.Workflow = sdxlWorkflow
	resolved.Engine = EngineSDXL
	// 已知 ComfyUI 目录时，只检查内置模型文件是否存在。
	if root := DetectComfyInstall(resolved.InstallPath); root != "" {
		path := filepath.Join(root, "models", "checkpoints", FixedSDXLCheckpoint)
		if fileSize(path) == 0 {
			return comfyPlan{}, apperr.New("PROVIDER_MODEL", "内置 SDXL 模型未安装").
				WithDetail("在「设置 → 本地 ComfyUI」点「一键安装依赖」，安装完成后即可生成。")
		}
	}
	if strings.TrimSpace(req.ReferenceImage) != "" && !localReferenceSupport(EngineSDXL, FixedSDXLCheckpoint) {
		return comfyPlan{}, unsupportedReferenceError(FixedSDXLCheckpoint)
	}
	return comfyPlan{cfg: resolved, engine: EngineSDXL, model: FixedSDXLCheckpoint}, nil
}

func jobsDir(root string) string {
	return filepath.Join(project.WorkbenchDir(root), "jobs")
}

func generatedDir(root, id string) string {
	return filepath.Join(project.WorkbenchDir(root), "generated", id)
}

// Restore 加载某个项目的已持久化任务，并把被中断的任务标记出来。
func (m *Manager) Restore(root string) []Job {
	m.mu.Lock()
	m.root = root
	m.jobs = map[string]*Job{}
	m.order = nil
	m.deleted = map[string]bool{}
	m.mu.Unlock()

	entries, err := os.ReadDir(jobsDir(root))
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			var job Job
			if err := fsutil.ReadJSON(filepath.Join(jobsDir(root), entry.Name()), &job); err != nil {
				continue
			}
			if job.State == JobQueued || job.State == JobRunning {
				job.State = JobFailed
				job.Progress = 0
				job.Error = "应用重启，任务已中断；请重新提交"
				job.UpdatedAt = time.Now().UTC()
				_ = fsutil.WriteJSONAtomic(filepath.Join(jobsDir(root), job.ID+".json"), job, 0o644)
			}
			m.mu.Lock()
			m.jobs[job.ID] = &job
			m.order = append(m.order, job.ID)
			m.mu.Unlock()
		}
	}
	m.cleanupOrphans(root)
	m.sortOrder()
	m.notify()
	return m.List()
}

// cleanupOrphans 清理任务已不存在的结果目录，包括删除时因
// 文件被锁定而未能移除所遗留的目录。
func (m *Manager) cleanupOrphans(root string) {
	base := filepath.Join(project.WorkbenchDir(root), "generated")
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	m.mu.Lock()
	live := make(map[string]bool, len(m.jobs))
	for id := range m.jobs {
		live[id] = true
	}
	m.mu.Unlock()
	for _, entry := range entries {
		if !entry.IsDir() || live[entry.Name()] || !project.ValidID(entry.Name()) {
			continue
		}
		m.purgeGenerated(filepath.Join(base, entry.Name()))
	}
}

func (m *Manager) sortOrder() {
	m.mu.Lock()
	defer m.mu.Unlock()
	sort.SliceStable(m.order, func(i, j int) bool {
		a := m.jobs[m.order[i]]
		b := m.jobs[m.order[j]]
		if a == nil || b == nil {
			return false
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
}

// List 返回按最新优先排序的副本，并已解析好 URL。
func (m *Manager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *Manager) snapshotLocked() []Job {
	out := make([]Job, 0, len(m.order))
	for _, id := range m.order {
		job := m.jobs[id]
		if job == nil {
			continue
		}
		copied := job.clone()
		if m.link != nil {
			for i := range copied.Images {
				copied.Images[i].URL = m.link(copied.ID, copied.Images[i].File)
			}
		}
		out = append(out, copied)
	}
	return out
}

func (m *Manager) notify() {
	m.mu.Lock()
	if m.closed || m.emit == nil {
		m.mu.Unlock()
		return
	}
	m.lastEmit = time.Now()
	jobs := m.snapshotLocked()
	emit := m.emit
	m.mu.Unlock()
	emit(jobs)
}

// Submit 校验请求，将其持久化并启动工作协程。
func (m *Manager) Submit(root string, req JobRequest) (Job, error) {
	settings := m.settings()
	normalized, err := req.normalize(settings.DefaultProvider)
	if err != nil {
		return Job{}, err
	}
	now := time.Now().UTC()
	job := &Job{
		ID:                project.NewID(),
		Provider:          normalized.Provider,
		State:             JobQueued,
		Progress:          0,
		Stage:             "排队中",
		Prompt:            normalized.Prompt,
		NegativePrompt:    normalized.NegativePrompt,
		PromptsPrepared:   normalized.PromptsPrepared,
		Width:             normalized.Width,
		Height:            normalized.Height,
		Count:             normalized.Count,
		Seed:              normalized.Seed,
		AssetType:         normalized.AssetType,
		Name:              normalized.Name,
		MapID:             normalized.MapID,
		MapPurpose:        normalized.MapPurpose,
		MapTop:            normalized.MapTop,
		MapRight:          normalized.MapRight,
		MapBottom:         normalized.MapBottom,
		MapLeft:           normalized.MapLeft,
		StitchWorkspaceID: normalized.StitchWorkspaceID,
		StitchBlockID:     normalized.StitchBlockID,
		StitchRevision:    normalized.StitchRevision,
		Mode:              normalized.Mode,
		TargetAssetID:     normalized.TargetAssetID,
		BaseImage:         normalized.BaseImage,
		Mask:              normalized.Mask,
		ReferenceImage:    normalized.ReferenceImage,
		ReferenceWeight:   normalized.ReferenceWeight,
		Images:            []JobImage{},
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	m.mu.Lock()
	if m.root != "" && !sameRoot(m.root, root) {
		m.mu.Unlock()
		return Job{}, apperr.New("PROJECT_CHANGED", "项目已切换，请重新提交")
	}
	if m.root == "" {
		m.root = root
	}
	m.jobs[job.ID] = job
	m.order = append(m.order, job.ID)
	m.mu.Unlock()

	if err := m.persist(job); err != nil {
		m.mu.Lock()
		delete(m.jobs, job.ID)
		m.removeOrderLocked(job.ID)
		m.mu.Unlock()
		return Job{}, err
	}
	m.notify()
	m.wg.Add(1)
	go m.run(root, job.ID)
	return job.clone(), nil
}

func (m *Manager) removeOrderLocked(id string) {
	filtered := m.order[:0]
	for _, existing := range m.order {
		if existing != id {
			filtered = append(filtered, existing)
		}
	}
	m.order = filtered
}

func sameRoot(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// Cancel 停止一个排队中或正在运行的任务。
func (m *Manager) Cancel(id string) (Job, error) {
	m.mu.Lock()
	job := m.jobs[id]
	if job == nil {
		m.mu.Unlock()
		return Job{}, apperr.New("JOB_NOT_FOUND", "任务不存在").WithDetail(id)
	}
	cancel := m.cancels[id]
	state := job.State
	m.mu.Unlock()
	if state != JobQueued && state != JobRunning {
		return job.clone(), nil
	}
	if cancel != nil {
		cancel()
	}
	return m.update(id, func(job *Job) {
		if job.State == JobQueued || job.State == JobRunning {
			job.State = JobCanceled
			job.Stage = "已取消"
			job.Progress = 0
			job.BaseImage = ""
			job.Mask = ""
			job.ReferenceImage = ""
		}
	})
}

// Delete 移除已完成、失败或已取消的任务，连同它持久化的
// JSON 与生成的图片。活动任务必须先取消：删除正在运行的任务
// 可能与服务方向该目录写入新文件发生竞态。
func (m *Manager) Delete(id string) error {
	if !project.ValidID(id) {
		return apperr.New("INVALID_PATH", "任务路径不合法")
	}
	m.mu.Lock()
	job := m.jobs[id]
	if job == nil {
		m.mu.Unlock()
		return apperr.New("JOB_NOT_FOUND", "任务不存在").WithDetail(id)
	}
	if job.State == JobQueued || job.State == JobRunning {
		m.mu.Unlock()
		return apperr.New("JOB_ACTIVE", "任务进行中，请先取消再删除")
	}
	root := m.root
	// 先立墓碑，以免仍在收尾的取消操作在目录被移除之后
	// 又重写任务文件。
	m.deleted[id] = true
	delete(m.jobs, id)
	m.removeOrderLocked(id)
	delete(m.cancels, id)
	m.mu.Unlock()

	if root != "" {
		// 与持久化写入串行化：立墓碑前一刻抓取的快照必须
		// 在文件消失之前落盘，绝不能在之后。
		m.persistMu.Lock()
		file := filepath.Join(jobsDir(root), id+".json")
		removeErr := os.Remove(file)
		if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			m.persistMu.Unlock()
			return apperr.Wrap("IO", "无法删除任务文件", removeErr)
		}
		m.persistMu.Unlock()
		// 卡片消失后 webview 可能仍会短暂保持结果图片打开；
		// 文件被锁定绝不能导致删除失败。
		m.purgeGenerated(generatedDir(root, id))
	}
	m.notify()
	return nil
}

// removeAllDir 是包级变量，以便测试模拟文件被锁定的情况。
var removeAllDir = os.RemoveAll

var purgeRetryDelay = 250 * time.Millisecond

const purgeRetries = 120 // ~30s 的重试次数

// purgeGenerated 移除某个任务目录，当结果文件被短暂锁定时在
// 后台重试（Windows 在 webview 仍展示该文件时会持有句柄）。
// 项目重新打开时会再次清理残留。
func (m *Manager) purgeGenerated(dir string) {
	if err := removeAllDir(dir); err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	go func() {
		for attempt := 0; attempt < purgeRetries; attempt++ {
			time.Sleep(purgeRetryDelay)
			if err := removeAllDir(dir); err == nil || errors.Is(err, os.ErrNotExist) {
				return
			}
		}
	}()
}

// Close 取消所有任务；以此方式中断的任务仍可手动重新提交。
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	cancels := make([]context.CancelFunc, 0, len(m.cancels))
	for _, cancel := range m.cancels {
		cancels = append(cancels, cancel)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	m.wg.Wait()
}

// Detach 停止所有任务并忘记当前项目，以便打开另一个项目。
func (m *Manager) Detach() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.cancels))
	for _, cancel := range m.cancels {
		cancels = append(cancels, cancel)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	m.wg.Wait()
	m.mu.Lock()
	m.jobs = map[string]*Job{}
	m.order = nil
	m.cancels = map[string]context.CancelFunc{}
	m.deleted = map[string]bool{}
	m.root = ""
	m.lastEmit = time.Time{}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) run(root, id string) {
	defer m.wg.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	m.mu.Lock()
	if m.jobs[id] == nil || m.jobs[id].State != JobQueued {
		m.mu.Unlock()
		return
	}
	m.cancels[id] = cancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.cancels, id)
		m.mu.Unlock()
	}()

	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-ctx.Done():
		m.fail(id, ctx.Err())
		return
	}

	m.mu.Lock()
	job := m.jobs[id]
	if job == nil || job.State == JobCanceled {
		m.mu.Unlock()
		return
	}
	job.State = JobRunning
	job.Stage = "连接生成服务"
	job.Progress = 3
	providerID := job.Provider
	req := JobRequest{
		Provider:          job.Provider,
		Prompt:            job.Prompt,
		NegativePrompt:    job.NegativePrompt,
		PromptsPrepared:   job.PromptsPrepared,
		Width:             job.Width,
		Height:            job.Height,
		Count:             job.Count,
		Seed:              job.Seed,
		AssetType:         job.AssetType,
		Name:              job.Name,
		MapID:             job.MapID,
		MapPurpose:        job.MapPurpose,
		MapTop:            job.MapTop,
		MapRight:          job.MapRight,
		MapBottom:         job.MapBottom,
		MapLeft:           job.MapLeft,
		StitchWorkspaceID: job.StitchWorkspaceID,
		StitchBlockID:     job.StitchBlockID,
		StitchRevision:    job.StitchRevision,
		Mode:              job.Mode,
		TargetAssetID:     job.TargetAssetID,
		BaseImage:         job.BaseImage,
		Mask:              job.Mask,
		ReferenceImage:    job.ReferenceImage,
		ReferenceWeight:   job.ReferenceWeight,
	}
	m.mu.Unlock()
	m.persistCurrent(id)
	m.notify()

	// seed 0 表示“随机”：ComfyUI 会把 0 当成固定种子，这里换成本次
	// 真实的随机种子，并写回任务，便于复现同一张图。
	if req.Seed == 0 {
		seed := time.Now().UnixNano() & 0x7fffffff
		req.Seed = seed
		_, _ = m.update(id, func(current *Job) { current.Seed = seed })
	}

	settings := m.settings()
	if providerID == ProviderComfyUI {
		plan, planErr := m.planComfy(ctx, req)
		if planErr != nil {
			m.fail(id, planErr)
			return
		}
		settings.Comfy = plan.cfg
		// 切换引擎前先卸载上一类模型，避免两套模型同时驻留。
		FreeComfyMemory(ctx, settings.Comfy)
		if plan.model != "" {
			_, _ = m.update(id, func(current *Job) { current.Model = plan.model })
		}
	}
	provider, err := m.providerFn(settings, providerID)
	if err != nil {
		m.fail(id, err)
		return
	}
	images, err := provider.Generate(ctx, req, func(percent int, stage string) {
		m.progress(id, percent, stage)
	})
	if err != nil {
		m.fail(id, err)
		return
	}

	m.mu.Lock()
	gone := m.deleted[id] || m.jobs[id] == nil
	m.mu.Unlock()
	if gone {
		return
	}
	saved, saveErr := m.storeImagesContext(ctx, root, id, images, req.Count)
	if saveErr != nil {
		m.fail(id, saveErr)
		return
	}
	published := false
	m.update(id, func(job *Job) {
		// Provider 可能忽略取消；保存期间也可能取消/删除。只有仍属于
		// 当前项目的活动任务可以发布完整配对，不能复活已取消的任务。
		if ctx.Err() != nil || job.State != JobRunning || m.deleted[id] || !sameRoot(m.root, root) {
			return
		}
		published = true
		job.Images = saved
		job.State = JobDone
		job.Progress = 100
		job.Stage = "完成"
		// 原始的原图与蒙版只在运行期间需要；保持任务文件小体积。
		job.BaseImage = ""
		job.Mask = ""
		job.ReferenceImage = ""
	})
	if !published {
		// 只删本次成功写入的文件，不移除整个目录或别的结果。
		for _, item := range saved {
			_ = os.Remove(filepath.Join(generatedDir(root, id), item.File))
			if item.SourceFile != "" {
				_ = os.Remove(filepath.Join(generatedDir(root, id), item.SourceFile))
			}
		}
		if ctx.Err() != nil {
			m.fail(id, ctx.Err())
		}
	}
}

func (m *Manager) fail(id string, err error) {
	if err == nil {
		err = apperr.New("PROVIDER_ERROR", "生成失败")
	}
	m.update(id, func(job *Job) {
		if job.State == JobCanceled {
			return
		}
		switch {
		case errors.Is(err, context.Canceled):
			job.State = JobCanceled
			job.Stage = "已取消"
		case errors.Is(err, context.DeadlineExceeded):
			job.State = JobFailed
			job.Stage = "超时"
			job.Error = "生成超时，请重试或检查生成服务"
		default:
			job.State = JobFailed
			job.Stage = "失败"
			var appErr *apperr.Error
			if errors.As(err, &appErr) {
				job.Error = appErr.Message
				if appErr.Detail != "" {
					job.Error += "\n" + appErr.Detail
				}
			} else {
				job.Error = err.Error()
			}
		}
		job.Progress = 0
		job.BaseImage = ""
		job.Mask = ""
		job.ReferenceImage = ""
	})
}

// MarkAdopted 记录哪一个素材现在持有某个生成结果。任务文件
// 在重启后仍保留该关联，因此同一张图不会被采纳两次。
func (m *Manager) MarkAdopted(id string, index int, assetID string) (Job, error) {
	if assetID == "" {
		return Job{}, apperr.New("INVALID_ASSET", "素材 ID 为空")
	}
	return m.update(id, func(job *Job) {
		if index < 0 || index >= len(job.Images) {
			return
		}
		job.Images[index].AdoptedAssetID = assetID
	})
}

func (m *Manager) progress(id string, percent int, stage string) {
	m.update(id, func(job *Job) {
		if job.State != JobRunning {
			return
		}
		if percent < 0 {
			percent = 0
		}
		if percent > 99 {
			percent = 99
		}
		job.Progress = percent
		if stage != "" {
			job.Stage = stage
		}
	})
}

func (m *Manager) update(id string, mutate func(*Job)) (Job, error) {
	m.mu.Lock()
	job := m.jobs[id]
	if job == nil {
		m.mu.Unlock()
		return Job{}, apperr.New("JOB_NOT_FOUND", "任务不存在").WithDetail(id)
	}
	mutate(job)
	job.UpdatedAt = time.Now().UTC()
	running := job.State == JobRunning
	m.mu.Unlock()
	// 在状态变化时持久化；进度更新做节流。
	if !running {
		_ = m.persistCurrent(id)
		m.notify()
	} else {
		m.mu.Lock()
		due := time.Since(m.lastEmit) > 400*time.Millisecond
		m.mu.Unlock()
		if due {
			m.notify()
		}
	}
	return m.copyJob(id), nil
}

func (m *Manager) copyJob(id string) Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	job := m.jobs[id]
	if job == nil {
		return Job{}
	}
	return job.clone()
}

func (m *Manager) persistCurrent(id string) error {
	m.mu.Lock()
	job := m.jobs[id]
	if job == nil || m.root == "" || m.deleted[id] {
		m.mu.Unlock()
		return nil
	}
	snapshot := job.clone()
	root := m.root
	m.mu.Unlock()
	return m.persist(&snapshot, root)
}

func (m *Manager) persist(job *Job, root ...string) error {
	base := m.root
	if len(root) > 0 {
		base = root[0]
	}
	if base == "" {
		return nil
	}
	m.persistMu.Lock()
	defer m.persistMu.Unlock()
	if err := os.MkdirAll(jobsDir(base), 0o755); err != nil {
		return apperr.Wrap("IO", "无法创建任务目录", err)
	}
	return fsutil.WriteJSONAtomic(filepath.Join(jobsDir(base), job.ID+".json"), job, 0o644)
}

// 原图先校验头部预算再完整解码；绝不重新编码，保留 PNG 附加信息。
const (
	maxSourceBytes  = 32 << 20
	maxSourceSide   = 8192
	maxSourcePixels = 16 << 20
)

func validateGeneratedSource(data []byte) (int, int, error) {
	if len(data) == 0 || len(data) > maxSourceBytes {
		return 0, 0, apperr.New("PROVIDER_ERROR", "生成原图为空或文件过大")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, apperr.Wrap("PROVIDER_ERROR", "生成原图不是有效的 PNG", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSourceSide || cfg.Height > maxSourceSide || int64(cfg.Width)*int64(cfg.Height) > maxSourcePixels {
		return 0, 0, apperr.New("PROVIDER_ERROR", "生成原图尺寸超出限制")
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return 0, 0, apperr.Wrap("PROVIDER_ERROR", "生成原图无法解码", err)
	}
	return cfg.Width, cfg.Height, nil
}

func (m *Manager) storeImages(root, id string, images []GeneratedImage, count int) ([]JobImage, error) {
	return m.storeImagesContext(context.Background(), root, id, images, count)
}

func (m *Manager) storeImagesContext(ctx context.Context, root, id string, images []GeneratedImage, count int) (_ []JobImage, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := generatedDir(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, apperr.Wrap("IO", "无法创建生成结果目录", err)
	}
	// 成功结果只在所有图片写完后发布；失败只回滚本次实际创建的文件。
	// O_EXCL 防止覆盖/清理此前已有的同名文件。
	created := []string{}
	defer func() {
		if err != nil {
			for _, file := range created {
				_ = os.Remove(file)
			}
		}
	}()
	write := func(name string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		file := filepath.Join(dir, name)
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return apperr.Wrap("IO", "无法创建生成结果", err)
		}
		created = append(created, file)
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return apperr.Wrap("IO", "无法写入生成结果", writeErr)
		}
		if closeErr != nil {
			return apperr.Wrap("IO", "无法关闭生成结果", closeErr)
		}
		return ctx.Err()
	}
	saved := make([]JobImage, 0, len(images))
	for index, item := range images {
		if len(saved) >= count {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		paired := item.SourceData != nil || item.SourceNode != ""
		meta := JobImage{Index: len(saved), File: fmt.Sprintf("%03d.png", index)}
		if paired {
			width, height, err := validateGeneratedSource(item.SourceData)
			if err != nil {
				return nil, err
			}
			meta.SourceFile = fmt.Sprintf("%03d.source.png", index)
			meta.SourceWidth, meta.SourceHeight = width, height
			meta.SourceHash = fmt.Sprintf("%x", sha256.Sum256(item.SourceData))
			meta.SourceNode = item.SourceNode
		}
		src, _, err := image.Decode(bytes.NewReader(item.Data))
		if err != nil {
			if paired {
				return nil, apperr.Wrap("PROVIDER_ERROR", "生成成品无法解码", err)
			}
			continue // 旧的单输出后端仍跳过不可识别图片。
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, src); err != nil {
			if paired {
				return nil, apperr.Wrap("PROVIDER_ERROR", "生成成品无法编码", err)
			}
			continue
		}
		if err := write(meta.File, buf.Bytes()); err != nil {
			return nil, err
		}
		if paired {
			if err := write(meta.SourceFile, item.SourceData); err != nil {
				return nil, err
			}
		}
		bounds := src.Bounds()
		meta.Width, meta.Height = bounds.Dx(), bounds.Dy()
		saved = append(saved, meta)
	}
	if len(saved) == 0 {
		return nil, apperr.New("PROVIDER_ERROR", "生成结果不是可识别的图片")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return saved, nil
}

// GeneratedFile 把已保存的某张任务图片解析为绝对路径，拒绝
// 任务目录之外的任何内容。
func GeneratedFile(root, jobID, name string) (string, error) {
	if !project.ValidID(jobID) {
		return "", apperr.New("INVALID_PATH", "任务路径不合法")
	}
	clean := filepath.Base(filepath.FromSlash(name))
	if clean != name || !strings.HasSuffix(strings.ToLower(clean), ".png") {
		return "", apperr.New("INVALID_PATH", "结果文件名不合法")
	}
	dir := generatedDir(root, jobID)
	abs := filepath.Join(dir, clean)
	if !fsutil.Within(dir, abs) {
		return "", apperr.New("INVALID_PATH", "结果文件路径不合法")
	}
	if _, err := os.Stat(abs); err != nil {
		return "", apperr.New("JOB_IMAGE_MISSING", "生成结果文件不存在")
	}
	return abs, nil
}
