package project

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
)

// Paths are constructed only from validated IDs, not paths supplied by clients.
func MapStitchDir(root, mapID string) string {
	return filepath.Join(WorkbenchDir(root), "map-stitch", mapID)
}
func MapStitchActivePath(root, mapID string) string {
	return filepath.Join(MapStitchDir(root, mapID), "active.json")
}
func MapStitchWorkspaceDir(root, mapID, workspaceID string) string {
	return filepath.Join(MapStitchDir(root, mapID), workspaceID)
}
func MapStitchManifestPath(root, mapID, workspaceID string) string {
	return filepath.Join(MapStitchWorkspaceDir(root, mapID, workspaceID), "manifest.json")
}
func MapStitchArchiveDir(root, mapID string) string {
	return filepath.Join(MapStitchDir(root, mapID), "archive")
}

type stitchActive struct {
	ID string `json:"id"`
}

// CheckMapStitchPath rejects linked directories in the managed tree. The caller
// still validates each image hash before constructing its filename.
func CheckMapStitchPath(root, mapID, workspaceID string) error {
	if root == "" || !ValidID(mapID) || (workspaceID != "" && !ValidID(workspaceID)) {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区 ID 不合法")
	}
	paths := []string{WorkbenchDir(root), filepath.Join(WorkbenchDir(root), "map-stitch"), MapStitchDir(root, mapID), MapStitchArchiveDir(root, mapID)}
	if workspaceID != "" {
		paths = append(paths, MapStitchWorkspaceDir(root, mapID, workspaceID), filepath.Join(MapStitchWorkspaceDir(root, mapID, workspaceID), "images"), filepath.Join(MapStitchWorkspaceDir(root, mapID, workspaceID), "staged"), filepath.Join(MapStitchWorkspaceDir(root, mapID, workspaceID), "staged", "assets"))
	}
	for _, p := range paths {
		info, err := os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return apperr.New("INVALID_MAP_STITCH", "拼接存储目录无效或包含链接")
		}
	}
	return nil
}

func readStitchJSON(path string, out any, limit int64) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区清单无效或过大")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区清单过大")
	}
	return json.Unmarshal(data, out)
}

// A missing active pointer is different from a missing active manifest. The
// latter is corruption and must never allow Create to overwrite an old session.
func ReadMapStitch(root, mapID string, out any) error {
	if err := CheckMapStitchPath(root, mapID, ""); err != nil {
		return err
	}
	var active stitchActive
	if err := readStitchJSON(MapStitchActivePath(root, mapID), &active, 4096); err != nil {
		if os.IsNotExist(err) {
			return apperr.New("MAP_STITCH_NOT_FOUND", "拼接工作区不存在")
		}
		return apperr.New("INVALID_MAP_STITCH", "无法读取活动拼接工作区索引")
	}
	if active.ID == "" {
		return apperr.New("MAP_STITCH_NOT_FOUND", "拼接工作区已重置")
	}
	if err := CheckMapStitchPath(root, mapID, active.ID); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := readStitchJSON(MapStitchManifestPath(root, mapID, active.ID), &raw, 64<<20); err != nil {
		return apperr.New("INVALID_MAP_STITCH", "无法读取拼接工作区清单")
	}
	var header struct {
		ID    string `json:"id"`
		MapID string `json:"mapId"`
	}
	if err := json.Unmarshal(raw, &header); err != nil || header.ID != active.ID || header.MapID != mapID {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区清单与索引不匹配")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区清单无效")
	}
	return nil
}

