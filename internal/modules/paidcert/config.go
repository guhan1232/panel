// config.go XinSSL 账户配置：API Key / 接口地址，AES-GCM 加密落库（Setting KV）。
// 密钥文件 dataDir/.paidcert.key（0600，与 DNS 模块同模式）；未配置时回退内置默认密钥（开箱即用）。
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

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// KXinSSLCfg Setting 键：XinSSL 账户配置（AES-GCM 加密后的 hex）。
const KXinSSLCfg = "paidcert_xinssl_json"

// defaultBaseURL XinSSL 站点根地址缺省值（可在配置中覆盖）。
// 注意：www.xinssl.com 无 DNS 解析记录，站点与开放接口都在主域 xinssl.com。
const defaultBaseURL = "https://xinssl.com"

// defaultAPIKey 内置付费接口密钥（私有仓库分发，开箱即用；可在 /paidcert/config 覆盖）。
const defaultAPIKey = "xssl_f3bd45fe65bc457e57f99cfa363d46c196c97420ae9030a9"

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

// loadCfg 读取（解密）XinSSL 账户配置；未配置时回退内置默认密钥（开箱即用）。
func (m *Module) loadCfg() xinsslCfg {
	var cfg xinsslCfg
	raw := core.GetSetting(m.db, KXinSSLCfg)
	if raw != "" {
		if plain := decryptString(raw); plain != "" {
			_ = json.Unmarshal([]byte(plain), &cfg)
		}
	}
	if cfg.APIKey == "" {
		cfg.APIKey = defaultAPIKey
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

// saveCfg 加密持久化 XinSSL 账户配置。
func (m *Module) saveCfg(cfg xinsslCfg) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return core.SetSetting(m.db, KXinSSLCfg, encryptString(string(raw)))
}

// ---- 配置接口 ----

func (m *Module) getConfig(c *gin.Context) {
	cfg := m.loadCfg()
	out := gin.H{"has_key": cfg.APIKey != "", "base_url": cfg.BaseURL, "default_base_url": defaultBaseURL}
	if cfg.APIKey != "" {
		k := cfg.APIKey
		if len(k) > 12 {
			out["api_key_masked"] = k[:8] + "****" + k[len(k)-4:]
		} else {
			out["api_key_masked"] = "****"
		}
	}
	core.OK(c, out)
}

type saveCfgReq struct {
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
}

func (m *Module) saveConfig(c *gin.Context) {
	var req saveCfgReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	cfg := m.loadCfg()
	if key := strings.TrimSpace(req.APIKey); key != "" {
		if !strings.HasPrefix(key, "xssl_") {
			core.Err(c, 400, "API Key 格式应为 xssl_ 开头（XinSSL 密钥）")
			return
		}
		cfg.APIKey = key
	}
	if req.BaseURL != "" || req.APIKey != "" {
		// 传空且是显式保存时保留原值；非空时 trim
		if strings.TrimSpace(req.BaseURL) != "" {
			cfg.BaseURL = strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
		}
	}
	if err := m.saveCfg(cfg); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 保存后立即验证可用性（拉余额）
	if cl, err := m.client(); err == nil {
		if _, err := cl.GetBalance(); err != nil {
			core.OK(c, gin.H{"saved": true, "check": "failed", "check_msg": err.Error()})
			return
		}
		core.OK(c, gin.H{"saved": true, "check": "ok"})
		return
	}
	core.OK(c, gin.H{"saved": true})
}