//go:build windows

package platform

import (
	"fmt"
	"os/exec"
	"path/filepath"
)

// OpenPath 在资源管理器中显示文件夹或文件。
func OpenPath(target string) error {
	if target == "" {
		return fmt.Errorf("empty path")
	}
	cmd := exec.Command("explorer.exe", filepath.Clean(target))
	if err := cmd.Start(); err != nil {
		return err
	}
	return nil
}
