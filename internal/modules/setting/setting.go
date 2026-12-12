// Package setting 系统设置：面板信息、修改管理员密码。
package setting

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/archive"
	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/modules/cert"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

type Module struct {
	db             *gorm.DB
	cfg            *config.Config
	cert           *cert.Module
	restoreCommand func(string, time.Duration, string, ...string) (string, int, error)
	upProgress     upgradeProgressState // 在线自升级任务进度（内存态，重启后自然清零）
	// restartHook 证书应用后的重启动作（nil=默认 systemctl/自重启）；测试注入 no-op，
	// 避免测试进程被 syscall.Exec 真正替换（Linux CI 上 exec 会替换测试二进制）。
	restartHook func()
}

func New(db *gorm.DB, cfg *config.Config, certMod *cert.Module) *Module {
	return &Module{db: db, cfg: cfg, cert: certMod}
}

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/setting")
	g.GET("/info", m.info)
	g.POST("/password", m.changePassword)
	g.POST("/profile", m.changeUsername)
	g.POST("/panel-restore", m.panelRestore)
	g.GET("/panel-restore/status/:id", m.panelRestoreStatus)
	g.POST("/panel-restore/rollback", m.panelRestoreRollback)
	g.POST("/upgrade/check", m.upgradeCheck)
	g.POST("/upgrade/apply", m.upgradeApply)
	g.GET("/upgrade/progress", m.upgradeProgress)
	// 移动 APP（docs/APP.md §7 F3）：对外地址 / APK 分发 / 自更新元数据
	g.GET("/app-config", m.appConfigGet)
	g.POST("/app-config", m.appConfigSet)
	// HTTPS 证书（内置中间 CA / 自定义中间 CA / Let's Encrypt）
	g.GET("/tls/status", m.tlsStatus)
	g.POST("/tls/apply", m.tlsApply)
	// 自定义面板名称（admin 可改；brand 为匿名可读的公开端点，见 main.go）
	g.GET("/name", m.panelNameGet)
	g.POST("/name", m.panelNameSet)
	g.POST("/bg", m.bgSet)
	g.POST("/bg-upload", m.bgUpload)
	g.DELETE("/bg", m.bgClear)
	// 侧边栏功能开关（隐藏导航项；登录会话可读，仅 admin 可改）
	g.GET("/nav", m.navHiddenGet)
	g.POST("/nav", m.navHiddenSet)
}

// RegisterTokenAdmin 开放 API Token 管理（与 MCP Token 相互独立，鉴权规则见 internal/auth/apitoken.go）。
func (m *Module) RegisterTokenAdmin(admin gin.IRouter) {
	admin.GET("/setting/api-token", m.apiTokenGet)
	admin.POST("/setting/api-token", m.apiTokenGen)
	admin.PUT("/setting/api-token", m.apiTokenPermUpdate)
	admin.DELETE("/setting/api-token", m.apiTokenClear)
}

// RegisterAdmin 管理员专属接口。面板备份包含 panel.db（明文会话/API Token）、config.yaml
// （安全入口与本地加密密钥）与托管证书，任何非 admin 角色都不可获取；
// 用 POST 而非 GET，避免浏览器预加载/缓存与第三方页面直接引用触发下载。
func (m *Module) RegisterAdmin(admin gin.IRouter) {
	admin.POST("/setting/panel-backup", m.panelBackup)
}

// ---- 开放 API Token 管理 ----

func (m *Module) apiTokenGet(c *gin.Context) {
	rec := auth.APITokenRecOf(m.db)
	if rec == nil {
		core.OK(c, gin.H{"enabled": false, "token": "", "mode": "full", "scopes": []string{}, "readonly": false, "scopes_known": auth.ScopesKnown})
		return
	}
	scopes := rec.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	// B6：Token 仅存哈希，GET 不再回显明文（生成时展示一次）；hashed 提示前端显示占位文案
	core.OK(c, gin.H{"enabled": true, "token": rec.Token, "hashed": rec.TokenHash != "" && rec.Token == "", "mode": rec.Mode, "scopes": scopes, "readonly": rec.ReadOnly, "scopes_known": auth.ScopesKnown})
}

func (m *Module) apiTokenGen(c *gin.Context) {
	var p auth.PermInput
	_ = c.ShouldBindJSON(&p)
	rec, err := auth.BuildPerm(&p)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		core.Err(c, 500, "生成 Token 失败")
		return
	}
	rec.Token = hex.EncodeToString(b)
	if err := auth.SaveTokenRecord(m.db, rec); err != nil {
		core.Err(c, 500, "保存 Token 失败")
		return
	}
	slog.Info("开放 API Token 已生成", "by", c.GetString("user"), "mode", rec.Mode, "readonly", rec.ReadOnly)
	core.OK(c, gin.H{"enabled": true, "token": rec.Token, "mode": rec.Mode, "scopes": rec.Scopes, "readonly": rec.ReadOnly, "scopes_known": auth.ScopesKnown})
}

func (m *Module) apiTokenPermUpdate(c *gin.Context) {
	rec := auth.APITokenRecOf(m.db)
	if rec == nil {
		core.Err(c, 400, "尚未启用开放 API Token")
		return
	}
	var p auth.PermInput
	if err := c.ShouldBindJSON(&p); err != nil {
		core.BindErr(c, err)
		return
	}
	perm, err := auth.BuildPerm(&p)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	rec.Mode, rec.Scopes, rec.ReadOnly = perm.Mode, perm.Scopes, perm.ReadOnly
	if err := auth.SaveTokenRecord(m.db, rec); err != nil {
		core.Err(c, 500, "保存权限失败")
		return
	}
	slog.Info("开放 API Token 权限已更新", "by", c.GetString("user"), "mode", rec.Mode, "readonly", rec.ReadOnly)
	core.OK(c, gin.H{"enabled": true, "token": rec.Token, "hashed": rec.TokenHash != "" && rec.Token == "", "mode": rec.Mode, "scopes": rec.Scopes, "readonly": rec.ReadOnly, "scopes_known": auth.ScopesKnown})
}

func (m *Module) apiTokenClear(c *gin.Context) {
	if err := core.SetSetting(m.db, core.KApiToken, ""); err != nil {
		core.Err(c, 500, "禁用失败")
		return
	}
	slog.Info("开放 API Token 已禁用", "by", c.GetString("user"))
	core.OK(c, gin.H{"enabled": false})
}

// ---- HTTPS 证书管理 ----

