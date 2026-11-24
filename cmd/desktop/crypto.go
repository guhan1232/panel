//go:build windows

// crypto.go —— 凭据加密（Windows DPAPI）与 ID 生成。
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procLocalFree          = kernel32.NewProc("LocalFree")
	shell32                = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW      = shell32.NewProc("ShellExecuteW")
)

// dpapiBlob Windows DATA_BLOB。
type dpapiBlob struct {
	cbData uint32
	pbData *byte
}

const dpapiPrefix = "dpapi:"

// dpapiProtect DPAPI 加密（CurrentUser 作用域），返回 "dpapi:<base64>"。
func dpapiProtect(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	b := []byte(plain)
	in := dpapiBlob{cbData: uint32(len(b)), pbData: &b[0]}
	var out dpapiBlob
	r, _, callErr := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return "", callErr
	}
	defer func() { _, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData))) }()
	data := make([]byte, out.cbData)
	copy(data, unsafe.Slice(out.pbData, out.cbData))
	return dpapiPrefix + base64.StdEncoding.EncodeToString(data), nil
}

// dpapiUnprotect 解密 "dpapi:<base64>"。
func dpapiUnprotect(enc string) (string, error) {
	if !strings.HasPrefix(enc, dpapiPrefix) {
		return "", errors.New("凭据格式无效")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, dpapiPrefix))
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", nil
	}
	in := dpapiBlob{cbData: uint32(len(raw)), pbData: &raw[0]}
	var out dpapiBlob
	r, _, callErr := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return "", callErr
	}
	defer func() { _, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData))) }()
	data := make([]byte, out.cbData)
	copy(data, unsafe.Slice(out.pbData, out.cbData))
	return string(data), nil
}

// newID 16 字节随机 hex。
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
