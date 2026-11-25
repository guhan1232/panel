//go:build windows

// secret_windows.go —— 凭据加密（Windows DPAPI，CurrentUser 作用域）。
// 密文格式 "dpapi:<base64>"；换 Windows 用户/机器不可解密，明文永不落盘。
package store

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
)

// dpapiBlob Windows DATA_BLOB。
type dpapiBlob struct {
	cbData uint32
	pbData *byte
}

const dpapiPrefix = "dpapi:"

// ProtectSecret DPAPI 加密，返回 "dpapi:<base64>"。
func ProtectSecret(plain string) (string, error) {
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

// UnprotectSecret 解密 "dpapi:<base64>"。
func UnprotectSecret(enc string) (string, error) {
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

func randRead(b []byte) (int, error) { return rand.Read(b) }

func hexEncode(b []byte) string { return hex.EncodeToString(b) }