// tlsStatus 当前 TLS 配置与证书有效期。
func (m *Module) tlsStatus(c *gin.Context) {
	out := gin.H{
		"tls":       m.cfg.Server.TLS.Enabled,
		"listen":    m.cfg.Server.Listen,
		"has_cert":  m.cfg.Server.TLS.Cert != "",
		"has_ca":    true,
		"ca_source": "builtin",
		"acme_ip":   gin.H{"supported": true, "reason": "填 IP 即签发 Let's Encrypt 短期证书（约 6 天有效），签发后面板自动续期无需人工干预；签发走 HTTP-01 验证需 80 端口外网可达"},
	}
	// 面板 HTTPS 正在使用的公共 CA 托管证书（自动续期状态；测试用零值 Module 无 cert 模块，需判空）
	if m.cert != nil {
		if pc := m.cert.PanelManagedCert(); pc != nil {
			out["acme_managed"] = gin.H{
				"domain": pc.Domain, "not_after": pc.NotAfter.Format("2006-01-02"),
				"days_left": pc.DaysLeft, "auto_renew": true,
			}
		}
	}
	// CA 是否已就位
	caDir := filepath.Join(m.cfg.DataDir, "certs", "ca")
	if data, err := os.ReadFile(filepath.Join(caDir, "ca.crt")); err == nil {
		if _, err2 := os.Stat(filepath.Join(caDir, "ca.key")); err2 == nil {
			out["has_ca"] = true
			builtinCert, _, certErr := selfcert.BuiltinCA(selfcert.BuiltinPanelCA)
			if certErr != nil || !bytes.Equal(data, builtinCert) {
				out["ca_source"] = "custom"
			}
		}
	}
	// 当前证书有效期
	if m.cfg.Server.TLS.Cert != "" {
		out["cert_path"] = m.cfg.Server.TLS.Cert
		out["key_path"] = m.cfg.Server.TLS.Key
		if m.db != nil {
			if mode := core.GetSetting(m.db, "tls_panel_mode"); mode != "" {
				out["cert_source"] = mode
			}
		}
		if data, err := os.ReadFile(m.cfg.Server.TLS.Cert); err == nil {
			if subject, notAfter, err := selfcert.Inspect(data); err == nil {
				out["cert_subject"] = subject
				out["cert_not_after"] = notAfter.Format("2006-01-02")
			}
		}
	} else {
		// 未配置路径时检查默认证书位置
		def := filepath.Join(m.cfg.DataDir, "certs", "panel.crt")
		if data, err := os.ReadFile(def); err == nil {
			if subject, notAfter, err := selfcert.Inspect(data); err == nil {
				out["cert_subject"] = subject
				out["cert_not_after"] = notAfter.Format("2006-01-02")
			}
		}
	}
	core.OK(c, out)
}

