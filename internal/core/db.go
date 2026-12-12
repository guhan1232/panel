package core

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Version 面板版本号。
var Version = "0.42.0" // 编译时由 -ldflags "-X ...core.Version=<tag>" 注入（CNB tag 构建驱动面板在线升级）

// Setting 表的保留键（各模块共享的 JSON 配置）。
const (
	KNotifyEmail    = "notify_email_json"
	KNotifyWebhook  = "notify_webhook_json"
	KMysqlCfg       = "dbmgr_mysql_json"
	KPgCfg          = "dbmgr_pg_json"
	KS3Cfg          = "objectstore_s3_json"
	KNodeToken      = "nodes_token"
	KApiToken       = "openapi_token" // 开放 API / MCP Token（空 = 未启用）
	KMcpToken       = "mcp_token"    // MCP Server 专用 Token（与开放 API Token 相互独立）
	KAppSourceURL   = "appstore_source_url"
	KPanelTLSBinding = "panel_tls_binding" // CLOUD-18：面板 HTTPS 当前绑定的证书主域（权威记录）
	KAppSourceCache = "appstore_source_cache"
	KAppSources     = "appstore_sources_v2" // 软件商店多仓库源（JSON 数组，含每源清单缓存）
	KGithubAccel    = "appstore_github_accel" // GitHub 加速前缀（ghproxy 风格，空=不启用回退内置加速源）
	KUpgradeURL     = "upgrade_manifest_url" // 面板在线自升级清单地址（JSON）
	KPanelName      = "panel_name"           // 自定义面板名称（空 = 默认「云枢面板」）
	KSessionPolicy  = "session_auto_kick"    // 在线会话自动踢出策略（JSON：不登录/不在线超时分钟，0=不启用）

	KCdnKey = "cdn_hscdn_key" // 恒枢云 SCDN API 密钥（AES-GCM 加密后的 hex，空 = 未配置 CDN）
	KUiBg   = "ui_bg_json"    // 全局背景配置（mode: none|url|upload；upload 文件落 data/bg/）

	KNavHidden = "ui_nav_hidden_json" // 侧边栏隐藏的功能模块（JSON 字符串数组，存路由 path）

	KAIConfig    = "ai_config_json"    // AI 大模型接入配置（OpenAI 兼容协议，漏洞扫描等模块共用）
	KVulnScanCfg = "vulnscan_cfg_json" // 漏洞扫描自动扫描配置（开关/频率/上次自动扫描时间）

	KVirtCfg = "virt_cfg_json" // 虚拟化自定义配置（各入口门槛/同装分档/预留/存储目录，internal/modules/virt）

	// 新建站点默认页面模板（internal/modules/website）：自定义内容优先写入，
	// 空串 = 使用内置默认占位模板（404 已接入腾讯公益 404）。
	KSiteTplIndexHTML = "site_tpl_index_html"
	KSiteTpl404HTML   = "site_tpl_404_html"

	// 第三方 OAuth 登录（internal/auth/oauth.go）：提供商配置（明文 JSON）、
	// client_secret（AES-GCM 加密后的 hex JSON）与全局策略（自动注册/默认角色）。
	KOAuthProviders = "oauth_providers_json"
	KOAuthSecrets   = "oauth_secrets_json"
	KOAuthGlobal    = "oauth_global_json"

	// 移动 APP（docs/APP.md §7）：对外地址、APK 分发与自更新检查。
	KAppPublicURL    = "app_public_url"    // 面板对外访问地址（扫码登录 qr_text 的 host；空 = 自动推导）
	KAppApkURL       = "app_apk_url"       // Android APK 下载地址（APP 自更新 + 设置页下载入口）
	KAppLatestVer    = "app_latest_version" // APP 最新版本号（与 /api/app/check-update 比对）
	KAppReleaseNotes = "app_release_notes"  // APP 最新版更新说明
	KAppApkSha256    = "app_apk_sha256"    // APP 更新包 SHA256（下载后校验，防篡改/防错包）
)

// GetSetting 读取一个 KV 配置（不存在返回空串）。
func GetSetting(db *gorm.DB, key string) string {
	var s Setting
	if err := db.Where("`key` = ?", key).First(&s).Error; err != nil {
		return ""
	}
	return s.Value
}

