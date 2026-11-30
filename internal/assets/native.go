package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

const nativeFile = "source/native.png"
const nativeMetaFile = "source/native.json"
const maxNativePixels = 16 << 20

// NativeOrigin identifies the actual provider output, not a second candidate.
type NativeOrigin struct {
	JobID string `json:"jobId,omitempty"`
	Index int    `json:"index"`
	Node  string `json:"node,omitempty"`
}

type NativeSourceInfo struct {
	File   string `json:"file"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Hash   string `json:"hash"`
}

type nativeRecord struct {
	NativeSourceInfo
	Origin    NativeOrigin `json:"origin"`
	Seed      int64        `json:"seed"`
	Generator string       `json:"generator"`
}

func contentHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func nativePNGInfo(data []byte) (NativeSourceInfo, error) {
	if len(data) == 0 || len(data) > MaxVersionBytes {
		return NativeSourceInfo{}, apperr.New("INVALID_NATIVE_SOURCE", "生成原图为空或超过32 MB")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxNativePixels {
		return NativeSourceInfo{}, apperr.New("INVALID_NATIVE_SOURCE", "生成原图无效或像素数超过限制")
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		return NativeSourceInfo{}, apperr.Wrap("INVALID_NATIVE_SOURCE", "生成原图不是完整的PNG", err)
	}
	return NativeSourceInfo{File: nativeFile, Width: cfg.Width, Height: cfg.Height, Hash: contentHash(data)}, nil
}

func readRegularFile(path string, limit int64) ([]byte, error) {
	stat, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > limit {
		return nil, apperr.New("INVALID_NATIVE_SOURCE", "原图记录不是普通文件或超过限制")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, apperr.New("INVALID_NATIVE_SOURCE", "原图记录超过限制")
	}
	return data, nil
}

func readNativeSource(store *project.Store, assetID string) (*NativeSourceInfo, []byte, error) {
	asset, err := store.GetAsset(assetID)
	if err != nil {
		return nil, nil, err
	}
	if asset.Animation != nil {
		return nil, nil, apperr.New("INVALID_NATIVE_SOURCE", "动画素材不支持从单张生成原图处理")
	}
	dir := project.AssetDir(store.Root(), assetID)
	sourceStat, err := os.Lstat(filepath.Join(dir, "source"))
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if !sourceStat.IsDir() || sourceStat.Mode()&os.ModeSymlink != 0 {
		return nil, nil, apperr.New("INVALID_NATIVE_SOURCE", "生成原图目录不合法")
	}
	data, err := readRegularFile(filepath.Join(dir, nativeMetaFile), 64<<10)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var record nativeRecord
	if err = json.Unmarshal(data, &record); err != nil {
		return nil, nil, apperr.Wrap("INVALID_NATIVE_SOURCE", "无法读取生成原图记录", err)
	}
	raw, err := readRegularFile(filepath.Join(dir, nativeFile), MaxVersionBytes)
	if err != nil {
		return nil, nil, apperr.Wrap("INVALID_NATIVE_SOURCE", "无法读取生成原图", err)
	}
	actual, err := nativePNGInfo(raw)
	if err != nil {
		return nil, nil, err
	}
	if record.NativeSourceInfo != actual {
		return nil, nil, apperr.New("NATIVE_SOURCE_CHANGED", "生成原图与保存的来源记录不一致")
	}
	return &actual, raw, nil
}

// InspectNativeSource never pretends that an old, downscaled asset is a native capture.
func InspectNativeSource(store *project.Store, assetID string) (*NativeSourceInfo, error) {
	info, _, err := readNativeSource(store, assetID)
	return info, err
}
