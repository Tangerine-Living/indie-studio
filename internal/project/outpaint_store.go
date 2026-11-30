package project

import (
	"os"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
)

// ReadAsset 在不加锁的情况下读取并校验素材清单。扩边指纹需要在已
// 持有 Store 写锁时读取瓦片集图片字节，若再调用会加锁的 GetAsset
// 会与写锁死锁，因此提供这个无锁版本，与 GetAsset 的解析与校验保持
// 一致。
func ReadAsset(root, id string) (Asset, error) {
	if !ValidID(id) {
		return Asset{}, apperr.New("INVALID_ASSET", "素材 ID 不合法")
	}
	var asset Asset
	if err := fsutil.ReadJSON(assetManifest(root, id), &asset); err != nil {
		if os.IsNotExist(err) {
			return Asset{}, apperr.New("ASSET_NOT_FOUND", "素材不存在").WithDetail(id)
		}
		return Asset{}, apperr.Wrap("IO", "无法读取素材清单", err)
	}
	if err := ValidateAsset(&asset); err != nil {
		return Asset{}, err
	}
	return asset, nil
}

// SaveMapIfContentMatches 在持有写锁时重新读取地图，若其内容指纹
// （由 check 计算）与 expected 一致，则用 update 返回的地图原子写回；
// 否则返回 MAP_OUTPAINT_STALE。check 与 update 都在写锁内执行，读取与
// 写回之间不会插入其他写入，因此不会出现“检查通过后地图又被改动”的
// 竞态。
//
// check 与 update 通过 root 直接访问项目文件，不应再调用会加锁的
// Store 方法（GetAsset/Root/LoadMap 等），否则会与写锁死锁。
func (s *Store) SaveMapIfContentMatches(id, expected string, check func(m GameMap, root string) (string, error), update func(m GameMap, root string) (GameMap, error)) (GameMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return GameMap{}, err
	}
	if !ValidID(id) {
		return GameMap{}, apperr.New("INVALID_MAP", "地图 ID 不合法")
	}
	var m GameMap
	if err := fsutil.ReadJSON(MapPath(s.root, id), &m); err != nil {
		if os.IsNotExist(err) {
			return GameMap{}, apperr.New("MAP_NOT_FOUND", "地图不存在").WithDetail(id)
		}
		return GameMap{}, apperr.Wrap("IO", "无法读取地图", err)
	}
	if err := ValidateMap(&m); err != nil {
		return GameMap{}, err
	}
	actual, err := check(m, s.root)
	if err != nil {
		return GameMap{}, err
	}
	if actual != expected {
		return GameMap{}, apperr.New("MAP_OUTPAINT_STALE", "地图已变化，请重新生成扩边结果")
	}
	updated, err := update(m, s.root)
	if err != nil {
		return GameMap{}, err
	}
	if err := ValidateMap(&updated); err != nil {
		return GameMap{}, err
	}
	if err := os.MkdirAll(MapsDir(s.root), 0o755); err != nil {
		return GameMap{}, apperr.Wrap("IO", "无法创建地图目录", err)
	}
	updated.UpdatedAt = time.Now().UTC()
	if err := fsutil.WriteJSONAtomic(MapPath(s.root, updated.ID), updated, 0o644); err != nil {
		return GameMap{}, apperr.Wrap("IO", "无法保存地图", err)
	}
	return updated, nil
}