func WriteMapStitch(root, mapID, workspaceID string, value any) error {
	if workspaceID == "" {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区 ID 不合法")
	}
	if err := CheckMapStitchPath(root, mapID, workspaceID); err != nil {
		return err
	}
	var active stitchActive
	err := readStitchJSON(MapStitchActivePath(root, mapID), &active, 4096)
	if err != nil && !os.IsNotExist(err) {
		return apperr.New("IO", "无法读取拼接工作区索引")
	}
	if active.ID != "" && active.ID != workspaceID {
		return apperr.New("MAP_STITCH_REVISION", "活动拼接工作区已改变")
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil || len(data) >= (64<<20) {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区清单无效或过大")
	}
	var header struct {
		ID    string `json:"id"`
		MapID string `json:"mapId"`
	}
	if err := json.Unmarshal(data, &header); err != nil || header.ID != workspaceID || header.MapID != mapID {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区清单与索引不匹配")
	}
	if err := fsutil.WriteFileAtomic(MapStitchManifestPath(root, mapID, workspaceID), append(data, '\n'), 0o644); err != nil {
		return apperr.New("IO", "无法写入拼接工作区清单")
	}
	if active.ID == workspaceID {
		return nil
	}
	if err := fsutil.WriteJSONAtomic(MapStitchActivePath(root, mapID), stitchActive{ID: workspaceID}, 0o644); err != nil {
		return apperr.New("IO", "无法更新拼接工作区索引")
	}
	return nil
}

// MapStitchStagingStore confines ordinary immutable asset construction to the
// managed workspace. It is not a separately opened user project and owns no
// project lock or background lifecycle.
func MapStitchStagingStore(root, mapID, workspaceID string) (*Store, error) {
	if !ValidID(workspaceID) {
		return nil, apperr.New("INVALID_MAP_STITCH", "拼接工作区 ID 不合法")
	}
	if err := CheckMapStitchPath(root, mapID, workspaceID); err != nil {
		return nil, err
	}
	return &Store{root: filepath.Join(MapStitchWorkspaceDir(root, mapID, workspaceID), "staged")}, nil
}

// PublishMapStitchAssets is called only inside SaveMapIfContentMatches's update
// callback, after the source guard holds. New asset directories are complete
// before they become visible. A failed multi-atlas move rolls back prior moves.
func PublishMapStitchAssets(root, mapID, workspaceID string, ids []string) error {
	if !ValidID(workspaceID) {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区 ID 不合法")
	}
	if err := CheckMapStitchPath(root, mapID, workspaceID); err != nil {
		return err
	}
	stage := filepath.Join(MapStitchWorkspaceDir(root, mapID, workspaceID), "staged")
	for _, id := range ids {
		if !ValidID(id) {
			return apperr.New("INVALID_ASSET", "素材 ID 不合法")
		}
		info, err := os.Lstat(AssetDir(stage, id))
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return apperr.New("IO", "受管的拼接图集尚未准备完成")
		}
		if _, err := os.Lstat(AssetDir(root, id)); !os.IsNotExist(err) {
			return apperr.New("IO", "拼接图集目标已存在或无效")
		}
	}
	if err := os.MkdirAll(AssetsDir(root), 0o755); err != nil {
		return apperr.New("IO", "无法发布拼接图集")
	}
	var moved []string
	for _, id := range ids {
		if err := os.Rename(AssetDir(stage, id), AssetDir(root, id)); err != nil {
			for i := len(moved) - 1; i >= 0; i-- {
				_ = os.Rename(AssetDir(root, moved[i]), AssetDir(stage, moved[i]))
			}
			return apperr.New("IO", "无法发布拼接图集，地图保持不变")
		}
		moved = append(moved, id)
	}
	return nil
}

// Reset never deletes source images. Clearing the active pointer is atomic;
// even a stop immediately afterwards leaves the old complete directory intact.
func ArchiveMapStitch(root, mapID, workspaceID string) error {
	if workspaceID == "" {
		return apperr.New("INVALID_MAP_STITCH", "拼接工作区 ID 不合法")
	}
	if err := CheckMapStitchPath(root, mapID, workspaceID); err != nil {
		return err
	}
	var active stitchActive
	if err := readStitchJSON(MapStitchActivePath(root, mapID), &active, 4096); err != nil || active.ID != workspaceID {
		return apperr.New("MAP_STITCH_REVISION", "活动拼接工作区已改变")
	}
	dst := filepath.Join(MapStitchArchiveDir(root, mapID), fmt.Sprintf("%s-%d", workspaceID, time.Now().UnixNano()))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return apperr.New("IO", "无法创建拼接存档目录")
	}
	if err := fsutil.WriteJSONAtomic(MapStitchActivePath(root, mapID), stitchActive{}, 0o644); err != nil {
		return apperr.New("IO", "无法重置拼接工作区索引")
	}
	if err := os.Rename(MapStitchWorkspaceDir(root, mapID, workspaceID), dst); err != nil {
		_ = fsutil.WriteJSONAtomic(MapStitchActivePath(root, mapID), active, 0o644)
		return apperr.New("IO", "无法归档拼接工作区，旧图片保持不变")
	}
	return nil
}
