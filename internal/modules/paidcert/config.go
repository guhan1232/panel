// config.go XinSSL 账户配置：API Key / 接口地址，AES-GCM 加密落库（Setting KV）。
// 密钥文件 dataDir/.paidcert.key（0600，与 DNS 模块同模式）。
// CLOUD-01：不再内置共享计费 API 密钥——编译常量不受 AES-GCM 保护且随二进制分发，
// 配置缺失时 client() 明确报错引导管理员配置，而非静默回退共享凭据。
package paidcert

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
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

// loadCfg 读取（解密）XinSSL 账户配置；未配置时 APIKey 为空——client() 会
// 明确报错引导管理员配置（CLOUD-01：不再回退内置共享凭据，编译常量随二进制
// 分发不受 AES-GCM 保护）。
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
	// 存量兼容：www.xinssl.com 无 DNS 解析记录（历史默认值），统一归一化到主域
	if strings.Contains(cfg.BaseURL, "//www.xinssl.com") {
		cfg.BaseURL = strings.Replace(cfg.BaseURL, "//www.xinssl.com", "//xinssl.com", 1)
	}
	return cfg
}