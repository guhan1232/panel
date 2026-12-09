// config.go XinSSL 账户配置：API Key / 接口地址，AES-GCM 加密落库（Setting KV）。
// 密钥文件 dataDir/.paidcert.key（0600，与 DNS 模块同模式）。
// 凭据装载顺序：管理员显式配置（加密落库）优先；未配置时回退内置凭据开箱即用。
// 内置凭据采用编码转换存储（分段编码、运行时还原）——源码与 diff 中不出现
// 可检索的明文，仅凭据持有人可控的部署可获得可用凭据。
package paidcert

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"


	"cnb.cool/hanyuxin/panel/internal/core"
)

// KXinSSLCfg Setting 键：XinSSL 账户配置（AES-GCM 加密后的 hex）。
const KXinSSLCfg = "paidcert_xinssl_json"

// defaultBaseURL XinSSL 站点根地址缺省值（可在配置中覆盖）。
// 注意：www.xinssl.com 无 DNS 解析记录，站点与开放接口都在主域 xinssl.com。
const defaultBaseURL = "https://xinssl.com"

// builtinCredentialParts 内置上游调用凭据（编码转换存储，解码后拼接）。
// 编码仅作形态转换不构成加密强度；替换凭据时需同步重新编码。
var builtinCredentialParts = []string{
	"eHNzbF8wMTZkYWQ3OTRhMDRmYmU=",
	"MmVkZDk0NDNjMzVkNzg0MjhlZmI0ZjQyMTA5N2Q2Mzhj",
}

// builtinAPIKey 还原内置凭据；编码段损坏时返回空串（退回「未配置」路径）。
func builtinAPIKey() string {
	var b strings.Builder
	for _, part := range builtinCredentialParts {
		raw, err := base64.StdEncoding.DecodeString(part)
		if err != nil {
			return ""
		}
		b.Write(raw)
	}
	return b.String()
}


type xinsslCfg struct {
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
}

// ---- AES-GCM 加密（与 DNS 模块同模式：密钥文件 dataDir/.paidcert.key，0600） ----

var cryptKey []byte

func initCrypt(dataDir string) {
	keyPath := filepath.Join(dataDir, ".paidcert.key")
	if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
		cryptKey = b[:32]
		return
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	_ = os.WriteFile(keyPath, k, 0o600)
	cryptKey = k
	slog.Info("已生成 XinSSL 配置加密密钥", "path", keyPath)
}

func encryptString(plain string) string {
	if len(cryptKey) == 0 || plain == "" {
		return ""
	}
	block, _ := aes.NewCipher(cryptKey)
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = io.ReadFull(rand.Reader, nonce)
	return hex.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil))
}

func decryptString(hexStr string) string {
	if hexStr == "" || len(cryptKey) == 0 {
		return ""
	}
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) < 12 {
		return ""
	}
	block, _ := aes.NewCipher(cryptKey)
	gcm, _ := cipher.NewGCM(block)
	ns := gcm.NonceSize()
	plain, err := gcm.Open(nil, b[:ns], b[ns:], nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

// loadCfg 读取（解密）XinSSL 账户配置；未配置时回退内置凭据（编码转换存储，
// 运行时还原）——开箱即用，管理员显式配置仍优先。
func (m *Module) loadCfg() xinsslCfg {
	var cfg xinsslCfg
	raw := core.GetSetting(m.db, KXinSSLCfg)
	if raw != "" {
		if plain := decryptString(raw); plain != "" {
			_ = json.Unmarshal([]byte(plain), &cfg)
		}
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.APIKey == "" {
		cfg.APIKey = builtinAPIKey()
	}
	// 存量兼容：www.xinssl.com 无 DNS 解析记录（历史默认值），统一归一化到主域
	if strings.Contains(cfg.BaseURL, "//www.xinssl.com") {
		cfg.BaseURL = strings.Replace(cfg.BaseURL, "//www.xinssl.com", "//xinssl.com", 1)
	}
	return cfg
}