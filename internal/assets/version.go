package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
	"pixelbench/internal/project"
)

// MaxVersionBytes 限制可保存的编辑器结果大小。
const MaxVersionBytes = 32 << 20

// VersionMeta 是写在每个不可变版本旁边的附属文件。
type VersionMeta struct {
	Kind      string    `json:"kind"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Hash      string    `json:"hash"`
	CreatedAt time.Time `json:"createdAt"`
	App       string    `json:"app"`
	// Sheet 仅在精灵表版本中设置。
	Sheet *AnimationInfo `json:"sheet,omitempty"`
	// Generation 在程序化 / AI 生成的版本中设置。
	Generation *GenerationMeta `json:"generation,omitempty"`
	// Process 记录已应用的像素级完美后处理链。
	Process *PostProcessMeta `json:"process,omitempty"`
}

// SaveVersion 将 PNG 保存为素材的下一个不可变版本，刷新
// 缩略图，并更新清单中的当前版本指针。
func SaveVersion(store *project.Store, assetID string, pngData []byte) (project.Asset, error) {
	return saveVersion(store, assetID, pngData, "edit", nil, nil)
}

// saveVersion 是共用的不可变版本写入器。decorate 可在写入附属文件前
// 添加类型专属的元数据；adjust 可在保存前将清单字段
// （例如 pivot）重新映射到新图片。
func saveVersion(
	store *project.Store,
	assetID string,
	pngData []byte,
	kind string,
	decorate func(*VersionMeta),
	adjust func(*project.Asset),
) (project.Asset, error) {
	return saveVersionChecked(store, assetID, pngData, kind, decorate, adjust, nil)
}

var versionWriteLocks sync.Map

// Serialize version writers and check preview provenance inside the write boundary.
func saveVersionChecked(
	store *project.Store,
	assetID string,
	pngData []byte,
	kind string,
	decorate func(*VersionMeta),
	adjust func(*project.Asset),
	expectedVersion *string,
) (project.Asset, error) {
	lockValue, _ := versionWriteLocks.LoadOrStore(store.Root()+"/"+assetID, &sync.Mutex{})
	lock := lockValue.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	if len(pngData) == 0 {
		return project.Asset{}, apperr.New("INVALID_VERSION", "没有可保存的图片")
	}
	if len(pngData) > MaxVersionBytes {
		return project.Asset{}, apperr.New("INVALID_VERSION", "图片超过 32 MB，无法保存")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return project.Asset{}, apperr.New("INVALID_VERSION", "保存的内容不是有效的 PNG")
	}

	asset, err := store.GetAsset(assetID)
	if err != nil {
		return project.Asset{}, err
	}

	if expectedVersion != nil && asset.CurrentVersion != *expectedVersion {
		return project.Asset{}, apperr.New("PREVIEW_STALE", "素材版本已变化，请重新预览")
	}

	next := nextVersionID(asset)
	dir := filepath.Join(project.AssetDir(store.Root(), asset.ID), "versions", next)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return project.Asset{}, apperr.Wrap("IO", "无法创建版本目录", err)
	}
	rollback := func() { _ = os.RemoveAll(dir) }

	if err := fsutil.WriteFileAtomic(filepath.Join(dir, "output.png"), pngData, 0o644); err != nil {
		rollback()
		return project.Asset{}, apperr.Wrap("IO", "无法写入版本图片", err)
	}
	if err := writeThumbFromBytes(pngData, filepath.Join(project.AssetDir(store.Root(), asset.ID), "thumb.png")); err != nil {
		rollback()
		return project.Asset{}, apperr.Wrap("IO", "无法更新缩略图", err)
	}

	sum := sha256.Sum256(pngData)
	hash := hex.EncodeToString(sum[:])
	now := time.Now().UTC()
	meta := VersionMeta{
		Kind:      kind,
		Width:     cfg.Width,
		Height:    cfg.Height,
		Hash:      hash,
		CreatedAt: now,
		App:       "pixelbench",
	}
	if decorate != nil {
		decorate(&meta)
	}
	if err := fsutil.WriteJSONAtomic(filepath.Join(dir, "meta.json"), meta, 0o644); err != nil {
		rollback()
		return project.Asset{}, apperr.Wrap("IO", "无法写入版本元数据", err)
	}

	// 单图版本会替换素材原有的任何动画；精灵表
	// 仍留在历史中，但当前版本是一个静止帧。
	oldDim := asset.Dimensions
	asset.Animation = nil
	asset.Dimensions = project.Dimensions{W: cfg.Width, H: cfg.Height}
	asset.Versions = append(asset.Versions, project.AssetVersion{
		ID:        next,
		CreatedAt: now,
		Hash:      hash,
		MetaFile:  "versions/" + next + "/meta.json",
		Size:      int64(len(pngData)),
	})
	asset.CurrentVersion = next
	if adjust != nil {
		adjust(&asset)
	} else if oldDim.W > 0 && oldDim.H > 0 && (oldDim.W != cfg.Width || oldDim.H != cfg.Height) {
		// 普通编辑器保存会让锚点保持在相同的相对位置；
		// 后处理路径有自己的 pivot 重映射，会考虑内边距。
		px := int(math.Round(float64(asset.Pivot.X) * float64(cfg.Width) / float64(oldDim.W)))
		py := int(math.Round(float64(asset.Pivot.Y) * float64(cfg.Height) / float64(oldDim.H)))
		asset.Pivot = project.Point{
			X: max(0, min(cfg.Width-1, px)),
			Y: max(0, min(cfg.Height-1, py)),
		}
	}

	moves := pruneVersions(store, &asset, store.Session().Project.Settings.VersionLimitValue())
	saved, err := store.SaveAsset(asset)
	if err != nil {
		restoreTrash(moves)
		rollback()
		return project.Asset{}, err
	}
	return saved, nil
}

// trashMove 记录一个被清理的版本文件夹，以便清单保存失败时
// 能将其放回原处。
type trashMove struct{ src, dst string }

// pruneVersions 保留最新的 limit 个版本，并将较旧的文件夹移动到
// 项目回收站。当前版本绝不会被丢弃；limit <= 0 表示
// 不限制。
func pruneVersions(store *project.Store, asset *project.Asset, limit int) []trashMove {
	if limit <= 0 {
		return nil
	}
	moves := []trashMove{}
	for len(asset.Versions) > limit {
		oldest := asset.Versions[0]
		if oldest.ID == asset.CurrentVersion {
			break
		}
		src := filepath.Join(project.AssetDir(store.Root(), asset.ID), "versions", oldest.ID)
		dst := filepath.Join(
			project.WorkbenchDir(store.Root()),
			"trash",
			"versions",
			asset.ID,
			fmt.Sprintf("%s-%d", oldest.ID, time.Now().UnixNano()),
		)
		if _, err := os.Stat(src); err == nil {
			if err := fsutil.MoveDir(src, dst); err != nil {
				break
			}
			moves = append(moves, trashMove{src: src, dst: dst})
		}
		asset.Versions = asset.Versions[1:]
	}
	return moves
}

func restoreTrash(moves []trashMove) {
	for i := len(moves) - 1; i >= 0; i-- {
		_ = fsutil.MoveDir(moves[i].dst, moves[i].src)
	}
}

func nextVersionID(asset project.Asset) string {
	max := 0
	for _, version := range asset.Versions {
		if n, err := strconv.Atoi(version.ID); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("%04d", max+1)
}

// DeleteVersion 将一个非当前版本的文件夹移动到项目回收站，并
// 从素材清单中移除它。当前版本始终受保护，因此
// 缩略图、pivot 和导出永远不会指向缺失的数据。
func DeleteVersion(store *project.Store, assetID, versionID string) (project.Asset, error) {
	versionID = strings.TrimSpace(versionID)
	if versionID == "" || strings.ContainsAny(versionID, `/\`) || strings.Contains(versionID, "..") {
		return project.Asset{}, apperr.New("INVALID_VERSION", "版本号不合法").WithDetail(versionID)
	}
	asset, err := store.GetAsset(assetID)
	if err != nil {
		return project.Asset{}, err
	}
	if asset.CurrentVersion == versionID {
		return project.Asset{}, apperr.New("VERSION_CURRENT", "当前版本不能删除，请先保存一个新版本")
	}
	index := -1
	for i, version := range asset.Versions {
		if version.ID == versionID {
			index = i
			break
		}
	}
	if index < 0 {
		return project.Asset{}, apperr.New("VERSION_NOT_FOUND", "版本不存在").WithDetail(versionID)
	}

	root := store.Root()
	src := filepath.Join(project.AssetDir(root, asset.ID), "versions", versionID)
	dst := filepath.Join(
		project.WorkbenchDir(root),
		"trash",
		"versions",
		asset.ID,
		fmt.Sprintf("%s-%d", versionID, time.Now().Unix()),
	)
	moved := false
	if _, statErr := os.Stat(src); statErr == nil {
		if err := fsutil.MoveDir(src, dst); err != nil {
			return project.Asset{}, apperr.Wrap("IO", "无法删除版本", err)
		}
		moved = true
	}

	asset.Versions = append(asset.Versions[:index], asset.Versions[index+1:]...)
	saved, err := store.SaveAsset(asset)
	if err != nil {
		if moved {
			_ = fsutil.MoveDir(dst, src)
		}
		return project.Asset{}, err
	}
	return saved, nil
}

// RestoreVersion 将一个已保存的版本重新写为素材的新当前
// 版本。历史是只追加的，因此恢复操作绝不会丢弃原本
// 当前的版本——它只是成为另一条记录。
func RestoreVersion(store *project.Store, assetID, versionID string) (project.Asset, error) {
	asset, err := store.GetAsset(assetID)
	if err != nil {
		return project.Asset{}, err
	}
	if versionID == "" {
		return project.Asset{}, apperr.New("INVALID_VERSION", "请选择要恢复的版本")
	}
	if versionID == asset.CurrentVersion {
		return project.Asset{}, apperr.New("INVALID_VERSION", "这个版本已经是当前版本")
	}
	known := false
	for _, version := range asset.Versions {
		if version.ID == versionID {
			known = true
			break
		}
	}
	if !known {
		return project.Asset{}, apperr.New("VERSION_NOT_FOUND", "版本不存在").WithDetail(versionID)
	}
	dir := filepath.Join(project.AssetDir(store.Root(), assetID), "versions", versionID)
	pngData, err := os.ReadFile(filepath.Join(dir, "output.png"))
	if err != nil {
		return project.Asset{}, apperr.Wrap("IO", "无法读取该版本的图片", err)
	}
	var meta VersionMeta
	if raw, metaErr := os.ReadFile(filepath.Join(dir, "meta.json")); metaErr == nil {
		_ = json.Unmarshal(raw, &meta)
	}
	if meta.Sheet != nil {
		return SaveSheet(store, assetID, pngData, *meta.Sheet)
	}
	return saveVersion(store, assetID, pngData, "restore", nil, func(current *project.Asset) {
		current.Animation = nil
	})
}
