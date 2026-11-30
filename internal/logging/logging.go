// Package logging 在用户的缓存目录下初始化按天轮转的日志文件，
// 并为 Wails 绑定提供 panic 恢复辅助函数。
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"pixelbench/internal/apperr"
)

var (
	once    sync.Once
	logDir  string
	logFile *os.File
	initErr error
)

// Init 设置全局 slog logger。它可以安全地多次调用。
func Init() (string, error) {
	once.Do(func() {
		base, err := os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		}
		logDir = filepath.Join(base, "PixelBench", "logs")
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			initErr = err
			return
		}
		name := fmt.Sprintf("pixelbench-%s.log", time.Now().Format("20060102"))
		f, err := os.OpenFile(filepath.Join(logDir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			initErr = err
			return
		}
		logFile = f
		// 文件排在前面：无 shell 的启动方式（双击、开始菜单）
		// 没有可用的 stderr，而 MultiWriter 会在第一个失败的输出端停止。
		handler := slog.NewTextHandler(io.MultiWriter(f, os.Stderr), &slog.HandlerOptions{
			Level: slog.LevelInfo,
		})
		slog.SetDefault(slog.New(handler))
	})
	return logDir, initErr
}

// Dir 返回日志目录（Init 成功之前为空）。
func Dir() string { return logDir }

// Close 刷新并关闭日志文件。
func Close() {
	if logFile != nil {
		_ = logFile.Close()
	}
}

// Info 记录一条信息性消息。
func Info(msg string, args ...any) { slog.Info(msg, args...) }

// Error 记录带作用域的操作失败。
func Error(scope string, err error) {
	slog.Error("operation failed", "scope", scope, "error", err)
}

// Catch 从 Wails 绑定内部的 panic 中恢复，并将其转换为
// 应用错误。配合具名返回值使用：
//
//	func (a *App) Foo() (out T, err error) {
//	    defer logging.Catch("Foo", &err)
//	    ...
//	}
func Catch(scope string, errp *error) {
	r := recover()
	if r == nil {
		return
	}
	stack := string(debug.Stack())
	slog.Error("panic recovered", "scope", scope, "panic", fmt.Sprint(r), "stack", stack)
	*errp = apperr.New("INTERNAL", "发生内部错误，请查看日志").WithDetail(fmt.Sprint(r))
}
