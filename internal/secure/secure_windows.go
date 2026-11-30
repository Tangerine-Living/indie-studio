//go:build windows

// Package secure 存储小型密钥（AI 服务商 API key），使用
// Windows Data Protection API 加密。值绝不会进入项目文件夹或
// 日志行；只有应用配置目录保存密文。
package secure

import (
	"encoding/base64"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Available 报告是否在使用真正的操作系统级加密。
func Available() bool { return true }

// Protect 为当前 Windows 用户加密明文。
func Protect(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	data := []byte(plain)
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	blob := unsafe.Slice(out.Data, out.Size)
	return dpapiPrefix + base64.StdEncoding.EncodeToString(blob), nil
}

// Unprotect 解密由 Protect 产生的值。
func Unprotect(value string) (string, error) {
	raw, err := decode(value)
	if err != nil {
		return "", err
	}
	if raw == nil {
		return "", nil
	}
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}
