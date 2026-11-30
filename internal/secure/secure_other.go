//go:build !windows

// Package secure 存储小型密钥。Windows 之外没有 DPAPI，所以
// 值只做 base64 包装；桌面目标平台是 Windows。
package secure

import (
	"encoding/base64"
	"errors"
	"strings"
)

// Available 报告是否在使用真正的操作系统级加密。
func Available() bool { return false }

// Protect 把明文包装成 base64。
func Protect(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return b64Prefix + base64.StdEncoding.EncodeToString([]byte(plain)), nil
}

// Unprotect 逆转 Protect。DPAPI blob 无法在 Windows 之外读取。
func Unprotect(value string) (string, error) {
	if strings.HasPrefix(strings.TrimSpace(value), dpapiPrefix) {
		return "", errors.New("DPAPI 密钥只能在 Windows 上解密")
	}
	raw, err := decode(value)
	if err != nil {
		return "", err
	}
	if raw == nil {
		return "", nil
	}
	return string(raw), nil
}