// tlsApply 签发/配置面板 HTTPS 证书。四种模式：
//   - builtin：使用内置面板中间 CA，有效期跟随 CA。
//   - ca：使用自定义中间 CA，有效期跟随 CA。
//   - acme：公共免费 CA（Let's Encrypt）签发域名或 IP 证书（HTTP-01，需 80 端口与域名解析）。
//     IP 证书为 shortlived 短期证书（约 6 天），签发后面板自动续期（免重启热生效）。
//   - upload：自行上传现成证书对（叶子证书 + 私钥 PEM，商业证书/自有 CA 均可），
//     WriteCertPair 做配对校验，失败即拒绝不留半套状态。
//
// extra_ips/extra_dns：显式指定的访问地址写入 SAN。成功后写 config.yaml 并自动重启面板。
func (m *Module) tlsApply(c *gin.Context) {
	var req struct {
		Mode     string   `binding:"required,oneof=builtin ca acme upload"`
		CACert   string   `json:"ca_cert"` // PEM 文本（mode=ca 时必填，除非已保存过 CA）
		CAKey    string   `json:"ca_key"`
		CertPEM  string   `json:"cert_pem"` // mode=upload：叶子证书 PEM
		KeyPEM   string   `json:"key_pem"`  // mode=upload：私钥 PEM
		ExtraIPs []string `json:"extra_ips"`
		ExtraDNS []string `json:"extra_dns"`
		// acme 专用
		AcmeDomain string `json:"acme_domain"`
		AcmeEmail  string `json:"acme_email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	panelDir := filepath.Join(m.cfg.DataDir, "certs", "panel")
	var certPEM, keyPEM []byte

	if req.Mode == "acme" {
		// 公共免费 CA（Let's Encrypt）：域名必须已解析到本服务器（HTTP-01 占 80）；也可直接填公网 IP
		dom := strings.TrimSpace(req.AcmeDomain)
		if dom == "" {
			core.Err(c, 400, "请填写要签发的域名或 IP")
			return
		}
		certPath, keyPath, err := m.acmeIssue(dom, strings.TrimSpace(req.AcmeEmail))
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		if certPEM, err = os.ReadFile(certPath); err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		if keyPEM, err = os.ReadFile(keyPath); err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		m.writePanelCertAndRestart(certPEM, keyPEM, panelDir, "acme")
		core.OK(c, gin.H{"ok": true, "restarting": true, "mode": "acme"})
		return
	}

	if req.Mode == "upload" {
		// 自行上传现成证书对：先显式配对校验（X509KeyPair）——失配/无法解析直接 400
		// 反馈用户，不落盘不重启；落盘环节的成对校验由 WriteCertPair 二次兜底。
		certPEM = []byte(req.CertPEM)
		keyPEM = []byte(req.KeyPEM)
		if len(bytes.TrimSpace(certPEM)) == 0 || len(bytes.TrimSpace(keyPEM)) == 0 {
			core.Err(c, 400, "请同时提供证书（PEM）与私钥（PEM）")
			return
		}
		if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
			core.Err(c, 400, "证书与私钥配对校验失败："+err.Error())
			return
		}
		m.writePanelCertAndRestart(certPEM, keyPEM, panelDir, "upload")
		core.OK(c, gin.H{"ok": true, "restarting": true, "mode": "upload"})
		return
	}

	// 显式指定的 SAN（公网 IP / 域名）
	ips := selfcert.PublicIPs()
	for _, s := range req.ExtraIPs {
		if ip := net.ParseIP(strings.TrimSpace(s)); ip != nil {
			ips = append(ips, ip)
		}
	}
	hostnames := []string{}
	for _, s := range req.ExtraDNS {
		if s = strings.TrimSpace(s); s != "" {
			hostnames = append(hostnames, s)
		}
	}

	var err error
	if req.Mode == "builtin" {
		certPEM, keyPEM, err = selfcert.IssueFromBuiltinCA(selfcert.BuiltinPanelCA, "clupanel-panel", ips, hostnames, x509.ExtKeyUsageServerAuth)
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
	} else if req.Mode == "ca" {
		caDir := filepath.Join(m.cfg.DataDir, "certs", "ca")
		caCertPath, caKeyPath := filepath.Join(caDir, "ca.crt"), filepath.Join(caDir, "ca.key")
		// 优先使用本次上传的 CA；否则复用已保存的
		if req.CACert != "" && req.CAKey != "" {
			if err := os.MkdirAll(caDir, 0o700); err != nil {
				core.Err(c, 500, err.Error())
				return
			}
			if err := os.WriteFile(caCertPath, []byte(req.CACert), 0o644); err != nil {
				core.Err(c, 500, err.Error())
				return
			}
			if err := os.WriteFile(caKeyPath, []byte(req.CAKey), 0o600); err != nil {
				core.Err(c, 500, err.Error())
				return
			}
		}
		caCertPEM, err := os.ReadFile(caCertPath)
		if err != nil {
			core.Err(c, 400, "请先上传中间 CA 证书与私钥")
			return
		}
		caKeyPEM, err := os.ReadFile(caKeyPath)
		if err != nil {
			core.Err(c, 400, "请先上传中间 CA 私钥")
			return
		}
		certPEM, keyPEM, err = selfcert.IssueFromCA(caCertPEM, caKeyPEM, ips, hostnames)
		if err != nil {
			core.Err(c, 400, err.Error())
			return
		}
	}

	m.writePanelCertAndRestart(certPEM, keyPEM, panelDir, req.Mode)
	core.OK(c, gin.H{"ok": true, "restarting": true, "mode": req.Mode})
}

// AcmeEmailDefault LE 注册邮箱默认值（仅用于到期提醒，需合法邮箱格式）：填了透传；
// 域名场景 admin@域名；IP 场景无域名可挂，用保留域 panel.local 占位。
// 导出供首启自动签发（cmd/server）与设置页签发共用。
func AcmeEmailDefault(domain, email string) string {
	if email != "" {
		return email
	}
	if net.ParseIP(domain) != nil {
		return "admin@panel.local"
	}
	return "admin@" + domain
}

// acmeIssue 用公共免费 CA（Let's Encrypt，HTTP-01）给域名或 IP 签发证书，返回证书/私钥路径。
// 前提：域名已解析到本服务器公网 IP（或直接填公网 IP），且 80 端口可从外网访问（面板不占 80；
// nginx 占 80 时由 cert 模块签发路径统一临时让位）。IP 证书为 LE shortlived 短期证书（约 6 天），
// 签发标记 panel_tls，后续自动续期免重启热生效。
func (m *Module) acmeIssue(domain, email string) (string, string, error) {
	isIP := net.ParseIP(domain) != nil
	dir, err := m.cert.IssuePublicCert(domain, AcmeEmailDefault(domain, email))
	if err != nil {
		if isIP {
			return "", "", fmt.Errorf("公共 CA 签发失败（IP 证书走 HTTP-01 验证，确认 80 端口外网可达且未被占用）: %w", err)
		}
		return "", "", fmt.Errorf("公共 CA 签发失败（确认域名已解析到本服务器且 80 端口外网可达）: %w", err)
	}
	return filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem"), nil
}

// SyncPanelCert ACME 续期成功后的面板证书回写（cert 模块 panelHook 调用）：把续期出的新
// 证书写到 config 中当前生效的证书路径（首启兜底 Ensure 路径 / 设置页签发路径均可被续期
// 覆盖），TLS 握手按 mtime 动态加载，无需重启即生效。仅落盘不改配置不重启
//（首次签发仍走 writePanelCertAndRestart 完成配置写入与面板重启）。config 未配置路径时
// 回退默认 data/certs/panel/panel.crt。
func (m *Module) SyncPanelCert(certPEM, keyPEM []byte) {
	certPath := strings.TrimSpace(m.cfg.Server.TLS.Cert)
	keyPath := strings.TrimSpace(m.cfg.Server.TLS.Key)
	if certPath == "" || keyPath == "" {
		panelDir := filepath.Join(m.cfg.DataDir, "certs", "panel")
		certPath, keyPath = filepath.Join(panelDir, "panel.crt"), filepath.Join(panelDir, "panel.key")
	}
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		slog.Error("面板证书续期回写：创建目录失败", "dir", filepath.Dir(certPath), "err", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		slog.Error("面板私钥续期回写：创建目录失败", "dir", filepath.Dir(keyPath), "err", err)
		return
	}
	// SEC-10：成对发布——配对校验 + 失败回滚，绝不留下 cert/key 失配的落盘状态
	//（热加载会沿用已加载证书，但重启后读盘就是失配对）。
	if err := selfcert.WriteCertPair(certPath, keyPath, certPEM, keyPEM); err != nil {
		slog.Error("面板证书续期回写失败", "cert", certPath, "err", err)
		return
	}
	slog.Info("面板 HTTPS 证书已自动续期并回写（免重启生效）", "cert", certPath)
}

// writePanelCertAndRestart 落盘证书 → 写 config.yaml → 异步重启面板。
func (m *Module) writePanelCertAndRestart(certPEM, keyPEM []byte, panelDir, mode string) {
	if err := os.MkdirAll(panelDir, 0o700); err != nil {
		slog.Error("创建证书目录失败", "err", err)
		return
	}
	certPath := filepath.Join(panelDir, "panel.crt")
	keyPath := filepath.Join(panelDir, "panel.key")
	// SEC-10：成对发布（配对校验 + 失败回滚）；证书落盘失败不得继续写配置/重启
	if err := selfcert.WriteCertPair(certPath, keyPath, certPEM, keyPEM); err != nil {
		slog.Error("写面板证书对失败", "err", err)
		return
	}
	m.cfg.Server.TLS.Enabled = true
	m.cfg.Server.TLS.Cert = certPath
	m.cfg.Server.TLS.Key = keyPath
	if err := m.cfg.Save(m.cfg.Path); err != nil {
		slog.Error("写入配置失败", "err", err)
		return
	}
	// 记录当前面板证书来源（builtin/ca/acme/upload），tlsStatus 展示用；测试 Module 无 db 时跳过
	if m.db != nil {
		core.SetSetting(m.db, "tls_panel_mode", mode)
	}
	slog.Info("HTTPS 证书已更新，准备重启面板", "mode", mode, "cert", certPath)
	if m.restartHook != nil {
		go m.restartHook()
		return
	}
	go func() {
		time.Sleep(800 * time.Millisecond)
		if _, _, err := execx.RunShell("setting:tls", 30*time.Second, "systemctl restart clupanel 2>/dev/null || systemctl restart hanyuxin 2>/dev/null || systemctl restart digong 2>/dev/null"); err != nil {
			slog.Warn("systemctl 重启不可用，改用 exec 自重启")
			exe, _ := os.Executable()
			if exePath, _ := filepath.Abs(exe); exePath != "" {
				_ = syscall.Exec(exePath, os.Args, os.Environ())
			}
		}
	}()
}

func (m *Module) info(c *gin.Context) {
	core.OK(c, gin.H{
		"panel_name":  m.panelName(),
		"version":     core.Version,
		"listen":      m.cfg.Server.Listen,
		"entrance_on": m.cfg.Server.Entrance != "",
		"tls":         m.cfg.Server.TLS.Enabled,
		"data_dir":    m.cfg.DataDir,
		"go_version":  runtime.Version(),
		"os":          runtime.GOOS,
		"arch":        runtime.GOARCH,
	})
}

// appConfigGet 移动 APP 配置读取（登录会话即可读；APP 设置页与更新检查共用）。
func (m *Module) appConfigGet(c *gin.Context) {
	core.OK(c, gin.H{
		"public_url":     core.GetSetting(m.db, core.KAppPublicURL),
		"apk_url":        core.GetSetting(m.db, core.KAppApkURL),
		"latest_version": core.GetSetting(m.db, core.KAppLatestVer),
		"release_notes":  core.GetSetting(m.db, core.KAppReleaseNotes),
		"sha256":         core.GetSetting(m.db, core.KAppApkSha256),
	})
}

// appConfigSet 移动 APP 配置写入（仅 admin）：对外地址、APK 下载地址、最新版本、更新说明。
func (m *Module) appConfigSet(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可修改 APP 配置")
		return
	}
	var req struct {
		PublicURL    string `json:"public_url"`
		ApkURL       string `json:"apk_url"`
		LatestVer    string `json:"latest_version"`
		ReleaseNotes string `json:"release_notes"`
		Sha256       string `json:"sha256"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	sets := []struct{ key, val string }{
		{core.KAppPublicURL, strings.TrimSpace(req.PublicURL)},
		{core.KAppApkURL, strings.TrimSpace(req.ApkURL)},
		{core.KAppLatestVer, strings.TrimSpace(req.LatestVer)},
		{core.KAppReleaseNotes, req.ReleaseNotes},
		{core.KAppApkSha256, strings.TrimSpace(req.Sha256)},
	}
	for _, s := range sets {
		if err := core.SetSetting(m.db, s.key, s.val); err != nil {
			core.Err(c, 500, err.Error())
			return
		}
	}
	slog.Info("APP 配置已更新", "ip", c.ClientIP())
	core.OK(c, gin.H{"ok": true})
}

func (m *Module) changePassword(c *gin.Context) {
	var req struct {
		Old string `binding:"required"`
		New string `binding:"required,min=8"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	// 密码强度：≥8 位且同时包含字母与数字
	hasLetter, hasDigit := false, false
	for _, ch := range req.New {
		switch {
		case ch >= '0' && ch <= '9':
			hasDigit = true
		case (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z'):
			hasLetter = true
		}
	}
	if !hasLetter || !hasDigit {
		core.Err(c, 400, "密码需包含字母和数字")
		return
	}
	uid := c.GetUint("uid")
	var u core.User
	if err := m.db.First(&u, uid).Error; err != nil {
		core.Err(c, 404, "用户不存在")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Old)) != nil {
		core.Err(c, 400, "原密码错误")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.New), bcrypt.DefaultCost)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := m.db.Model(&u).Update("password", string(hash)).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 初始凭据文件仅保留到用户首次改密，避免明文残留
	core.RemoveInitialAdminFile(m.cfg.DataDir)
	// 注销除当前会话外的所有会话
	cur := c.GetString("session")
	m.db.Where("user_id = ? AND token <> ?", uid, cur).Delete(&core.Session{})
	c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "密码已修改，其它会话已注销"})
}

// panelBackup 面板数据一键备份：SQLite VACUUM INTO 快照 + config.yaml + certs-managed 打包下载。
func (m *Module) panelBackup(c *gin.Context) {
	tmpDir, err := os.MkdirTemp("", "clupanel-backup-*")
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer os.RemoveAll(tmpDir)
	out := filepath.Join(tmpDir, "clupanel-panel-backup.zip")
	if err := m.packPanelData(c.Request.Context(), []string{"db", "config", "certs"}, out); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	name := "clupanel-backup-" + time.Now().Format("20060102-150405") + ".zip"
	c.FileAttachment(out, name)
}

// packPanelData 统一打包面板数据到暂存目录再压缩（条目名干净：panel.db/config.yaml/certs-managed/…）。
// items: db | config | certs 子集；out 为输出 zip 绝对路径。
func (m *Module) packPanelData(ctx context.Context, items []string, out string) error {
	stage, err := os.MkdirTemp("", "clupanel-pack-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, it := range items {
		switch it {
		case "db":
			snap := filepath.Join(stage, "panel.db")
			if err := m.db.Exec("VACUUM INTO ?", snap).Error; err != nil {
				return fmt.Errorf("数据库快照失败: %w", err)
			}
		case "config":
			data, err := os.ReadFile(m.cfg.Path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(stage, "config.yaml"), data, 0o600); err != nil {
				return err
			}
		case "certs":
			src := filepath.Join(m.cfg.DataDir, "certs-managed")
			dst := filepath.Join(stage, "certs-managed")
			if _, err := os.Stat(src); err == nil {
				if err := copyDirLocal(src, dst); err != nil {
					return err
				}
			} else if !os.IsNotExist(err) {
				return err
			}
			// ZipAt 不写空目录；用保留标记表达合法的空证书集合。
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dst, ".panel-backup"), nil, 0600); err != nil {
				return err
			}
		}
	}
	var tops []string
	entries, _ := os.ReadDir(stage)
	for _, e := range entries {
		tops = append(tops, filepath.Join(stage, e.Name()))
	}
	if err := archive.ZipAt(ctx, stage, tops, out); err != nil {
		return fmt.Errorf("打包失败: %w", err)
	}
	return nil
}

// copyDirLocal 递归拷贝目录（备份暂存用）。
func copyDirLocal(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// panelRestore 导入备份包并恢复：multipart 上传 zip（panel.db / config.yaml / certs-managed/）。
// items 指定恢复项（缺省全恢复）；恢复前自动留存当前数据为回滚点；由 setsid 脱离脚本执行替换与重启。
func (m *Module) panelRestore(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		core.BindErr(c, err)
		return
	}
	items := c.PostFormArray("items")
	if len(items) == 0 {
		items = []string{"db", "config", "certs"}
	}
	restoreDir, release, err := m.reserveRestore()
	if err != nil {
		core.Err(c, 409, err.Error())
		return
	}
	owned := false
	defer func() {
		if !owned {
			_ = os.RemoveAll(restoreDir)
			release()
		}
	}()
	zipPath := filepath.Join(restoreDir, "restore.zip")
	if err := c.SaveUploadedFile(file, zipPath); err != nil {
		core.Err(c, 500, "保存上传失败: "+err.Error())
		return
	}
	// 解包校验（防路径穿越由 archive.UnZip 处理；必含所选恢复项）
	checkDir := filepath.Join(restoreDir, "check")
	_ = os.RemoveAll(checkDir)
	if err := archive.UnZip(zipPath, checkDir); err != nil {
		_ = os.RemoveAll(restoreDir)
		core.Err(c, 400, "备份包解析失败: "+err.Error())
		return
	}
	if err := validatePanelRestore(checkDir, items, m.cfg); err != nil {
		core.Err(c, 400, err.Error())
		return
	}

	// 回滚点：当前数据打包留存
	rollbackZip, err := m.makeRollback(c, items)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}

	if err := m.launchRestore(restoreDir, items); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	owned = true // 脱离任务拥有 check/，HTTP 返回不得清理。
	slog.Info("面板恢复任务已受理", "items", strings.Join(items, ","), "rollback", filepath.Base(rollbackZip))
	core.OK(c, gin.H{"status": "accepted", "task": filepath.Base(restoreDir), "message": "恢复已受理，尚未完成；请查询任务状态", "rollback": filepath.Base(rollbackZip)})
}

// makeRollback 把当前面板数据打包为回滚点 zip（复用 packPanelData，条目名干净）。
func (m *Module) makeRollback(c *gin.Context, items []string) (string, error) {
	bakDir := filepath.Join(m.cfg.DataDir, "restore-rollback")
	if err := os.MkdirAll(bakDir, 0o700); err != nil {
		return "", err
	}
	rollbackZip := filepath.Join(bakDir, "restore-bak-"+time.Now().Format("20060102-150405")+".zip")
	if err := m.packPanelData(c.Request.Context(), items, rollbackZip); err != nil {
		return "", err
	}
	return rollbackZip, nil
}

// panelRestoreRollback 用最近一次回滚点恢复（同一恢复模板）。
func (m *Module) panelRestoreRollback(c *gin.Context) {
	bakDir := filepath.Join(m.cfg.DataDir, "restore-rollback")
	entries, err := os.ReadDir(bakDir)
	if err != nil || len(entries) == 0 {
		core.Err(c, 404, "没有可用的回滚点")
		return
	}
	latest := entries[0]
	for _, e := range entries {
		if e.Name() > latest.Name() {
			latest = e
		}
	}
	restoreDir, release, err := m.reserveRestore()
	if err != nil {
		core.Err(c, 409, err.Error())
		return
	}
	owned := false
	defer func() {
		if !owned {
			_ = os.RemoveAll(restoreDir)
			release()
		}
	}()
	checkDir := filepath.Join(restoreDir, "check")
	if err := archive.UnZip(filepath.Join(bakDir, latest.Name()), checkDir); err != nil {
		core.Err(c, 400, "回滚点解析失败: "+err.Error())
		return
	}
	// 回滚点包内 db 在顶层，config/certs 也在顶层
	items := []string{}
	itemFiles := map[string]string{"db": "panel.db", "config": "config.yaml", "certs": "certs-managed"}
	for _, it := range []string{"db", "config", "certs"} {
		if _, err := os.Stat(filepath.Join(checkDir, itemFiles[it])); err == nil {
			items = append(items, it)
		}
	}
	if err := validatePanelRestore(checkDir, items, m.cfg); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.launchRestore(restoreDir, items); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	owned = true
	core.OK(c, gin.H{"status": "accepted", "task": filepath.Base(restoreDir), "message": "回滚已受理（使用 " + latest.Name() + "），尚未完成"})
}

// ---- 面板在线自升级：产物走 CNB Release 附件（不受 git raw 100MiB 限制）----

type upgradeArchEntry struct {
	URL      string   `json:"url"`            // 主下载地址（旧字段，保持兼容）
	URLs     []string `json:"urls,omitempty"` // 备用地址列表（主地址失败依次回退）
	SHA256   string   `json:"sha256"`
	Encoding string   `json:"encoding,omitempty"` // "" | gzip（gzip 时下载内容自动解压后校验/安装）
}

// upgradeManifest 升级清单。发布在两处：
//  1. CNB Release 附件（大文件二进制，主域名 /-/releases/download/{tag}/{file} 匿名 302 可下载）
//  2. git raw main/release/upgrade-manifest.json（小文件不受 raw 100MiB 限制，老版本面板默认清单地址）
type upgradeManifest struct {
	Version   string                      `json:"version"`
	Notes     string                      `json:"notes"`
	Arch      map[string]upgradeArchEntry `json:"arch"`
	BinaryURL string                      `json:"binary_url"` // 旧格式兼容
	SHA256    string                      `json:"sha256"`     // 旧格式兼容
}

// upgradeCheck 从 CNB Release 清单检查面板新版本（按运行架构返回对应下载地址与 SHA256）。
func (m *Module) upgradeCheck(c *gin.Context) {
	url := core.GetSetting(m.db, core.KUpgradeURL)
	if url == "" {
		url = "https://cnb.cool/hanyuxin/panel/-/git/raw/main/release/upgrade-manifest.json"
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		core.OK(c, gin.H{"configured": true, "reachable": false, "err": err.Error(), "current": core.Version})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		core.OK(c, gin.H{"configured": true, "reachable": false, "err": fmt.Sprintf("清单地址 HTTP %d", resp.StatusCode), "current": core.Version})
		return
	}
	var mf upgradeManifest
	if err := json.NewDecoder(resp.Body).Decode(&mf); err != nil {
		core.OK(c, gin.H{"configured": true, "reachable": false, "err": "清单解析失败: " + err.Error(), "current": core.Version})
		return
	}
	goarch := runtime.GOARCH
	url = ""
	urls := []string{}
	sha := ""
	enc := ""
	if mf.Arch != nil {
		if a, ok := mf.Arch[goarch]; ok {
			url, sha, enc = a.URL, a.SHA256, a.Encoding
			if a.URL != "" {
				urls = append(urls, a.URL)
			}
			urls = append(urls, a.URLs...)
		}
	}
	if url == "" {
		url, sha = mf.BinaryURL, mf.SHA256 // 旧扁平清单兼容
		urls = append(urls, url)
	}
	core.OK(c, gin.H{
		"configured": true, "reachable": true,
		"current": core.Version, "remote": mf.Version,
		"arch": goarch, "binary_url": url, "urls": urls, "sha256": sha,
		"encoding": enc, "notes": mf.Notes,
		// 语义化比较：远端低于当前版本时不提示更新（防止误降级）
		"has_update": mf.Version != "" && versionNewer(mf.Version, core.Version),
	})
}

// gunzipIfNeeded 下载内容为 gzip（magic 1f 8b 或显式声明 encoding=gzip）时解压。
// 返回明文 reader 与关闭函数。
func gunzipIfNeeded(r io.Reader, enc string) (io.Reader, func(), error) {
	head := make([]byte, 2)
	n, err := io.ReadFull(r, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, nil, err
	}
	isGz := n == 2 && head[0] == 0x1f && head[1] == 0x8b
	combined := io.MultiReader(bytes.NewReader(head[:n]), r)
	if !isGz {
		if enc == "gzip" {
			return nil, nil, fmt.Errorf("manifest 声明 gzip 但内容不是 gzip 格式")
		}
		return combined, func() {}, nil
	}
	gz, err := gzip.NewReader(combined)
	if err != nil {
		return nil, nil, fmt.Errorf("gzip 解压失败: %v", err)
	}
	return gz, func() { gz.Close() }, nil
}

// ---- 在线升级进度（内存态；同一时刻仅允许一个任务，前端轮询 /upgrade/progress 渲染进度条） ----

// upgradeProgressState 自升级任务进度。stage 取值：
// download → verify → backup → replace → restart（面板即将重启）| done | error。
// percent 为整体百分比（0~100）；下载总量未知时为 -1，前端改以已下载字节量展示。
type upgradeProgressState struct {
	mu         sync.Mutex
	running    bool
	stage      string
	percent    int
	downloaded int64
	total      int64
	message    string
	err        string
}

// tryStart 抢占升级任务（互斥），成功时重置状态并进入 download 阶段。
func (p *upgradeProgressState) tryStart() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		return false
	}
	p.running = true
	p.stage = "download"
	p.percent = 0
	p.downloaded = 0
	p.total = 0
	p.message = ""
	p.err = ""
	return true
}

// isActive 是否有升级任务在进行（DATA-04：清理器与升级共享任务归属——
// .bak/.new 正被升级写入时，清理器让路并重新调度观察窗口）。
func (p *upgradeProgressState) isActive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

func (p *upgradeProgressState) set(stage string, percent int, message string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stage, p.percent, p.message = stage, percent, message
}

func (p *upgradeProgressState) setTotal(total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.total = total
	if total <= 0 {
		p.percent = -1 // 总量未知：前端展示已下载字节量而非百分比
	}
}

// addDownloaded 下载计数：下载阶段映射到整体 0~95%，后续校验/备份/替换在 96~100 推进。
func (p *upgradeProgressState) addDownloaded(n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.downloaded += n
	if p.total > 0 {
		percent := int(p.downloaded * 95 / p.total)
		if percent > 95 {
			percent = 95
		}
		if percent < 0 {
			percent = 0
		}
		p.percent = percent
	} else {
		p.percent = -1
	}
}

// fail 任务失败（running 复位，stage=error 供前端展示错误原因）。
func (p *upgradeProgressState) fail(err string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running = false
	p.stage = "error"
	p.err = err
}

// finish 进入终态阶段（restart/done）：running 复位、percent 置满。
func (p *upgradeProgressState) finish(stage, message string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.running = false
	p.stage = stage
	p.percent = 100
	p.message = message
}

func (p *upgradeProgressState) snapshot() gin.H {
	p.mu.Lock()
	defer p.mu.Unlock()
	return gin.H{
		"running": p.running, "stage": p.stage, "percent": p.percent,
		"downloaded": p.downloaded, "total": p.total,
		"message": p.message, "err": p.err,
	}
}

// progressBody 下载计数包装：统计原始（gzip 前）字节，与 HTTP Content-Length 口径一致。
type progressBody struct {
	r io.Reader
	p *upgradeProgressState
}

func (b *progressBody) Read(buf []byte) (int, error) {
	n, err := b.r.Read(buf)
	if n > 0 {
		b.p.addDownloaded(int64(n))
	}
	return n, err
}

type upgradeApplyReq struct {
	BinaryURL string   `json:"binary_url"` // 旧字段，兼容
	URLs      []string `json:"urls"`       // 回退地址列表
	SHA256    string   `json:"sha256"`
	Encoding  string   `json:"encoding"`
}

// upgradeApply 受理自升级：参数校验通过后异步执行（下载 → SHA256 校验 → 备份 → 原子替换 → 重启），
// 立即返回受理结果；进度通过 GET /upgrade/progress 轮询获取。
func (m *Module) upgradeApply(c *gin.Context) {
	var req upgradeApplyReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if len(req.URLs) == 0 && req.BinaryURL != "" {
		req.URLs = []string{req.BinaryURL}
	}
	if len(req.URLs) == 0 {
		core.Err(c, 400, "缺少下载地址")
		return
	}
	// B11：升级包哈希必填——远端清单与二进制同源且无独立签名，缺哈希等于放弃完整性校验
	if strings.TrimSpace(req.SHA256) == "" {
		core.Err(c, 400, "缺少 SHA256 校验和，拒绝升级（请在升级清单中提供 sha256）")
		return
	}
	// 下载地址仅允许 HTTPS，防降级为明文信道投递二进制；DATA-04：至少一条合法
	// 地址——全空白数组此前绕过校验，后台无候选失败时 lastErr 为 nil 会 panic。
	validURLs := 0
	for _, u := range req.URLs {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(u), "https://") {
			core.Err(c, 400, "升级包下载地址必须为 HTTPS: "+u)
			return
		}
		validURLs++
	}
	if validURLs == 0 {
		core.Err(c, 400, "未提供有效的升级包下载地址（全部为空白）")
		return
	}
	if !m.upProgress.tryStart() {
		core.Err(c, 409, "已有升级任务在进行中，请等待其完成后再试")
		return
	}
	go m.runUpgrade(req)
	core.OK(c, gin.H{"ok": true, "started": true})
}

// upgradeProgress GET /upgrade/progress：当前（或最近一次）自升级任务进度。
func (m *Module) upgradeProgress(c *gin.Context) {
	core.OK(c, m.upProgress.snapshot())
}

// runUpgrade 执行自升级任务（upgradeApply 受理后异步运行）：
// 多地址下载（gzip 自动解压）→ SHA256 校验 → 备份 → 原子替换 → 重启，全程更新进度。
func (m *Module) runUpgrade(req upgradeApplyReq) {
	tmp, err := os.CreateTemp("", "clupanel-upgrade-*")
	if err != nil {
		m.upProgress.fail(err.Error())
		return
	}
	defer tmp.Close()
	defer os.Remove(tmp.Name())

	m.upProgress.set("download", 0, "连接升级源…")
	// 多地址依次尝试：非 200 / 下载中断都切下一个
	var lastErr error
	downloaded := false
	for _, u := range req.URLs {
		if strings.TrimSpace(u) == "" {
			continue
		}
		err := func() error {
			client := &http.Client{Timeout: 10 * time.Minute}
			resp, err := client.Get(strings.TrimSpace(u))
			if err != nil {
				return fmt.Errorf("连接失败: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				return fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			if _, err := tmp.Seek(0, io.SeekStart); err != nil {
				return err
			}
			// DATA-04：重试下载前截断临时文件——只 Seek 不 Truncate 会让前次
			// 更长失败的包残留尾部，较短成功包永远过不了 SHA256 校验。
			if err := tmp.Truncate(0); err != nil {
				return err
			}
			m.upProgress.setTotal(resp.ContentLength)
			body, closer, err := gunzipIfNeeded(&progressBody{r: resp.Body, p: &m.upProgress}, req.Encoding)
			if err != nil {
				return err
			}
			defer closer()
			got_n, err := io.Copy(tmp, body)
			if err != nil {
				return fmt.Errorf("下载中断: %v", err)
			}
			if got_n < 1024 {
				return fmt.Errorf("下载内容过小（%d 字节），疑似无效二进制", got_n)
			}
			slog.Info("升级包下载完成", "url", u, "bytes", got_n)
			return nil
		}()
		if err == nil {
			downloaded = true
			break
		}
		lastErr = err
		slog.Warn("升级下载地址失败，尝试下一个", "url", u, "err", err.Error())
	}
	if !downloaded {
		// DATA-04：全空白地址在受理层已拒绝，这里 lastErr 正常非 nil；防御性判 nil。
		if lastErr != nil {
			m.upProgress.fail("下载失败: " + lastErr.Error())
		} else {
			m.upProgress.fail("下载失败: 无可用下载地址")
		}
		return
	}
	m.upProgress.set("verify", 96, "校验 SHA256…")
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		m.upProgress.fail(err.Error())
		return
	}
	h := sha256.New()
	size, err := io.Copy(h, tmp)
	if err != nil {
		m.upProgress.fail("校验失败: " + err.Error())
		return
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(req.SHA256)) {
		m.upProgress.fail("SHA256 校验失败: got " + got)
		return
	}
	n := size

	exe, err := os.Executable()
	if err != nil {
		m.upProgress.fail(err.Error())
		return
	}
	exePath, _ := filepath.Abs(exe)
	// 备份当前二进制（流式拷贝，避免把二进制整体读入内存——GOMEMLIMIT 64MiB 下 amd64 包约 100MB 会顶爆）
	m.upProgress.set("backup", 98, "备份当前二进制…")
	if err := copyFile(exePath, exePath+".bak", 0o755); err != nil {
		m.upProgress.fail("备份当前二进制失败: " + err.Error())
		return
	}
	// 赋权 + 原子替换（下载临时文件已完成下载与 SHA256 校验）
	m.upProgress.set("replace", 99, "写入并替换面板二进制…")
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		m.upProgress.fail(err.Error())
		return
	}
	if err := copyFile(tmp.Name(), exePath+".new", 0o755); err != nil {
		_ = os.Remove(exePath + ".new") // 半成品不留在盘上
		m.upProgress.fail("写入新二进制失败: " + err.Error())
		return
	}
	if err := os.Rename(exePath+".new", exePath); err != nil {
		_ = os.Remove(exePath + ".new") // rename 失败时 .new 仍残留在盘上
		m.upProgress.fail("替换二进制失败: " + err.Error())
		return
	}
	slog.Info("面板二进制已替换，准备重启", "from", core.Version, "size", n)
	m.upProgress.finish("restart", "升级包已就位，正在重启面板…")

	// 异步重启（systemd 环境由守护进程拉起；否则 exec 自身）
	time.Sleep(800 * time.Millisecond)
	if _, _, err := execx.RunShell("setting:upgrade", 30*time.Second, "systemctl restart clupanel 2>/dev/null || systemctl restart hanyuxin 2>/dev/null || systemctl restart digong 2>/dev/null"); err != nil {
		slog.Warn("systemctl 重启不可用，改用 exec 自重启")
		_ = syscall.Exec(exePath, os.Args, os.Environ())
	}
}

// ---- 升级残留自动清理 ----

// residualCleanupDelay 新版本启动后延迟多久清理升级残留（观察窗口）：
// 升级替换成功即重启，若新版本无法正常运行（崩溃循环起不来），此窗口内
// 备份文件仍在盘上可按回滚命令恢复；稳定运行窗口过后旧文件自动释放磁盘。
const residualCleanupDelay = 10 * time.Minute

// ScheduleResidualCleanup 新版本启动后延迟清理在线升级残留旧文件（异步，
// 不阻塞启动；进程在窗口内退出则不清理——崩溃循环时备份保留可回滚）。
func (m *Module) ScheduleResidualCleanup() {
	time.AfterFunc(residualCleanupDelay, m.CleanupUpgradeResiduals)
}

// CleanupUpgradeResiduals 清理在线升级产生的旧文件，释放磁盘空间：
//   - <exe>.bak             面板内在线自升级备份的旧二进制（单份约 100MB，固定名覆盖式）
//   - <exe>.new             替换中断残留的半成品
//   - <exeDir>/clupanel.bak-<时间戳>  install.sh 升级模式的备份（每次升级累积一份）
//   - 系统临时目录内陈旧的 clupanel-upgrade-*  下载临时文件（进程被强杀时 defer 清理不生效）
//
// 全部幂等：文件不存在时静默跳过；单项失败仅记 warn，不影响面板运行。
// DATA-04：升级任务进行中（.bak/.new 正被写入）时推迟清理并重新调度观察窗口，
// 防止第二轮升级与第一轮清理窗口重叠时删掉正在使用的备份/半成品。
func (m *Module) CleanupUpgradeResiduals() {
	if m.upProgress.isActive() {
		slog.Info("升级任务进行中，推迟残留清理并重新调度观察窗口")
		m.ScheduleResidualCleanup()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		slog.Warn("清理升级残留失败：无法定位可执行文件", "err", err)
		return
	}
	cleanupUpgradeResiduals(filepath.Dir(exe), filepath.Base(exe), os.TempDir())
}

// cleanupUpgradeResiduals 执行清理（dir/exeBase/tmpDir 可注入以便测试）。
func cleanupUpgradeResiduals(dir, exeBase, tmpDir string) {
	var freed int64
	var removed []string
	drop := func(path string) {
		fi, err := os.Stat(path)
		if err != nil {
			return // 不存在：幂等跳过
		}
		if err := os.Remove(path); err != nil {
			slog.Warn("清理升级残留文件失败", "file", path, "err", err)
			return
		}
		freed += fi.Size()
		removed = append(removed, filepath.Base(path))
	}
	// 面板内在线升级：旧二进制备份 + 替换半成品
	drop(filepath.Join(dir, exeBase+".bak"))
	drop(filepath.Join(dir, exeBase+".new"))
	// install.sh 升级模式：带时间戳备份（匹配 clupanel.bak-<时间戳>，
	// 与面板内升级的固定名 clupanel.bak 互不干扰，两处都清无副作用）。
	// 更名迁移兼容：旧品牌 hanyuxin.bak-* / hanyuxin-upgrade-* 残留一并清理
	for _, pattern := range []string{"clupanel.bak-*", "hanyuxin.bak-*"} {
		if matches, err := filepath.Glob(filepath.Join(dir, pattern)); err == nil {
			for _, p := range matches {
				drop(p)
			}
		}
	}
	// 系统临时目录：下载临时文件（当前版本 defer 已清；强杀残留按 mtime
	// 超 24h 才清——下载超时上限 10 分钟，阈值留足裕量绝不误删进行中任务）
	for _, pattern := range []string{"clupanel-upgrade-*", "hanyuxin-upgrade-*"} {
		if matches, err := filepath.Glob(filepath.Join(tmpDir, pattern)); err == nil {
			for _, p := range matches {
				if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
					drop(p)
				}
			}
		}
	}
	if len(removed) > 0 {
		slog.Info("已清理升级残留旧文件，释放磁盘空间", "files", removed, "freed_bytes", freed)
	}
}

// shQuote POSIX 单引号转义（恢复脚本路径含空格/特殊字符时防注入）。
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// copyFile 流式文件拷贝（不整读入内存），dst 权限 perm；src 允许是仍打开的临时文件路径。
func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

// versionNewer 语义化版本比较：remote 是否高于 current（忽略 v 前缀与 -suffix）。
// 修复"版本号不相等即提示更新"的降级问题：远端为旧版本时不再误报。
func versionNewer(remote, current string) bool {
	parse := func(s string) []int {
		s = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(s)), "v")
		if i := strings.IndexAny(s, "-+"); i >= 0 {
			s = s[:i]
		}
		parts := strings.Split(s, ".")
		out := make([]int, 0, len(parts))
		for _, p := range parts {
			n, _ := strconv.Atoi(strings.TrimSpace(p))
			out = append(out, n)
		}
		return out
	}
	pa, pb := parse(remote), parse(current)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		av, bv := 0, 0
		if i < len(pa) {
			av = pa[i]
		}
		if i < len(pb) {
			bv = pb[i]
		}
		if av != bv {
			return av > bv
		}
	}
	return false
}

// changeUsername 当前登录用户修改自己的用户名（唯一性校验，3-64 位）。
func (m *Module) changeUsername(c *gin.Context) {
	var req struct {
		Username string `binding:"required,min=3,max=64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	name := strings.TrimSpace(req.Username)
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !ok {
			core.Err(c, 400, "用户名仅允许字母、数字、下划线与短横线")
			return
		}
	}
	uid := c.GetUint("uid")
	var u core.User
	if err := m.db.First(&u, uid).Error; err != nil {
		core.Err(c, 404, "用户不存在")
		return
	}
	if name == u.Username {
		core.OK(c, gin.H{"username": name})
		return
	}
	var cnt int64
	m.db.Model(&core.User{}).Where("username = ? AND id <> ?", name, uid).Count(&cnt)
	if cnt > 0 {
		core.Err(c, 400, "用户名已被占用")
		return
	}
	if err := m.db.Model(&u).Update("username", name).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"username": name})
}

