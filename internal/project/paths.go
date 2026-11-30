package project

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"pixelbench/internal/apperr"
)

var safeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidID 报告 id 是否可以安全地用作目录名。
func ValidID(id string) bool { return safeIDPattern.MatchString(id) }

// ProjectFile 是项目根目录下 project.json 的路径。
func ProjectFile(root string) string { return filepath.Join(root, "project.json") }

// AssetsDir 是素材库目录。
func AssetsDir(root string) string { return filepath.Join(root, "assets") }

// QuestsDir 是任务目录。
func QuestsDir(root string) string { return filepath.Join(root, "quests") }

// PalettesDir 是调色板目录。
func PalettesDir(root string) string { return filepath.Join(root, "palettes") }

// MapsDir 是地图目录。
func MapsDir(root string) string { return filepath.Join(root, "maps") }

// EntitiesDir 是设定库目录。
func EntitiesDir(root string) string { return filepath.Join(root, "entities") }

// TablesDir 是游戏数据表目录。
func TablesDir(root string) string { return filepath.Join(root, "tables") }

// ExportsDir 是写入引擎就绪导出文件的目录。
func ExportsDir(root string) string { return filepath.Join(root, "exports") }

// WorkbenchDir 保存派生缓存、日志和可恢复的回收站。
func WorkbenchDir(root string) string { return filepath.Join(root, ".workbench") }

func assetRoot(root, id string) string { return filepath.Join(AssetsDir(root), id) }

func assetManifest(root, id string) string {
	return filepath.Join(assetRoot(root, id), "asset.json")
}

// AssetDir 是存放单个素材的目录。
func AssetDir(root, id string) string { return assetRoot(root, id) }

func questFile(root, id string) string {
	return filepath.Join(QuestsDir(root), id+".json")
}

func entityFile(root, id string) string {
	return filepath.Join(EntitiesDir(root), id+".json")
}

func tableFile(root, id string) string {
	return filepath.Join(TablesDir(root), id+".json")
}

// MapPath 是一张地图的 .map.json 文件。
func MapPath(root, id string) string {
	return filepath.Join(MapsDir(root), id+".map.json")
}

func paletteFile(root, id string) string {
	return filepath.Join(PalettesDir(root), id+".json")
}

// EnsureLayout 创建标准的项目目录树。
func EnsureLayout(root string) error {
	dirs := []string{
		AssetsDir(root),
		QuestsDir(root),
		EntitiesDir(root),
		TablesDir(root),
		PalettesDir(root),
		MapsDir(root),
		filepath.Join(root, "exports"),
		filepath.Join(WorkbenchDir(root), "cache", "thumbnails"),
		filepath.Join(WorkbenchDir(root), "logs"),
		filepath.Join(WorkbenchDir(root), "autosave"),
		filepath.Join(WorkbenchDir(root), "trash", "quests"),
		filepath.Join(WorkbenchDir(root), "trash", "entities"),
		filepath.Join(WorkbenchDir(root), "trash", "tables"),
		filepath.Join(WorkbenchDir(root), "trash", "assets"),
		filepath.Join(WorkbenchDir(root), "trash", "versions"),
		filepath.Join(WorkbenchDir(root), "trash", "maps"),
		filepath.Join(WorkbenchDir(root), "backups"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return apperr.Wrap("IO", "无法创建项目目录", err).WithDetail(dir)
		}
	}
	return nil
}

// SanitizeProjectName 校验用户提供的项目/文件夹名称。名称中
// 允许使用中文字符、空格和点。
func SanitizeProjectName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apperr.New("INVALID_NAME", "项目名称不能为空")
	}
	if len([]rune(name)) > 80 {
		return "", apperr.New("INVALID_NAME", "项目名称不能超过 80 个字符")
	}
	if strings.ContainsAny(name, "<>:\"/\\|?*") {
		return "", apperr.New("INVALID_NAME", `项目名称不能包含 < > : " / \ | ? *`)
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return "", apperr.New("INVALID_NAME", "项目名称不能以点或空格结尾")
	}
	if name == "." || name == ".." {
		return "", apperr.New("INVALID_NAME", "项目名称不合法")
	}
	upper := strings.ToUpper(name)
	for _, reserved := range []string{"CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9"} {
		if upper == reserved {
			return "", apperr.New("INVALID_NAME", fmt.Sprintf("%s 是 Windows 保留名称，请换一个", name))
		}
	}
	return name, nil
}

// NormalizeRoot 将用户选择的文件或目录转换为项目根目录。
func NormalizeRoot(path string) string {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if path == "" {
		return ""
	}
	cleaned := filepath.Clean(path)
	if strings.EqualFold(filepath.Base(cleaned), "project.json") {
		cleaned = filepath.Dir(cleaned)
	}
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	return cleaned
}
