//go:build !windows

package platform

import (
	"fmt"
	"os/exec"
	"runtime"
)

// OpenPath 在平台文件管理器中显示文件夹或文件。
func OpenPath(target string) error {
	if target == "" {
		return fmt.Errorf("empty path")
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return exec.Command(opener, target).Start()
}