// ---- 自定义面板名称 ----

// panelName 读取当前面板名（settings 表；空值由前端回退默认「云枢面板」）。
func (m *Module) panelName() string {
	return strings.TrimSpace(core.GetSetting(m.db, core.KPanelName))
}

// panelNameGet 登录会话读取面板名。
func (m *Module) panelNameGet(c *gin.Context) {
	core.OK(c, gin.H{"name": m.panelName()})
}

// panelNameSet 修改面板名（仅 admin，1-40 字符；前后端品牌处即时生效，无需重启）。
func (m *Module) panelNameSet(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可修改面板名称")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		// 清空 = 恢复默认
		if err := core.SetSetting(m.db, core.KPanelName, ""); err != nil {
			core.Err(c, 500, "保存失败")
			return
		}
		core.OK(c, gin.H{"name": ""})
		return
	}
	if n := len([]rune(name)); n < 1 || n > 40 {
		core.Err(c, 400, "面板名称需 1-40 个字")
		return
	}
	if err := core.SetSetting(m.db, core.KPanelName, name); err != nil {
		core.Err(c, 500, "保存失败")
		return
	}
	core.OK(c, gin.H{"name": name})
}

// BrandPublic 匿名可读的面板品牌信息（登录页 / 布局壳品牌名用；仍受安全入口与审计中间件防护）。
func (m *Module) BrandPublic(c *gin.Context) {
	name := strings.TrimSpace(core.GetSetting(m.db, core.KPanelName))
	core.OK(c, gin.H{"name": name, "version": core.Version})
}