// loopbackSecret MCP 工具内部回环调用的进程级随机标记（B9）。
// 固定值 "1" 会被同机反向代理后的外部请求伪造（所有请求来源都是 127.0.0.1）；
// 改为每次启动随机生成，仅进程内可见，外部无法猜出。
var (
	loopbackOnce   sync.Once
	loopbackSecret string
)

// LoopbackSecret 返回进程级随机回环标记（首次调用时生成，生命周期内不变）。
func LoopbackSecret() string {
	loopbackOnce.Do(func() {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		loopbackSecret = hex.EncodeToString(b)
	})
	return loopbackSecret
}

// SetSetting 写入一个 KV 配置。
func SetSetting(db *gorm.DB, key, value string) error {
	return db.Save(&Setting{Key: key, Value: value}).Error
}

type User struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Username   string    `gorm:"uniqueIndex;size:64" json:"username"`
	Password   string    `json:"-"`                                 // bcrypt 哈希
	Role       string    `gorm:"size:16;default:admin" json:"role"` // admin | operator | viewer
	Disabled   bool      `json:"disabled"`
	TOTPSecret string    `json:"-"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Session struct {
	Token        string    `gorm:"primaryKey;size:64" json:"token"`
	UserID       uint      `json:"user_id"`
	IP           string    `gorm:"size:64" json:"ip"`
	UA           string    `gorm:"size:512" json:"ua"`
	Client       string    `gorm:"size:16;default:web" json:"client"` // web | app（APP 会话走 Bearer，30 天滑动续期）
	DeviceName   string    `gorm:"size:128" json:"device_name"`       // APP 登录时的设备名（机型）
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
	LastActiveAt time.Time `json:"last_active_at"` // 最后在线（鉴权时节流写入；自动踢出策略的「不在线」判定基准）
}

// TerminalLog Web 终端命令行记录（按回车逐条落库）。
type TerminalLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Username  string    `gorm:"size:64;index" json:"username"`
	Line      string    `gorm:"size:512" json:"line"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

type Setting struct {
	Key   string `gorm:"primaryKey;size:64" json:"key"`
	Value string `json:"value"`
}

// OAuthIdentity 面板账号与第三方 OAuth 身份（provider + subject 唯一）的绑定关系。
type OAuthIdentity struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"user_id"`
	Provider  string    `gorm:"size:32;uniqueIndex:idx_oauth_provider_subject" json:"provider"` // github | gitee | google | oidc
	Subject   string    `gorm:"size:128;uniqueIndex:idx_oauth_provider_subject" json:"subject"` // 提供商侧用户唯一 ID
	Username  string    `gorm:"size:128" json:"username"`                                       // 提供商侧显示名（登录页提示用）
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OpenDB 打开面板 SQLite 数据库（纯 Go 驱动，CGO_ENABLED=0 可编译），并自动迁移核心表。
// D2：DSN 级 PRAGMA（busy_timeout/synchronous/journal_mode 对池中所有连接生效）。
// C2（NET-OPT P1-4）：WAL 已允许并发读 + 单写，连接池从 1 放宽到 4——
// 读请求不再排队等写；写仍由 SQLite 自身写锁 + busy_timeout(5000) 兜底串行化。
// 字面上的读写分池需要给全部模块重接 *gorm.DB，在本面板的 QPS 下收益不成比例，
// 故用"放大池 + WAL"达成同一目标（并发读不阻塞）。
func OpenDB(dataDir string) (*gorm.DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(dataDir, "panel.db") +
		"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(4)
	sqlDB.SetMaxIdleConns(4)
	if err := db.AutoMigrate(&User{}, &Session{}, &Setting{}, &TerminalLog{}, &OAuthIdentity{}); err != nil {
		return nil, err
	}
	// 审计日志已改为文件存储（data/audit/*.log，保留 7 天）；清理旧数据库表释放空间
	if err := db.Exec("DROP TABLE IF EXISTS audit_logs;").Error; err != nil {
		return nil, err
	}
	return db, nil
}
