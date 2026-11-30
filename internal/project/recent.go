package project

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"pixelbench/internal/fsutil"
)

const maxRecent = 12

// ConfigDir 是每个用户的 PixelBench 配置目录。机密与
// 应用级设置存放于此，绝不放入项目文件夹内。
func ConfigDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("PIXELBENCH_CONFIG_DIR")); override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "PixelBench"), nil
}

func recentFile() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "recent.json"), nil
}

// LoadRecent 返回文件夹中仍包含 project.json 的最近项目。
func LoadRecent() []RecentProject {
	file, err := recentFile()
	if err != nil {
		return []RecentProject{}
	}
	var entries []RecentProject
	if err := fsutil.ReadJSON(file, &entries); err != nil {
		return []RecentProject{}
	}
	valid := entries[:0]
	for _, entry := range entries {
		if entry.Path == "" {
			continue
		}
		if _, err := os.Stat(ProjectFile(entry.Path)); err != nil {
			continue
		}
		valid = append(valid, entry)
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].LastOpenedAt.After(valid[j].LastOpenedAt) })
	if len(valid) > maxRecent {
		valid = valid[:maxRecent]
	}
	return valid
}

// TouchRecent 将项目移动到最近列表的顶部。
func TouchRecent(session Session) error {
	file, err := recentFile()
	if err != nil {
		return err
	}
	entries := LoadRecent()
	now := time.Now().UTC()
	found := false
	for i := range entries {
		if samePath(entries[i].Path, session.Path) {
			entries[i].Name = session.Project.Name
			entries[i].LastOpenedAt = now
			found = true
			break
		}
	}
	if !found {
		entries = append([]RecentProject{{
			Path:         session.Path,
			Name:         session.Project.Name,
			LastOpenedAt: now,
		}}, entries...)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].LastOpenedAt.After(entries[j].LastOpenedAt) })
	if len(entries) > maxRecent {
		entries = entries[:maxRecent]
	}
	return fsutil.WriteJSONAtomic(file, entries, 0o644)
}

func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