// ---- 侧边栏功能开关（隐藏导航项）----

// navHiddenList 读取隐藏导航项列表（JSON 数组，元素为路由 path）。
func navHiddenList(db *gorm.DB) []string {
	raw := strings.TrimSpace(core.GetSetting(db, core.KNavHidden))
	if raw == "" {
		return []string{}
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil || list == nil {
		return []string{}
	}
	return list
}

// navHiddenGet 登录会话读取隐藏导航项（前端据此过滤侧边栏；全局设置对所有用户生效）。
func (m *Module) navHiddenGet(c *gin.Context) {
	core.OK(c, gin.H{"hidden": navHiddenList(m.db)})
}

// navHiddenSet 修改隐藏导航项（仅 admin）。仪表盘与系统设置为核心入口，服务端强制忽略，
// 防止把自己锁在设置页外。
func (m *Module) navHiddenSet(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可修改侧边栏显示")
		return
	}
	var req struct {
		Hidden []string `json:"hidden"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	seen := map[string]bool{}
	list := make([]string, 0, len(req.Hidden))
	for _, k := range req.Hidden {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			continue
		}
		if k == "/dashboard" || k == "/setting" {
			continue
		}
		seen[k] = true
		list = append(list, k)
	}
	b, err := json.Marshal(list)
	if err != nil {
		core.Err(c, 500, "保存失败")
		return
	}
	if err := core.SetSetting(m.db, core.KNavHidden, string(b)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("侧边栏显示已更新", "ip", c.ClientIP(), "hidden", strings.Join(list, ","))
	core.OK(c, gin.H{"hidden": list})
}

// ---- 背景设置：mode=none(纯色底)|url(外链)|upload(面板上传)，登录页与内页共用 ----

// bgCfg 背景配置（settings 表 ui_bg_json）；v=变更标记用于缓存穿透。
type bgCfg struct {
	Mode string `json:"mode"`
	URL  string `json:"url"`
	V    string `json:"v,omitempty"`
}

func (m *Module) bgLoad() bgCfg {
	raw := core.GetSetting(m.db, core.KUiBg)
	if raw == "" {
		return bgCfg{Mode: "none"}
	}
	var c bgCfg
	if json.Unmarshal([]byte(raw), &c) != nil {
		return bgCfg{Mode: "none"}
	}
	return c
}

func (m *Module) bgSave(c2 bgCfg) (bgCfg, error) {
	raw, _ := json.Marshal(c2)
	if err := core.SetSetting(m.db, core.KUiBg, string(raw)); err != nil {
		return c2, err
	}
	return c2, nil
}

// BgPublic 匿名读取背景配置（登录页 / 布局壳应用；仍受安全入口防护）。
// mode=none 时不返回地址，前端按纯色底渲染。
func (m *Module) BgPublic(c *gin.Context) {
	c2 := m.bgLoad()
	core.OK(c, gin.H{"mode": c2.Mode, "url": c2.URL, "v": c2.V})
}

// bgSet 配置外链背景图（仅 admin）。
func (m *Module) bgSet(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可修改背景")
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	url := strings.TrimSpace(req.URL)
	if url == "" {
		c2, err := m.bgSave(bgCfg{Mode: "none"})
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		core.OK(c, gin.H{"mode": c2.Mode})
		return
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		core.Err(c, 400, "背景图地址需以 http(s):// 开头")
		return
	}
	c2, err := m.bgSave(bgCfg{Mode: "url", URL: url, V: fmt.Sprintf("%d", time.Now().Unix())})
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"mode": c2.Mode, "url": c2.URL})
}

// bgUpload 上传背景图（仅 admin）：存 data/bg/bg.<ext>（白名单 jpg/png/webp/gif，≤8MB）。
func (m *Module) bgUpload(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可修改背景")
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		core.Err(c, 400, "缺少文件")
		return
	}
	if fh.Size > 8<<20 {
		core.Err(c, 400, "图片不能超过 8MB")
		return
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	if ext != ".jpg" && ext != ".png" && ext != ".webp" && ext != ".gif" {
		core.Err(c, 400, "仅支持 jpg / png / webp / gif")
		return
	}
	dir := filepath.Join(m.cfg.DataDir, "bg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	dst := filepath.Join(dir, "bg"+ext)
	// 清掉旧的不同扩展名残留，只保留当前一份
	if entries, rerr := os.ReadDir(dir); rerr == nil {
		for _, e := range entries {
			if !e.IsDir() && e.Name() != "bg"+ext {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	if err := c.SaveUploadedFile(fh, dst); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	_ = os.Chmod(dst, 0o644)
	c2, err := m.bgSave(bgCfg{Mode: "upload", URL: "/api/setting/bg-file", V: fmt.Sprintf("%d", time.Now().Unix())})
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"mode": c2.Mode, "url": c2.URL})
}

// bgClear 清除背景（恢复纯色底；仅 admin）。
func (m *Module) bgClear(c *gin.Context) {
	if c.GetString("role") != "admin" {
		core.Err(c, 403, "仅管理员可修改背景")
		return
	}
	if err := core.SetSetting(m.db, core.KUiBg, ""); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"mode": "none"})
}

// BgFile 匿名提供上传的背景图（受安全入口防护；c.File 自带 Content-Type 推断）。
func (m *Module) BgFile(c *gin.Context) {
	dir := filepath.Join(m.cfg.DataDir, "bg")
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "bg.") {
			c.File(filepath.Join(dir, e.Name()))
			return
		}
	}
	c.Status(http.StatusNotFound)
}
