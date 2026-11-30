package main

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pixelbench/internal/apperr"
	assetlib "pixelbench/internal/assets"
	"pixelbench/internal/editorprefs"
	mapexport "pixelbench/internal/export"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/generate"
	"pixelbench/internal/imageproc"
	"pixelbench/internal/logging"
	"pixelbench/internal/platform"
	"pixelbench/internal/project"
	"pixelbench/internal/update"
)

// Version 在构建时通过 -ldflags 覆盖。
var Version = "0.1.0"

// AppInfo 在 UI 和设置页面中展示。
type AppInfo struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Platform string `json:"platform"`
	LogPath  string `json:"logPath"`
	Mode     string `json:"mode"`
}

// Bootstrap 是前端所需的单一启动载荷。
type Bootstrap struct {
	Info    AppInfo                 `json:"info"`
	Recent  []project.RecentProject `json:"recent"`
	Session *project.Session        `json:"session"`
}

// App 是绑定到 Wails 的应用服务。
type App struct {
	ctx        context.Context
	mu         sync.RWMutex
	store      *project.Store
	assetToken string
	gen        *generate.Manager
	promptMu   sync.Mutex
	prompts    *generate.PromptPreparer
}

// NewApp 创建应用服务。
func NewApp() *App {
	app := &App{assetToken: randomToken(), prompts: generate.NewPromptPreparer()}
	app.gen = generate.NewManager(
		generate.LoadSettings,
		app.generatedURL,
		app.emitJobs,
	)
	return app
}

// emitJobs 把队列推送到生成界面。
func (a *App) emitJobs(jobs []generate.Job) {
	if a.ctx == nil {
		return
	}
	if jobs == nil {
		jobs = []generate.Job{}
	}
	wailsruntime.EventsEmit(a.ctx, "ai:jobs", jobs)
}

// generatedURL 构建单个任务图片的 token 保护 URL。
func (a *App) generatedURL(jobID, file string) string {
	store := a.currentStore()
	if store == nil {
		return ""
	}
	abs, err := generate.GeneratedFile(store.Root(), jobID, file)
	if err != nil {
		return ""
	}
	info, statErr := os.Stat(abs)
	if statErr != nil {
		return ""
	}
	return fmt.Sprintf("/pb-gen/%s/%s/%s?v=%d",
		a.assetToken, url.PathEscape(jobID), url.PathEscape(file), info.ModTime().Unix())
}

func randomToken() string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buf)
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if _, err := logging.Init(); err != nil {
		slog.Error("cannot initialise logging", "error", err)
	}
	slog.Info("Indie Studio started", "version", Version, "platform", runtime.GOOS)
}

func (a *App) shutdown(ctx context.Context) {
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	if a.prompts != nil {
		a.prompts.Clear()
	}
	a.mu.Lock()
	store := a.store
	a.store = nil
	a.mu.Unlock()
	if a.gen != nil {
		a.gen.Close()
	}
	if store != nil {
		_ = store.Close()
	}
	logging.Close()
}

func (a *App) currentStore() *project.Store {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.store
}

func (a *App) replaceStore(next *project.Store) {
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	if a.prompts != nil {
		a.prompts.Clear()
	}
	a.mu.Lock()
	previous := a.store
	a.store = next
	a.mu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
}

// GetBootstrap 返回应用信息、最近项目以及当前会话。
func (a *App) GetBootstrap() (out Bootstrap, err error) {
	defer logging.Catch("GetBootstrap", &err)
	out.Info = AppInfo{
		Name:     "Indie Studio",
		Version:  Version,
		Platform: runtime.GOOS,
		LogPath:  logging.Dir(),
		Mode:     "desktop",
	}
	out.Recent = project.LoadRecent()
	if out.Recent == nil {
		out.Recent = []project.RecentProject{}
	}
	if store := a.currentStore(); store != nil {
		session := store.Session()
		out.Session = &session
	}
	return out, nil
}

// GetVersion 返回应用版本。
func (a *App) GetVersion() string { return Version }

// CreateProject 创建并打开一个项目。
func (a *App) CreateProject(opts project.CreateOptions) (session project.Session, err error) {
	defer logging.Catch("CreateProject", &err)
	store, err := project.Create(opts)
	if err != nil {
		return project.Session{}, err
	}
	a.replaceStore(store)
	a.gen.Restore(store.Root())
	return store.Session(), nil
}

// OpenProject 打开已有项目文件夹（或 project.json）。
func (a *App) OpenProject(projectPath string, force bool) (session project.Session, err error) {
	defer logging.Catch("OpenProject", &err)
	store, err := project.Open(projectPath, force)
	if err != nil {
		return project.Session{}, err
	}
	a.replaceStore(store)
	a.gen.Restore(store.Root())
	return store.Session(), nil
}

// CloseProject 释放当前项目。
func (a *App) CloseProject() (err error) {
	defer logging.Catch("CloseProject", &err)
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	if a.prompts != nil {
		a.prompts.Clear()
	}
	a.mu.Lock()
	store := a.store
	a.store = nil
	a.mu.Unlock()
	if a.gen != nil {
		a.gen.Detach()
	}
	if store != nil {
		return store.Close()
	}
	return nil
}

// GetSession 返回当前会话，没有则返回 null。
func (a *App) GetSession() (session *project.Session, err error) {
	defer logging.Catch("GetSession", &err)
	store := a.currentStore()
	if store == nil {
		return nil, nil
	}
	current := store.Session()
	return &current, nil
}

