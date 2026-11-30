package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"io"
	"os"

	"pixelbench/internal/apperr"
	assetlib "pixelbench/internal/assets"
	"pixelbench/internal/generate"
)

// A candidate's original is optional, but a declared attachment must match its persisted identity.
func readAIJobNative(root, jobID string, candidate generate.JobImage) ([]byte, error) {
	if candidate.SourceFile == "" {
		return nil, nil
	}
	file, err := generate.GeneratedFile(root, jobID, candidate.SourceFile)
	if err != nil {
		return nil, err
	}
	stat, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > assetlib.MaxVersionBytes {
		return nil, apperr.New("INVALID_NATIVE_SOURCE", "生成原图文件不合法或过大")
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, assetlib.MaxVersionBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > assetlib.MaxVersionBytes {
		return nil, apperr.New("INVALID_NATIVE_SOURCE", "生成原图过大")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, apperr.Wrap("INVALID_NATIVE_SOURCE", "生成原图无效", err)
	}
	hash := sha256.Sum256(raw)
	if cfg.Width != candidate.SourceWidth || cfg.Height != candidate.SourceHeight || hex.EncodeToString(hash[:]) != candidate.SourceHash {
		return nil, apperr.New("NATIVE_SOURCE_CHANGED", "生成原图与候选来源记录不一致")
	}
	return raw, nil
}