// SaveProject 写入项目清单。
func (a *App) SaveProject(p project.Project) (session project.Session, err error) {
	defer logging.Catch("SaveProject", &err)
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	store := a.currentStore()
	if store == nil {
		return project.Session{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	session, err = store.SaveProject(p)
	if err == nil && a.prompts != nil {
		a.prompts.Invalidate(generate.NewPromptSnapshot(store.Root(), session.Project.Settings, generate.LoadSettings()))
	}
	return session, err
}

// ListQuests 返回当前项目中的所有任务。
func (a *App) ListQuests() (quests []project.Quest, err error) {
	defer logging.Catch("ListQuests", &err)
	store := a.currentStore()
	if store == nil {
		return []project.Quest{}, nil
	}
	return store.ListQuests()
}

// SaveQuest 写入单个任务。
func (a *App) SaveQuest(quest project.Quest) (saved project.Quest, err error) {
	defer logging.Catch("SaveQuest", &err)
	store := a.currentStore()
	if store == nil {
		return project.Quest{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.SaveQuest(quest)
}

// DeleteQuest 把任务移入项目回收站。
func (a *App) DeleteQuest(id string) (err error) {
	defer logging.Catch("DeleteQuest", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.DeleteQuest(id)
}

// ListEntities 返回当前项目中的所有设定条目。
func (a *App) ListEntities() (entities []project.Entity, err error) {
	defer logging.Catch("ListEntities", &err)
	store := a.currentStore()
	if store == nil {
		return []project.Entity{}, nil
	}
	return store.ListEntities()
}

// SaveEntity 写入单条设定条目。
func (a *App) SaveEntity(entity project.Entity) (saved project.Entity, err error) {
	defer logging.Catch("SaveEntity", &err)
	store := a.currentStore()
	if store == nil {
		return project.Entity{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.SaveEntity(entity)
}

// DeleteEntity 把单条设定条目移入项目回收站。
func (a *App) DeleteEntity(id string) (err error) {
	defer logging.Catch("DeleteEntity", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.DeleteEntity(id)
}

// ListTables 返回当前项目中的所有游戏数据表。
func (a *App) ListTables() (tables []project.DataTable, err error) {
	defer logging.Catch("ListTables", &err)
	store := a.currentStore()
	if store == nil {
		return []project.DataTable{}, nil
	}
	return store.ListTables()
}

// SaveTable 写入单个游戏数据表。
func (a *App) SaveTable(table project.DataTable) (saved project.DataTable, err error) {
	defer logging.Catch("SaveTable", &err)
	store := a.currentStore()
	if store == nil {
		return project.DataTable{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.SaveTable(table)
}

// DeleteTable 把单个游戏数据表移入项目回收站。
func (a *App) DeleteTable(id string) (err error) {
	defer logging.Catch("DeleteTable", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.DeleteTable(id)
}

// ExportTable 把 JSON 和 CSV 写入 exports/tables/<key>/ 下。
func (a *App) ExportTable(id string) (result mapexport.TableExportResult, err error) {
	defer logging.Catch("ExportTable", &err)
	store := a.currentStore()
	if store == nil {
		return mapexport.TableExportResult{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return mapexport.ExportTable(store, id)
}

// ListAssets 返回当前项目中的所有素材。
func (a *App) ListAssets() (assets []project.Asset, err error) {
	defer logging.Catch("ListAssets", &err)
	store := a.currentStore()
	if store == nil {
		return []project.Asset{}, nil
	}
	return store.ListAssets()
}

// SaveAsset 写入单个素材清单。
func (a *App) SaveAsset(asset project.Asset) (saved project.Asset, err error) {
	defer logging.Catch("SaveAsset", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.SaveAsset(asset)
}

// DeleteAsset 把素材目录移入项目回收站。
func (a *App) DeleteAsset(id string) (err error) {
	defer logging.Catch("DeleteAsset", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.DeleteAsset(id)
}

// ImportOptions 指定批量导入的文件和默认类型。
type ImportOptions struct {
	Paths []string `json:"paths"`
	Type  string   `json:"type"`
}

// ImportAssets 把图片文件复制进项目，并按哈希去重。
func (a *App) ImportAssets(opts ImportOptions) (summary assetlib.Summary, err error) {
	defer logging.Catch("ImportAssets", &err)
	store := a.currentStore()
	if store == nil {
		return assetlib.Summary{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.Import(store, opts.Paths, opts.Type)
}

// CreateBlankAsset 创建一张可供编辑器绘制的空白草稿素材。
func (a *App) CreateBlankAsset(input assetlib.BlankAssetInput) (asset project.Asset, err error) {
	defer logging.Catch("CreateBlankAsset", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.CreateBlank(store, input)
}

// ListPalettes 返回当前项目中的所有色板。
func (a *App) ListPalettes() (palettes []project.Palette, err error) {
	defer logging.Catch("ListPalettes", &err)
	store := a.currentStore()
	if store == nil {
		return []project.Palette{}, nil
	}
	return store.ListPalettes()
}

// SavePalette 写入单个色板。
func (a *App) SavePalette(palette project.Palette) (saved project.Palette, err error) {
	defer logging.Catch("SavePalette", &err)
	store := a.currentStore()
	if store == nil {
		return project.Palette{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.SavePalette(palette)
}

// DeletePalette 把未使用且非默认的色板移入回收站。
func (a *App) DeletePalette(id string) (err error) {
	defer logging.Catch("DeletePalette", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.DeletePalette(id)
}

// ListMaps 返回地图界面所需的地图摘要。
func (a *App) ListMaps() (maps []project.MapSummary, err error) {
	defer logging.Catch("ListMaps", &err)
	store := a.currentStore()
	if store == nil {
		return []project.MapSummary{}, nil
	}
	return store.ListMaps()
}

// LoadMap 返回单个完整地图文档。
func (a *App) LoadMap(id string) (m project.GameMap, err error) {
	defer logging.Catch("LoadMap", &err)
	store := a.currentStore()
	if store == nil {
		return project.GameMap{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.LoadMap(id)
}

// SaveMap 原子写入单个地图文档。
func (a *App) SaveMap(m project.GameMap) (saved project.GameMap, err error) {
	defer logging.Catch("SaveMap", &err)
	store := a.currentStore()
	if store == nil {
		return project.GameMap{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.SaveMap(m)
}

// DeleteMap 把地图移入项目回收站。
func (a *App) DeleteMap(id string) (err error) {
	defer logging.Catch("DeleteMap", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return store.DeleteMap(id)
}

// ExportMap 把 Tiled、Godot 或两者格式写入 exports/maps/<name>/ 下。
func (a *App) ExportMap(id, format string) (result mapexport.MapExportResult, err error) {
	defer logging.Catch("ExportMap", &err)
	store := a.currentStore()
	if store == nil {
		return mapexport.MapExportResult{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return mapexport.ExportMap(store, id, format)
}

// PickDirectory 打开系统原生的文件夹选择器。
func (a *App) PickDirectory(title string) (dir string, err error) {
	defer logging.Catch("PickDirectory", &err)
	if a.ctx == nil {
		return "", apperr.New("NOT_READY", "窗口尚未就绪")
	}
	if strings.TrimSpace(title) == "" {
		title = "选择文件夹"
	}
	opts := wailsruntime.OpenDialogOptions{Title: title}
	if home, err := os.UserHomeDir(); err == nil {
		opts.DefaultDirectory = home
	}
	dir, err = wailsruntime.OpenDirectoryDialog(a.ctx, opts)
	if err != nil {
		return "", apperr.Wrap("DIALOG", "无法打开文件夹选择器", err)
	}
	return dir, nil
}

// PickProjectFile 打开系统原生的项目选择器。
func (a *App) PickProjectFile() (file string, err error) {
	defer logging.Catch("PickProjectFile", &err)
	if a.ctx == nil {
		return "", apperr.New("NOT_READY", "窗口尚未就绪")
	}
	opts := wailsruntime.OpenDialogOptions{
		Title: "打开 Indie Studio 项目",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Indie Studio 项目 (project.json)", Pattern: "project.json"},
			{DisplayName: "JSON 文件", Pattern: "*.json"},
		},
	}
	if home, err := os.UserHomeDir(); err == nil {
		opts.DefaultDirectory = home
	}
	file, err = wailsruntime.OpenFileDialog(a.ctx, opts)
	if err != nil {
		return "", apperr.Wrap("DIALOG", "无法打开项目选择器", err)
	}
	return file, nil
}

// PickImageFiles 打开系统原生的图片选择器，用于导入素材。
func (a *App) PickImageFiles() (files []string, err error) {
	defer logging.Catch("PickImageFiles", &err)
	if a.ctx == nil {
		return []string{}, apperr.New("NOT_READY", "窗口尚未就绪")
	}
	files, err = wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "导入素材",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "图片 (PNG / JPEG / GIF / WebP / BMP)", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.bmp"},
			{DisplayName: "所有文件", Pattern: "*.*"},
		},
	})
	if err != nil {
		return []string{}, apperr.Wrap("DIALOG", "无法打开图片选择器", err)
	}
	if files == nil {
		return []string{}, nil
	}
	return files, nil
}

// OpenProjectFolder 在资源管理器中显示项目文件夹。
func (a *App) OpenProjectFolder() (err error) {
	defer logging.Catch("OpenProjectFolder", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return platform.OpenPath(store.Root())
}

// OpenLogsFolder 显示日志目录。
func (a *App) OpenLogsFolder() (err error) {
	defer logging.Catch("OpenLogsFolder", &err)
	dir := logging.Dir()
	if dir == "" {
		if _, initErr := logging.Init(); initErr != nil {
			return apperr.Wrap("LOG", "无法初始化日志目录", initErr)
		}
		dir = logging.Dir()
	}
	if dir == "" {
		return apperr.New("LOG", "日志目录不可用")
	}
	return platform.OpenPath(dir)
}

// UpdatePublicKey 仍可在构建时通过 -ldflags 注入。key 为空时
// 回退到内置的发布密钥。两者都没有的构建会拒绝所有清单，
// 而不是信任未签名的更新。
var UpdatePublicKey = ""

//go:embed release/public.b64
var embeddedUpdatePublicKey string

// UpdateRepository 是托管签名清单和安装包的公开仓库。它属于
// 产品的一部分，而不是用户可编辑的设置。
const UpdateRepository = update.Repository

// GetUpdateSettings 返回已持久化的更新器配置。清单 URL 由 update.Check
// 从固定仓库推导而来，绝不来自输入。
func (a *App) GetUpdateSettings() update.Settings {
	settings := update.LoadSettings()
	// 来源由产品固定；只有显式的环境变量覆盖（供测试和本地发布演练使用）
	// 才可能改变它。
	settings.ManifestURL = strings.TrimSpace(os.Getenv("PIXELBENCH_UPDATE_URL"))
	settings.SignatureURL = ""
	return settings
}

// SaveUpdateSettings 持久化更新通道和自动检查开关。清单 URL 与签名 URL
// 由产品固定，不接受来自 UI 的输入。
func (a *App) SaveUpdateSettings(settings update.Settings) (saved update.Settings, err error) {
	defer logging.Catch("SaveUpdateSettings", &err)
	current := update.LoadSettings()
	current.Channel = settings.Channel
	current.AutoCheck = settings.AutoCheck
	// 丢弃旧版本允许用户保存的任何 URL。
	current.ManifestURL = ""
	current.SignatureURL = ""
	return update.SaveSettings(current)
}

// updateKey 解析签名密钥：优先 ldflags/env，其次随源码附带的
// 内置公钥。
func updateKey() string {
	if key := strings.TrimSpace(UpdatePublicKey); key != "" {
		return key
	}
	if env := strings.TrimSpace(os.Getenv("PIXELBENCH_UPDATE_PUBKEY")); env != "" {
		return env
	}
	return strings.TrimSpace(embeddedUpdatePublicKey)
}

// CheckForUpdates 获取并校验所选通道的清单。
func (a *App) CheckForUpdates() (status update.Status, err error) {
	defer logging.Catch("CheckForUpdates", &err)
	settings := a.GetUpdateSettings()
	client := update.New(Version, updateKey(), settings)
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return client.Check(ctx)
}

// DownloadUpdate 下载安装包，校验其 SHA-256 并返回本地路径。
// 安装仍需用户主动操作。
func (a *App) DownloadUpdate(status update.Status) (path string, err error) {
	defer logging.Catch("DownloadUpdate", &err)
	settings := a.GetUpdateSettings()
	client := update.New(Version, updateKey(), settings)
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return client.Download(ctx, status)
}

// AssetSourceInfo 是面向编辑器的单个素材基础图。
type AssetSourceInfo struct {
	File string `json:"file"`
	URL  string `json:"url"`
	Native *AssetNativeSourceInfo `json:"native,omitempty"`
}

type AssetNativeSourceInfo struct {
	assetlib.NativeSourceInfo
	URL string `json:"url"`
}

// GetAssetSource 返回编辑器打开所用的图片：动画素材取首帧，否则取当前
// 版本，再否则取原始源文件，最后取缩略图。返回单个结构体可保持 JS
// 数据形状稳定。
func (a *App) GetAssetSource(assetID string) (info AssetSourceInfo, err error) {
	defer logging.Catch("GetAssetSource", &err)
	store := a.currentStore()
	if store == nil {
		return AssetSourceInfo{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	asset, err := store.GetAsset(assetID)
	if err != nil {
		return AssetSourceInfo{}, err
	}
	build := func(rel string) (AssetSourceInfo, error) {
		sourceURL, urlErr := a.GetAssetURL(assetID, rel)
		if urlErr != nil {
			return AssetSourceInfo{}, urlErr
		}
		info := AssetSourceInfo{File: rel, URL: sourceURL}
		if asset.Animation == nil {
			if native, nativeErr := assetlib.InspectNativeSource(store, assetID); nativeErr == nil && native != nil {
				if nativeURL, urlErr := a.GetAssetURL(assetID, native.File); urlErr == nil {
					info.Native = &AssetNativeSourceInfo{NativeSourceInfo: *native, URL: nativeURL}
				}
			}
		}
		return info, nil
	}
	// 动画素材重新打开时使用其首个衍生帧，而不是精灵表。
	if asset.Animation != nil {
		framesPath := filepath.Join(project.AssetDir(store.Root(), assetID), "frames")
		entries, readErr := os.ReadDir(framesPath)
		if readErr == nil {
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".png") {
					names = append(names, entry.Name())
				}
			}
			sort.Strings(names)
			if len(names) > 0 {
				return build(path.Join("frames", names[0]))
			}
		}
	}
	// 优先使用当前版本：它是素材详情展示的内容，使用 ASCII 路径，
	// 且适用于 source/ 可能为空、或其中存放着独立图层的
	// 分层/生成素材。
	if asset.CurrentVersion != "" {
		rel := path.Join("versions", asset.CurrentVersion, "output.png")
		if _, statErr := os.Stat(filepath.Join(project.AssetDir(store.Root(), assetID), filepath.FromSlash(rel))); statErr == nil {
			return build(rel)
		}
	}
	entries, readErr := os.ReadDir(filepath.Join(project.AssetDir(store.Root(), assetID), "source"))
	if readErr == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			return build(path.Join("source", entry.Name()))
		}
	}
	return build("thumb.png")
}

func decodeDataURL(dataURL string) ([]byte, error) {
	data := strings.TrimSpace(dataURL)
	if strings.HasPrefix(data, "data:") {
		comma := strings.Index(data, ",")
		if comma < 0 {
			return nil, apperr.New("INVALID_VERSION", "图片数据格式不正确")
		}
		data = data[comma+1:]
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, apperr.Wrap("INVALID_VERSION", "无法解析图片数据", err)
	}
	if len(raw) == 0 {
		return nil, apperr.New("INVALID_VERSION", "图片数据为空")
	}
	return raw, nil
}

// SaveAssetVersion 把 PNG data URL 存为素材的下一个不可变版本。
func (a *App) SaveAssetVersion(assetID, dataURL string) (asset project.Asset, err error) {
	defer logging.Catch("SaveAssetVersion", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	raw, decodeErr := decodeDataURL(dataURL)
	if decodeErr != nil {
		return project.Asset{}, decodeErr
	}
	return assetlib.SaveVersion(store, assetID, raw)
}

// SaveAssetSheet 保存精灵表 data URL 及其网格布局。Go 会从中
// 推导出逐帧 PNG、Aseprite/TexturePacker JSON 和缩略图。
func (a *App) SaveAssetSheet(assetID, dataURL string, info assetlib.AnimationInfo) (asset project.Asset, err error) {
	defer logging.Catch("SaveAssetSheet", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	raw, decodeErr := decodeDataURL(dataURL)
	if decodeErr != nil {
		return project.Asset{}, decodeErr
	}
	return assetlib.SaveSheet(store, assetID, raw, info)
}

// maxOutpaintResultDimension 限制扩边预览图的解码尺寸，避免在解码前
// 被超大 PNG 拖垮。结果图按地图像素尺寸渲染，正常远小于该上限。
const maxOutpaintResultDimension = 16384

// copyGameMap 复制地图及嵌套切片，使校验不会改动调用方的地图对象。
func copyGameMap(m project.GameMap) project.GameMap {
	c := m
	c.Tilesets = append([]project.MapTileset(nil), m.Tilesets...)
	c.Layers = append([]project.MapLayer(nil), m.Layers...)
	for i := range c.Layers {
		c.Layers[i].Tiles = append([]project.MapTile(nil), m.Layers[i].Tiles...)
	}
	c.Objects = append([]project.MapObject(nil), m.Objects...)
	return c
}

// GetMapOutpaintVersion 返回源地图内容与当前瓦片集图片字节的 SHA256
// 指纹。生成扩边结果前调用，前端据此在采纳时校验地图与图集是否变化。
// 指纹只依赖内容（不含时间戳），因此同一内容的地图在任何保存后保持稳定。
func (a *App) GetMapOutpaintVersion(source project.GameMap) (version string, err error) {
	defer logging.Catch("GetMapOutpaintVersion", &err)
	store := a.currentStore()
	if store == nil {
		return "", apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.MapOutpaintSourceVersion(store, source)
}

// PreviewMapOutpaint 计算瓦片地图预览与匹配诊断，不写入项目。
func (a *App) PreviewMapOutpaint(source project.GameMap, imageDataURL string, options assetlib.MapOutpaintOptions) (preview assetlib.MapOutpaintPreview, err error) {
	defer logging.Catch("PreviewMapOutpaint", &err)
	store := a.currentStore()
	if store == nil {
		return assetlib.MapOutpaintPreview{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	// 先校验来源地图，避免在无效输入上解码图片。
	check := copyGameMap(source)
	if err := project.ValidateMap(&check); err != nil {
		return assetlib.MapOutpaintPreview{}, err
	}
	raw, err := decodeDataURL(imageDataURL)
	if err != nil {
		return assetlib.MapOutpaintPreview{}, err
	}
	// 先读 PNG 头部并限制尺寸，再做完整解码，避免解码超大图片。
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return assetlib.MapOutpaintPreview{}, apperr.Wrap("INVALID_OUTPAINT", "无法解析扩边预览图", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxOutpaintResultDimension || cfg.Height > maxOutpaintResultDimension {
		return assetlib.MapOutpaintPreview{}, apperr.New("INVALID_OUTPAINT", "扩边预览图尺寸超出限制")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return assetlib.MapOutpaintPreview{}, apperr.Wrap("INVALID_OUTPATCH", "无法解码扩边预览图", err)
	}
	return assetlib.PreviewMapOutpaint(store, source, img, options)
}

// ApplyMapOutpaint 扩展地图，并通过把生成图与地图现有图块集匹配
// 来填充新增的边界格子。
func (a *App) ApplyMapOutpaint(mapID, assetID string, options assetlib.MapOutpaintOptions) (m project.GameMap, err error) {
	defer logging.Catch("ApplyMapOutpaint", &err)
	store := a.currentStore()
	if store == nil {
		return project.GameMap{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.ApplyMapOutpaint(store, mapID, assetID, options)
}

// ApplyMapOutpaintAtVersion 仅在当前地图与图集的内容指纹仍等于生成时
// 记录的 sourceVersion 时写回，防止等待 AI 期间的编辑被旧结果覆盖。
// expectedSourceVersion 是生成前通过 GetMapOutpaintVersion 取得的
// 不透明 SHA256 摘要（不是时间戳）；为空或与当前内容不符时拒绝。
func (a *App) ApplyMapOutpaintAtVersion(mapID, assetID string, options assetlib.MapOutpaintOptions, expectedSourceVersion string) (m project.GameMap, err error) {
	defer logging.Catch("ApplyMapOutpaintAtVersion", &err)
	store := a.currentStore()
	if store == nil {
		return project.GameMap{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.ApplyMapOutpaintAtVersion(store, mapID, assetID, options, expectedSourceVersion)
}

// ApplyMapFromImage 把一张整幅地图 AI 设计转成图块集地图：图片
// 被切成格子，相同格子被打包进图集，地面层则用这些图块
// 绘制而成。
func (a *App) ApplyMapFromImage(mapID, assetID string) (m project.GameMap, err error) {
	defer logging.Catch("ApplyMapFromImage", &err)
	store := a.currentStore()
	if store == nil {
		return project.GameMap{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.ApplyMapFromImage(store, mapID, assetID)
}

// Map stitching composes managed native PNG chunks without matching old tiles.
func (a *App) GetMapStitch(mapID string) (workspace *assetlib.MapStitchWorkspace, err error) {
	defer logging.Catch("GetMapStitch", &err)
	return assetlib.GetMapStitch(a.currentStore(), mapID)
}

func (a *App) CreateMapStitch(source project.GameMap, centerPNG string, split int, overlapX float64, overlapY float64) (workspace assetlib.MapStitchWorkspace, err error) {
	defer logging.Catch("CreateMapStitch", &err)
	return assetlib.CreateMapStitch(a.currentStore(), source, centerPNG, split, overlapX, overlapY)
}

func (a *App) UpdateMapStitch(mapID, workspaceID string, expectedRevision int, update assetlib.MapStitchUpdate) (workspace assetlib.MapStitchWorkspace, err error) {
	defer logging.Catch("UpdateMapStitch", &err)
	return assetlib.UpdateMapStitch(a.currentStore(), mapID, workspaceID, expectedRevision, update)
}

func (a *App) PreviewMapStitch(mapID, workspaceID string, expectedRevision int, candidateBlockID string) (preview assetlib.MapStitchPreview, err error) {
	defer logging.Catch("PreviewMapStitch", &err)
	return assetlib.PreviewMapStitch(a.currentStore(), mapID, workspaceID, expectedRevision, candidateBlockID)
}

func (a *App) GetMapStitchTemplate(mapID, workspaceID string, expectedRevision int, blockID string) (frames assetlib.MapStitchFrames, err error) {
	defer logging.Catch("GetMapStitchTemplate", &err)
	return assetlib.GetMapStitchTemplate(a.currentStore(), mapID, workspaceID, expectedRevision, blockID)
}

func (a *App) ApplyMapStitch(mapID, workspaceID string, expectedRevision int) (m project.GameMap, err error) {
	defer logging.Catch("ApplyMapStitch", &err)
	return assetlib.ApplyMapStitch(a.currentStore(), mapID, workspaceID, expectedRevision)
}

func (a *App) ResetMapStitch(mapID, workspaceID string, expectedRevision int) (err error) {
	defer logging.Catch("ResetMapStitch", &err)
	return assetlib.ResetMapStitch(a.currentStore(), mapID, workspaceID, expectedRevision)
}

// DeleteAssetVersion 把一个旧版本移入项目回收站。
func (a *App) DeleteAssetVersion(assetID, versionID string) (asset project.Asset, err error) {
	defer logging.Catch("DeleteAssetVersion", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.DeleteVersion(store, assetID, versionID)
}

// RestoreAssetVersion 让某个已保存版本重新成为当前版本。恢复的
// 图片会作为新版本追加，因此历史永远不会被改写。
func (a *App) RestoreAssetVersion(assetID, versionID string) (asset project.Asset, err error) {
	defer logging.Catch("RestoreAssetVersion", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.RestoreVersion(store, assetID, versionID)
}

// ExportAsset 把素材的当前版本复制到 exports/<名称>/<版本>/。
// 精灵表还会附带其 Aseprite / TexturePacker JSON 和衍生帧。
func (a *App) ExportAsset(assetID string) (result assetlib.ExportResult, err error) {
	defer logging.Catch("ExportAsset", &err)
	store := a.currentStore()
	if store == nil {
		return assetlib.ExportResult{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.ExportAsset(store, assetID)
}

// OpenTrashFolder 显示项目可恢复的回收站目录。
func (a *App) OpenTrashFolder() (err error) {
	defer logging.Catch("OpenTrashFolder", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	dir := filepath.Join(project.WorkbenchDir(store.Root()), "trash")
	if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
		return apperr.Wrap("IO", "无法创建回收站目录", mkErr)
	}
	return platform.OpenPath(dir)
}

// OpenExportsFolder 在资源管理器中显示项目的导出目录。
func (a *App) OpenExportsFolder() (err error) {
	defer logging.Catch("OpenExportsFolder", &err)
	store := a.currentStore()
	if store == nil {
		return apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	dir := project.ExportsDir(store.Root())
	if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
		return apperr.Wrap("IO", "无法创建导出目录", mkErr)
	}
	return platform.OpenPath(dir)
}

// PostProcessPreview 是像素完美处理链的 A/B 结果。
type PostProcessPreview struct {
	Image  string               `json:"image"`
	Width  int                  `json:"width"`
	Height int                  `json:"height"`
	Colors []string             `json:"colors"`
	Seam   imageproc.SeamReport `json:"seam"`
	// Grid 是重建所用的格网，Stats/SourceStats 分别是结果和
	// 未经改动的输入的评审数字。
	Grid        imageproc.PixelGrid     `json:"grid"`
	Stats       imageproc.PixelStats    `json:"stats"`
	SourceStats imageproc.PixelStats    `json:"sourceStats"`
	Backdrops   imageproc.BackdropCheck `json:"backdrops"`
	// Light 和 Dark 是同一结果叠在两种验收背景上的效果，
	// 这样在精灵交付前就能发现不明显的轮廓问题。
	Light string `json:"light"`
	Dark  string `json:"dark"`
	Source string `json:"source"`
	InputVersion string `json:"inputVersion"`
	SourceHash string `json:"sourceHash"`
}

func pngDataURL(img image.Image) (string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", apperr.Wrap("IO", "无法编码预览图", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// PreviewPostProcess 在素材的当前图像上运行处理链，且不
// 写入任何内容。
func (a *App) PreviewPostProcess(assetID string, opts assetlib.ProcessRequest) (preview PostProcessPreview, err error) {
	defer logging.Catch("PreviewPostProcess", &err)
	store := a.currentStore()
	if store == nil {
		return PostProcessPreview{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	result, input, err := assetlib.ProcessAssetRequest(store, assetID, opts)
	if err != nil {
		return PostProcessPreview{}, err
	}
	encoded, err := pngDataURL(result.Image)
	if err != nil {
		return PostProcessPreview{}, err
	}
	light, err := pngDataURL(imageproc.OnBackdrop(result.Image, imageproc.BackdropLight))
	if err != nil {
		return PostProcessPreview{}, err
	}
	dark, err := pngDataURL(imageproc.OnBackdrop(result.Image, imageproc.BackdropDark))
	if err != nil {
		return PostProcessPreview{}, err
	}
	return PostProcessPreview{
		Image:       encoded,
		Width:       result.Width,
		Height:      result.Height,
		Colors:      result.Colors,
		Seam:        result.Seam,
		Grid:        result.Grid,
		Stats:       result.Stats,
		SourceStats: result.SourceStats,
		Backdrops:   imageproc.CheckBackdrops(result.Image),
		Light:       light,
		Dark:        dark,
		Source: input.Source,
		InputVersion: input.InputVersion,
		SourceHash: input.SourceHash,
	}, nil
}

// InspectAssetQuality 报告素材当前图像的像素评审数字，
// 且不改变任何内容。
func (a *App) InspectAssetQuality(assetID string) (quality assetlib.AssetQuality, err error) {
	defer logging.Catch("InspectAssetQuality", &err)
	store := a.currentStore()
	if store == nil {
		return assetlib.AssetQuality{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return assetlib.InspectAsset(store, assetID)
}

// SavePostProcessedVersion 运行处理链，并将其存为素材的下一
// 个不可变版本。
func (a *App) SavePostProcessedVersion(assetID string, opts assetlib.ProcessRequest) (asset project.Asset, err error) {
	defer logging.Catch("SavePostProcessedVersion", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	saved, _, err := assetlib.SaveProcessedAssetRequest(store, assetID, opts)
	return saved, err
}

// GetAISettings 返回经过脱敏的 AI 提供方设置。
func (a *App) GetAISettings() (settings generate.SettingsView, err error) {
	defer logging.Catch("GetAISettings", &err)
	return generate.View(generate.LoadSettings()), nil
}

// TranslatePrompt 把中文提示词翻成英文：先查本地词典，
// 词典覆盖不足时用文本模型兜底。生成台的手动「翻译提示词」用它。
func (a *App) TranslatePrompt(prompt string, negative string) (result generate.TranslationResult, err error) {
	defer logging.Catch("TranslatePrompt", &err)
	return generate.TranslatePrompt(generate.LoadSettings(), prompt, negative)
}

// PrepareLocalPrompt 冻结当前项目的完整有效原文；本接口不访问网络。
func (a *App) PrepareLocalPrompt(input generate.LocalPromptInput) (result generate.PreparedLocalPrompt, err error) {
	defer logging.Catch("PrepareLocalPrompt", &err)
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	snapshot, err := a.localPromptSnapshot()
	if err != nil {
		return result, err
	}
	if a.prompts == nil {
		a.prompts = generate.NewPromptPreparer()
	}
	return a.prompts.Prepare(input, snapshot)
}

// localPromptSnapshot 不获取 promptMu，避免与缓存 Clear 的锁顺序相反。
func (a *App) localPromptSnapshot() (generate.PromptSnapshot, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.store == nil {
		return generate.PromptSnapshot{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	return generate.NewPromptSnapshot(a.store.Root(), a.store.Session().Project.Settings, generate.LoadSettings()), nil
}

// TranslatePreparedPrompt 只能在本次文字发送确认后调用，取消可中断 HTTP 等待。
func (a *App) TranslatePreparedPrompt(preparedId string) (result generate.PreparedLocalPrompt, err error) {
	defer logging.Catch("TranslatePreparedPrompt", &err)
	a.promptMu.Lock()
	preparer := a.prompts
	a.promptMu.Unlock()
	if preparer == nil {
		return result, apperr.New("PREPARED_PROMPT_NOT_FOUND", "准备记录不存在，请重新准备")
	}
	return preparer.Translate(preparedId, a.localPromptSnapshot)
}

func (a *App) CancelPreparedPrompt(preparedId string) (err error) {
	defer logging.Catch("CancelPreparedPrompt", &err)
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	if a.prompts == nil {
		return apperr.New("PREPARED_PROMPT_NOT_FOUND", "准备记录不存在或已取消")
	}
	return a.prompts.Cancel(preparedId)
}

// DetectComfyUI 探测本机正在运行的 ComfyUI：先试用户填写的地址，
// 再试常见端口。找不到时返回空结果而不是错误，界面据此提示如何启动。
func (a *App) DetectComfyUI(preferred string) (result generate.ComfyDetection, err error) {
	defer logging.Catch("DetectComfyUI", &err)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return generate.DetectComfyUI(ctx, preferred), nil
}

// PreviewAIJobModel 解析本次任务实际会用到的模型名，但不会提交任务。
// 它和队列里的引擎路由、模型选择走同一条链路，供生成台的确认弹窗
// 显示「这次到底用哪个模型」。
func (a *App) PreviewAIJobModel(req generate.JobRequest) (model string, err error) {
	defer logging.Catch("PreviewAIJobModel", &err)
	settings := generate.LoadSettings()
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = settings.DefaultProvider
	}
	if provider == generate.ProviderOpenAI {
		// 局部重绘或「generate 且带参考图」都走 /images/edits：
		// 优先展示编辑模型，未单独配置时回退到常规图像模型。
		if req.Mode == generate.JobModeInpaint || strings.TrimSpace(req.ReferenceImage) != "" {
			if editModel := strings.TrimSpace(settings.OpenAI.EditModel); editModel != "" {
				return editModel, nil
			}
		}
		if name := strings.TrimSpace(settings.OpenAI.Model); name != "" {
			return name, nil
		}
		return "OpenAI 兼容模型", nil
	}
	if a.gen == nil {
		return "", apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return a.gen.PreviewModel(ctx, req)
}

// comfySetupRun 跟踪一键安装任务，避免并发下载。
var comfySetupRun struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

// GetComfySetupStatus 返回本地 ComfyUI 的安装、运行时与 GPU 加速状态。
func (a *App) GetComfySetupStatus(installPath string) (status generate.ComfySetupStatus, err error) {
	defer logging.Catch("GetComfySetupStatus", &err)
	settings := generate.LoadSettings()
	cfg := settings.Comfy
	if strings.TrimSpace(installPath) != "" {
		cfg.InstallPath = installPath
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return generate.ComfySetupStatusFor(ctx, cfg), nil
}

// InstallComfyDependencies 在后台安装节点扩展与模型，通过
// comfy:setup 事件报告进度；立即返回，不阻塞界面。
func (a *App) InstallComfyDependencies(installPath string) (err error) {
	defer logging.Catch("InstallComfyDependencies", &err)
	comfySetupRun.mu.Lock()
	if comfySetupRun.cancel != nil {
		comfySetupRun.mu.Unlock()
		return apperr.New("COMFY_SETUP_BUSY", "已有安装任务在进行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	comfySetupRun.cancel = cancel
	comfySetupRun.mu.Unlock()

	settings := generate.LoadSettings()
	cfg := settings.Comfy
	if strings.TrimSpace(installPath) != "" {
		cfg.InstallPath = installPath
	}
	appCtx := a.ctx
	go func() {
		defer func() {
			comfySetupRun.mu.Lock()
			comfySetupRun.cancel = nil
			comfySetupRun.mu.Unlock()
		}()
		err := generate.InstallComfyDependencies(ctx, cfg, func(progress generate.ComfySetupProgress) {
			if appCtx != nil {
				wailsruntime.EventsEmit(appCtx, "comfy:setup", progress)
			}
		})
		if err != nil {
			if appCtx != nil {
				message := err.Error()
				var appErr *apperr.Error
				if errors.As(err, &appErr) {
					message = appErr.Message
					if appErr.Detail != "" {
						message += "\n" + appErr.Detail
					}
				}
				wailsruntime.EventsEmit(appCtx, "comfy:setup", generate.ComfySetupProgress{
					Stage: "失败", Done: true, Error: message,
				})
			}
		}
	}()
	return nil
}

// CancelComfyDependencies 取消正在进行的安装/下载。
func (a *App) CancelComfyDependencies() {
	comfySetupRun.mu.Lock()
	cancel := comfySetupRun.cancel
	comfySetupRun.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// CheckGenerationProfile 只检查 ComfyUI 服务是否可达，以及内置模型
// 文件是否已安装；不读取服务器上的模型清单。
func (a *App) CheckGenerationProfile(_ project.GenerationProfile) (result generate.PackCheck, err error) {
	defer logging.Catch("CheckGenerationProfile", &err)
	settings := generate.LoadSettings()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	status := generate.ComfySetupStatusFor(ctx, settings.Comfy)
	if !status.Running {
		return generate.PackCheck{
			OK:      false,
			Message: "没有连接到 ComfyUI",
			Detail:  "先启动 ComfyUI，确认「本地 ComfyUI」里的地址正确，再检测一次。",
		}, nil
	}
	if !status.Ready {
		missing := []string{}
		for _, node := range status.Nodes {
			if !node.Installed {
				missing = append(missing, node.Label+"（节点）")
			}
		}
		for _, file := range status.Files {
			if !file.Installed {
				missing = append(missing, file.Label)
			}
		}
		return generate.PackCheck{
			OK:      false,
			Message: "内置模型或节点未安装完整",
			Detail:  "缺少：" + strings.Join(missing, "、") + "。在「设置 → 本地 ComfyUI」点「一键安装依赖」。",
		}, nil
	}
	return generate.PackCheck{
		OK:      true,
		Message: "ComfyUI 服务正常，内置模型已就绪。",
		Detail:  "使用固定模型：" + generate.FixedSDXLCheckpoint,
	}, nil
}

// GetEditorSettings 返回已持久化的像素编辑器偏好设置。
func (a *App) GetEditorSettings() editorprefs.Settings {
	return editorprefs.Load()
}

// SaveEditorSettings 持久化像素编辑器偏好设置。
func (a *App) SaveEditorSettings(settings editorprefs.Settings) (saved editorprefs.Settings, err error) {
	defer logging.Catch("SaveEditorSettings", &err)
	return editorprefs.Save(settings)
}

// SaveAISettings 写入 AI 表单；API 密钥使用 DPAPI 加密。
func (a *App) SaveAISettings(input generate.SettingsInput) (view generate.SettingsView, err error) {
	defer logging.Catch("SaveAISettings", &err)
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	view, err = generate.SaveSettings(input)
	if err == nil && a.prompts != nil {
		if snapshot, snapshotErr := a.localPromptSnapshot(); snapshotErr == nil {
			a.prompts.Invalidate(snapshot)
		}
	}
	return view, err
}

// TestAIProvider 检查单个提供方，且不消耗一次生成调用。
func (a *App) TestAIProvider(id string) (result generate.TestResult, err error) {
	defer logging.Catch("TestAIProvider", &err)
	provider, err := generate.NewProvider(generate.LoadSettings(), id)
	if err != nil {
		return generate.TestResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return provider.Test(ctx)
}

// GenerateText 通过对话端点起草文案或图像提示词。
// 它每次调用都会读取已保存的设置，因此保存的文本模型会立即生效。
func (a *App) GenerateText(req generate.TextRequest) (result generate.TextResult, err error) {
	defer logging.Catch("GenerateText", &err)
	return generate.GenerateText(generate.LoadSettings(), req)
}

// SubmitAIJob 把 AI 草稿请求加入队列，并返回排队的任务。
func (a *App) SubmitAIJob(req generate.JobRequest) (job generate.Job, err error) {
	defer logging.Catch("SubmitAIJob", &err)
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	store := a.currentStore()
	if store == nil {
		return generate.Job{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	// 内部批准标记不能由任何前端绑定调用置位。
	req.PromptsPrepared = false
	if req.PreparedPromptID != "" {
		if a.prompts == nil {
			return generate.Job{}, apperr.New("PREPARED_PROMPT_NOT_FOUND", "准备记录不存在，请重新准备")
		}
		snapshot := generate.NewPromptSnapshot(store.Root(), store.Session().Project.Settings, generate.LoadSettings())
		req, err = a.prompts.Consume(req.PreparedPromptID, req, snapshot)
		if err != nil {
			return generate.Job{}, err
		}
	} else {
		// 无准备 ID 保持原来的风格与 provider 本机保护路径。
		req = generate.ApplyStyle(req, store.Session().Project.Settings.StyleGuide)
	}
	return a.gen.Submit(store.Root(), req)
}

// CancelAIJob 停止排队中或运行中的任务。
func (a *App) CancelAIJob(id string) (job generate.Job, err error) {
	defer logging.Catch("CancelAIJob", &err)
	return a.gen.Cancel(id)
}

// DeleteAIJob 删除已完成、失败或已取消的任务及其生成图片。
// 已采用的素材保留自己的副本，因此不受影响。
func (a *App) DeleteAIJob(id string) (err error) {
	defer logging.Catch("DeleteAIJob", &err)
	if a.gen == nil {
		return apperr.New("JOB_NOT_FOUND", "任务不存在")
	}
	return a.gen.Delete(id)
}

// ListAIJobs 返回此项目的生成队列。
func (a *App) ListAIJobs() (jobs []generate.Job, err error) {
	defer logging.Catch("ListAIJobs", &err)
	if a.gen == nil {
		return []generate.Job{}, nil
	}
	return a.gen.List(), nil
}

func validAssetType(value string) string {
	switch value {
	case project.AssetSprite, project.AssetBuilding, project.AssetTile, project.AssetProp,
		project.AssetUI, project.AssetFX, project.AssetOther:
		return value
	default:
		return project.AssetSprite
	}
}

// AdoptAIJobImage 把一条生成结果存为草稿素材。
// assetType 为空时沿用生成时记下的类型（来自素材模板）。
func (a *App) AdoptAIJobImage(jobID string, index int, name string, assetType string) (asset project.Asset, err error) {
	defer logging.Catch("AdoptAIJobImage", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	var job *generate.Job
	for _, candidate := range a.gen.List() {
		if candidate.ID == jobID {
			copied := candidate
			job = &copied
			break
		}
	}
	if job == nil {
		return project.Asset{}, apperr.New("JOB_NOT_FOUND", "任务不存在").WithDetail(jobID)
	}
	if job.State != generate.JobDone {
		return project.Asset{}, apperr.New("JOB_NOT_READY", "任务尚未完成，不能采用")
	}
	if index < 0 || index >= len(job.Images) {
		return project.Asset{}, apperr.New("JOB_NOT_READY", "生成结果序号超出范围")
	}
	image := job.Images[index]
	if image.AdoptedAssetID != "" {
		if existing, getErr := store.GetAsset(image.AdoptedAssetID); getErr == nil {
			return existing, nil
		}
	}
	abs, err := generate.GeneratedFile(store.Root(), jobID, image.File)
	if err != nil {
		return project.Asset{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return project.Asset{}, apperr.Wrap("IO", "无法读取生成结果", err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return project.Asset{}, apperr.New("INVALID_GENERATED", "生成结果图片无效")
	}
	native, nativeErr := readAIJobNative(store.Root(), jobID, image)
	if nativeErr != nil { return project.Asset{}, nativeErr }
	label := strings.TrimSpace(name)
	if label == "" {
		label = strings.TrimSpace(job.Name)
	}
	if label == "" {
		label = fmt.Sprintf("AI 素材 %d", index+1)
	}
	chosenType := validAssetType(job.AssetType)
	if trimmed := strings.TrimSpace(assetType); trimmed != "" {
		chosenType = validAssetType(trimmed)
	}
	created, err := assetlib.CreateGeneratedAsset(store, assetlib.GeneratedInput{
		Name:      label,
		Type:      chosenType,
		PaletteID: store.Session().Project.Settings.DefaultPaletteID,
		Width:     config.Width,
		Height:    config.Height,
		Pivot:     project.Point{X: config.Width / 2, Y: config.Height - 1},
		PNG:       data,
		NativePNG: native,
		NativeOrigin: assetlib.NativeOrigin{JobID: job.ID, Index: index, Node: image.SourceNode},
		Generator: "ai-" + job.Provider,
		Provider:  job.Provider,
		Seed:      job.Seed,
		Options: map[string]any{
			"jobId":          job.ID,
			"prompt":         job.Prompt,
			"negativePrompt": job.NegativePrompt,
			"width":          job.Width,
			"height":         job.Height,
			"index":          index,
		},
		Collision: assetlib.AnimationRect{X: 0, Y: 0, W: config.Width, H: config.Height},
	})
	if err != nil {
		return project.Asset{}, err
	}
	_, _ = a.gen.MarkAdopted(job.ID, index, created.ID)
	return created, nil
}

// AISheetRequest 把一张 AI 图片采用为清理过的朝向或特效精灵表。
type AISheetRequest struct {
	JobID         string   `json:"jobId"`
	Index         int      `json:"index"`
	Name          string   `json:"name"`
	AssetType     string   `json:"assetType"`
	Columns       int      `json:"columns"`
	Rows          int      `json:"rows"`
	FrameSize     int      `json:"frameSize"`
	FPS           int      `json:"fps"`
	Tags          []string `json:"tags"`
	PaletteID     string   `json:"paletteId"`
	MaxColors     int      `json:"maxColors"`
	Outline       bool     `json:"outline"`
	KeyBackground bool     `json:"keyBackground"`
}

// AdoptAIJobSheet 把一张完成的 AI 图片切成网格，
// 用像素完美处理链清理每一帧，并存为动画素材。
// 非常适合提供方以单张图片一次性返回的 4/8 向
// 环绕图和特效条带。
func (a *App) AdoptAIJobSheet(req AISheetRequest) (asset project.Asset, err error) {
	defer logging.Catch("AdoptAIJobSheet", &err)
	store := a.currentStore()
	if store == nil {
		return project.Asset{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	var job *generate.Job
	for _, candidate := range a.gen.List() {
		if candidate.ID == req.JobID {
			copied := candidate
			job = &copied
			break
		}
	}
	if job == nil {
		return project.Asset{}, apperr.New("JOB_NOT_FOUND", "任务不存在").WithDetail(req.JobID)
	}
	if job.State != generate.JobDone {
		return project.Asset{}, apperr.New("JOB_NOT_READY", "任务尚未完成，不能采用")
	}
	if req.Index < 0 || req.Index >= len(job.Images) {
		return project.Asset{}, apperr.New("JOB_NOT_READY", "生成结果序号超出范围")
	}
	image := job.Images[req.Index]
	abs, err := generate.GeneratedFile(store.Root(), job.ID, image.File)
	if err != nil {
		return project.Asset{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return project.Asset{}, apperr.Wrap("IO", "无法读取生成结果", err)
	}
	label := strings.TrimSpace(req.Name)
	if label == "" {
		label = strings.TrimSpace(job.Name)
	}
	if label == "" {
		label = "AI 精灵表"
	}
	assetType := validAssetType(req.AssetType)
	if req.AssetType == "" {
		assetType = validAssetType(job.AssetType)
	}
	paletteID := req.PaletteID
	if paletteID == "" {
		paletteID = store.Session().Project.Settings.DefaultPaletteID
	}
	return assetlib.CreateAISheet(store, data, assetlib.AISheetOptions{
		Name:          label,
		AssetType:     assetType,
		Columns:       req.Columns,
		Rows:          req.Rows,
		FrameSize:     req.FrameSize,
		FPS:           req.FPS,
		Tags:          req.Tags,
		PaletteID:     paletteID,
		MaxColors:     req.MaxColors,
		Outline:       req.Outline,
		KeyBackground: req.KeyBackground,
		Provider:      job.Provider,
		Seed:          job.Seed,
	})
}

// MapExpandRequest 是 ExpandMap 各边的图块扩展量。
type MapExpandRequest struct {
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
	Left   int `json:"left"`
}

// ExpandMap 原地扩展单个地图的画布。
func (a *App) ExpandMap(id string, req MapExpandRequest) (mapped project.GameMap, err error) {
	defer logging.Catch("ExpandMap", &err)
	store := a.currentStore()
	if store == nil {
		return project.GameMap{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	current, err := store.LoadMap(id)
	if err != nil {
		return project.GameMap{}, err
	}
	if err := project.ExpandMap(&current, req.Top, req.Right, req.Bottom, req.Left); err != nil {
		return project.GameMap{}, err
	}
	return store.SaveMap(current)
}

// GetAssetURL 返回素材内某个文件的 token 保护 URL。
func (a *App) GetAssetURL(assetID, file string) (assetURL string, err error) {
	defer logging.Catch("GetAssetURL", &err)
	store := a.currentStore()
	if store == nil {
		return "", apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	abs, err := store.AssetPath(assetID, file)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return "", apperr.New("ASSET_NOT_FOUND", "素材文件不存在").WithDetail(file)
	}
	base := filepath.Join(store.Root(), "assets", assetID)
	rel, err := filepath.Rel(base, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", apperr.New("INVALID_PATH", "素材文件路径不合法")
	}
	rel = filepath.ToSlash(rel)
	return fmt.Sprintf("/pb-assets/%s/assets/%s/%s?v=%d",
		a.assetToken, url.PathEscape(assetID), escapePathSegments(rel), info.ModTime().Unix()), nil
}

// AssetHandler 向 webview 提供项目图片，无需 base64。
func (a *App) AssetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		store := a.currentStore()
		if store == nil {
			http.NotFound(w, r)
			return
		}
		assetPrefix := "/pb-assets/" + a.assetToken + "/"
		genPrefix := "/pb-gen/" + a.assetToken + "/"
		var abs string
		switch {
		case strings.HasPrefix(r.URL.Path, assetPrefix):
			rest := strings.TrimPrefix(r.URL.Path, assetPrefix)
			if !strings.HasPrefix(rest, "assets/") {
				http.NotFound(w, r)
				return
			}
			rel := path.Clean(rest)
			if rel == ".." || strings.HasPrefix(rel, "../") {
				http.NotFound(w, r)
				return
			}
			abs = filepath.Join(store.Root(), filepath.FromSlash(rel))
			if !fsutil.Within(store.Root(), abs) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		case strings.HasPrefix(r.URL.Path, genPrefix):
			rest := strings.TrimPrefix(r.URL.Path, genPrefix)
			parts := strings.Split(rest, "/")
			if len(parts) != 2 {
				http.NotFound(w, r)
				return
			}
			jobID, err := url.PathUnescape(parts[0])
			if err != nil {
				http.NotFound(w, r)
				return
			}
			file, err := url.PathUnescape(parts[1])
			if err != nil {
				http.NotFound(w, r)
				return
			}
			resolved, err := generate.GeneratedFile(store.Root(), jobID, file)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			abs = resolved
		default:
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=60")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if kind := mime.TypeByExtension(filepath.Ext(abs)); kind != "" {
			w.Header().Set("Content-Type", kind)
		}
		http.ServeFile(w, r, abs)
	})
}

func escapePathSegments(rel string) string {
	parts := strings.Split(rel, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}
