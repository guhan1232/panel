// Package website 网站管理：基于 Nginx 的静态站/PHP 站/反向代理。
// 配置生成到 /etc/nginx/conf.d/hanyuxin_<name>.conf，写入前 nginx -t 校验，失败自动回滚。
package website

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
)

const confDir = "/etc/nginx/conf.d"

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,62}[a-z0-9]$`)

// Site 站点定义。
type Site struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Name       string    `gorm:"uniqueIndex;size:64" json:"name"` // 小写域名式标识
	Type       string    `gorm:"size:16" json:"type"`             // static | php | proxy
	Root       string    `gorm:"size:256" json:"root"`            // 静态/PHP 站根目录
	PHPSocket  string    `gorm:"size:128" json:"php_socket"`      // unix:/run/php/php-fpm.sock 或 127.0.0.1:9000
	Upstream   string    `gorm:"size:256" json:"upstream"`        // proxy_pass 目标
	Locations  string    `gorm:"type:text" json:"locations"`      // 附加反代规则 JSON: [{prefix,target}]
	Domains    string    `gorm:"size:512" json:"domains"`         // 空格分隔
	SSLCert    string    `gorm:"size:256" json:"ssl_cert"`
	SSLKey     string    `gorm:"size:256" json:"ssl_key"`
	SubType    string    `json:"sub_type"` // 分类：html|php|proxy|java|node|go|python|dotnet|other（Tab 区分）
	ForceHTTPS bool      `json:"force_https"`
	DnsAccountID uint    `gorm:"default:0" json:"dns_account_id"` // 建站/改站自动解析用的 DNS 账户（0=不解析）
	Enabled    bool      `json:"enabled"`
	System     bool      `json:"system"`  // 系统站点（面板反代等），不在网站页显示
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type proxyLoc struct {
	Prefix string `json:"prefix"`
	Target string `json:"target"`
}

type Module struct {
	db      *gorm.DB
	dataDir string
}

func New(db *gorm.DB, dataDir string) *Module { return &Module{db: db, dataDir: dataDir} }

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/sites")
	g.GET("", m.list)
	g.POST("", m.create)
	g.PUT("/:id", m.update)
	g.DELETE("/:id", m.remove)
	g.POST("/:id/toggle", m.toggle)
	g.GET("/:id/log", m.siteLog)
	g.GET("/panel-proxy", m.panelProxySite)
	g.POST("/:id/backup", m.siteBackup)
	g.GET("/backups", m.siteBackupList)
	g.GET("/backups/download", m.siteBackupDownload)
	g.POST("/backups/restore", m.siteBackupRestore)
	g.DELETE("/backups", m.siteBackupDelete)
	g.POST("/panel-proxy/toggle", m.panelProxyToggle)
	g.GET("/nginx/status", nginxStatus)
	g.POST("/nginx/reload", nginxReload)
	g.POST("/nginx/install", nginxInstall)
	g.POST("/nginx/action", nginxAction)
	g.GET("/nginx/configs", m.nginxConfigList)
	g.GET("/nginx/config", nginxConfigRead)
	g.POST("/nginx/config/save", nginxConfigSave)
	g.POST("/import", m.nginxImportScan)
}

func (m *Module) Start() error {
	return m.db.AutoMigrate(&Site{})
}

// ---- 配置生成 ----

func splitDomains(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == ';' || r == '\n' })
	out := fields[:0]
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func genConf(s *Site) string {
	domains := strings.Join(splitDomains(s.Domains), " ")
	logAcc := fmt.Sprintf("/var/log/nginx/hanyuxin_%s.access.log", s.Name)
	logErr := fmt.Sprintf("/var/log/nginx/hanyuxin_%s.error.log", s.Name)
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	if s.SSLCert != "" && s.SSLKey != "" {
		if s.ForceHTTPS {
			w("server {\n    listen 80;\n    server_name %s;\n    return 301 https://$host$request_uri;\n}\n\n", domains)
		}
		w("server {\n    listen 443 ssl;\n    server_name %s;\n", domains)
		w("    ssl_certificate %s;\n    ssl_certificate_key %s;\n", s.SSLCert, s.SSLKey)
	} else {
		w("server {\n    listen 80;\n    server_name %s;\n", domains)
	}
	w("    access_log %s;\n    error_log %s;\n", logAcc, logErr)

	switch s.Type {
	case "static":
		w("    root %s;\n    index index.html index.htm;\n", s.Root)
		w("    location / {\n        try_files $uri $uri/ /index.html;\n    }\n")
	case "php":
		w("    root %s;\n    index index.php index.html;\n", s.Root)
		w("    location / {\n        try_files $uri $uri/ /index.php?$query_string;\n    }\n")
		sock := s.PHPSocket
		if sock == "" {
			sock = "/run/php/php-fpm.sock"
		}
		if strings.HasPrefix(sock, "/") {
			sock = "unix:" + sock
		}
		w("    location ~ \\.php$ {\n        fastcgi_pass %s;\n        fastcgi_index index.php;\n        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;\n        include fastcgi_params;\n    }\n", sock)
	case "proxy":
		w("    location / {\n        proxy_pass %s;\n", s.Upstream)
		// upstream 为 https（如反代面板自身 TLS）时不校验后端证书（自签/私有 CA 常见）
		if strings.HasPrefix(s.Upstream, "https://") {
			w("        proxy_ssl_verify off;\n")
		}
		w("        proxy_set_header Host $host;\n        proxy_set_header X-Real-IP $remote_addr;\n        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n        proxy_set_header X-Forwarded-Proto $scheme;\n        proxy_http_version 1.1;\n        proxy_set_header Upgrade $http_upgrade;\n        proxy_set_header Connection \"upgrade\";\n        proxy_read_timeout 300s;\n    }\n")
		var extra []proxyLoc
		_ = json.Unmarshal([]byte(s.Locations), &extra)
		for _, l := range extra {
			if l.Prefix == "" || l.Target == "" {
				continue
			}
			w("    location %s {\n        proxy_pass %s;\n        proxy_set_header Host $host;\n        proxy_set_header X-Real-IP $remote_addr;\n        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n        proxy_set_header X-Forwarded-Proto $scheme;\n        proxy_http_version 1.1;\n        proxy_set_header Upgrade $http_upgrade;\n        proxy_set_header Connection \"upgrade\";\n    }\n", l.Prefix, l.Target)
		}
	}
	w("}\n")
	return b.String()
}

func confPath(name string, enabled bool) string {
	if enabled {
		return filepath.Join(confDir, "hanyuxin_"+name+".conf")
	}
	return filepath.Join(confDir, "hanyuxin_"+name+".conf.off")
}

// writeConfWithCheck 写入配置并 nginx -t 校验；失败恢复原内容。
func writeConfWithCheck(path, content string) error {
	if _, err := os.Stat(confDir); err != nil {
		return fmt.Errorf("未找到 %s，请先安装 nginx", confDir)
	}
	old, oldErr := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	out, code, err := execx.Run("website", 30*time.Second, "nginx", "-t")
	if err != nil {
		if oldErr == nil {
			_ = os.WriteFile(path, old, 0o644)
		} else {
			_ = os.Remove(path)
		}
		return fmt.Errorf("nginx 配置校验失败(exit %d)，已回滚: %s", code, strings.TrimSpace(out))
	}
	return nil
}

func reloadNginx() (string, error) {
	out, code, err := execx.Run("website", 30*time.Second, "nginx", "-s", "reload")
	if err != nil {
		return out, fmt.Errorf("reload 失败(exit %d): %s", code, strings.TrimSpace(out))
	}
	return "", nil
}

// ---- 路由处理 ----

func nginxStatus(c *gin.Context) {
	out, _, err := execx.Run("website", 15*time.Second, "nginx", "-v")
	installed := err == nil
	version := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "nginx version:"))
	confOK := false
	if installed {
		if _, err := os.Stat(confDir); err == nil {
			confOK = true
		}
	}
	running := false
	if installed {
		if o, _, e := execx.Run("website", 10*time.Second, "systemctl", "is-active", "nginx"); e == nil && strings.TrimSpace(o) == "active" {
			running = true
		}
	}
	core.OK(c, gin.H{"installed": installed, "version": version, "conf_dir_ok": confOK, "conf_dir": confDir, "running": running})
}

func nginxReload(c *gin.Context) {
	if out, err := reloadNginx(); err != nil {
		core.Err(c, 500, out+" "+err.Error())
		return
	}
	core.OK(c, nil)
}

func nginxInstall(c *gin.Context) {
	script := `if command -v apt-get >/dev/null 2>&1; then apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y nginx; elif command -v dnf >/dev/null 2>&1; then dnf install -y nginx && systemctl enable --now nginx; elif command -v yum >/dev/null 2>&1; then yum install -y nginx && systemctl enable --now nginx; else echo "未找到 apt-get/dnf/yum"; exit 1; fi`
	out, code, err := execx.RunShell("website:install", 10*time.Minute, script)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("安装失败(exit %d): %s", code, out))
		return
	}
	core.OK(c, nil)
}

func (m *Module) list(c *gin.Context) {
	var sites []Site
	if err := m.db.Where("system = ?", false).Order("id").Find(&sites).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	items := make([]gin.H, 0, len(sites))
	for _, s := range sites {
		_, err := os.Stat(confPath(s.Name, true))
		items = append(items, gin.H{
			"site": s, "conf_exists": err == nil,
		})
	}
	core.OK(c, items)
}

func (m *Module) validate(s *Site) error {
	if !nameRe.MatchString(s.Name) {
		return fmt.Errorf("站点标识非法（小写字母/数字/点/短横线，2-64 位）")
	}
	switch s.Type {
	case "static", "php":
		if s.Root == "" || !filepath.IsAbs(s.Root) {
			return fmt.Errorf("站点根目录必须为绝对路径")
		}
	case "proxy":
		if s.Upstream == "" {
			return fmt.Errorf("反代目标不能为空")
		}
		if !strings.HasPrefix(s.Upstream, "http://") && !strings.HasPrefix(s.Upstream, "https://") &&
			!strings.HasPrefix(s.Upstream, "unix:") {
			return fmt.Errorf("反代目标需以 http:// https:// 或 unix: 开头")
		}
	default:
		return fmt.Errorf("不支持的站点类型: %s", s.Type)
	}
	if len(splitDomains(s.Domains)) == 0 {
		return fmt.Errorf("至少填写一个域名")
	}
	if (s.SSLCert == "") != (s.SSLKey == "") {
		return fmt.Errorf("证书与私钥需同时提供")
	}
	return nil
}

func (m *Module) create(c *gin.Context) {
	var s Site
	if err := c.ShouldBindJSON(&s); err != nil {
		core.BindErr(c, err)
		return
	}
	s.ID = 0
	s.Enabled = true
	if s.Name == "panel-proxy" {
		s.System = true
	}
	if err := m.validate(&s); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.db.Create(&s).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := writeConfWithCheck(confPath(s.Name, true), genConf(&s)); err != nil {
		m.db.Delete(&s)
		core.Err(c, 400, err.Error())
		return
	}
	if out, err := reloadNginx(); err != nil {
		core.Err(c, 400, "站点已创建，但 "+out+" "+err.Error())
		return
	}
	// 站点启用 80/443 对外服务：放行防火墙（未装防火墙时静默跳过）
	openWebPorts()
	// 自动解析：按所选 DNS 账户将绑定域名 A 记录指向公网 IP（异步，失败不阻断）
	dnsm.ResolveForSiteAsync(m.db, s.DnsAccountID, s.Name, splitDomains(s.Domains))
	core.OK(c, s)
}

// openWebPorts 放行 80/443（ufw/firewalld），失败仅记录日志。
func openWebPorts() {
	if _, _, err := execx.Run("website", 30*time.Second, "ufw", "allow", "80/tcp"); err == nil {
		_, _, _ = execx.Run("website", 30*time.Second, "ufw", "allow", "443/tcp")
		return
	}
	if _, _, err := execx.Run("website", 5*time.Second, "firewall-cmd", "--version"); err == nil {
		_, _, _ = execx.RunShell("website", 30*time.Second, "firewall-cmd --permanent --add-service=http --permanent --add-service=https && firewall-cmd --reload")
	}
}

func (m *Module) update(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	var req Site
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	oldName := s.Name
	s.Type, s.Root, s.PHPSocket = req.Type, req.Root, req.PHPSocket
	s.Upstream, s.Locations, s.Domains = req.Upstream, req.Locations, req.Domains
	s.SSLCert, s.SSLKey, s.ForceHTTPS = req.SSLCert, req.SSLKey, req.ForceHTTPS
	s.DnsAccountID = req.DnsAccountID
	if err := m.validate(&s); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.db.Save(&s).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if oldName != s.Name {
		_ = os.Remove(confPath(oldName, true))
		_ = os.Remove(confPath(oldName, false))
	}
	if err := writeConfWithCheck(confPath(s.Name, true), genConf(&s)); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if _, err := reloadNginx(); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// 域名变更时同样触发自动解析
	dnsm.ResolveForSiteAsync(m.db, s.DnsAccountID, s.Name, splitDomains(s.Domains))
	core.OK(c, s)
}

func (m *Module) remove(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	_ = os.Remove(confPath(s.Name, true))
	_ = os.Remove(confPath(s.Name, false))
	m.db.Delete(&s)
	if _, err := reloadNginx(); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) toggle(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	s.Enabled = !s.Enabled
	if err := m.db.Save(&s).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	target := confPath(s.Name, s.Enabled)
	// 切换：删除两个可能的旧文件后按新状态写
	_ = os.Remove(confPath(s.Name, true))
	_ = os.Remove(confPath(s.Name, false))
	if s.Enabled {
		if err := writeConfWithCheck(target, genConf(&s)); err != nil {
			s.Enabled = false
			m.db.Save(&s)
			core.Err(c, 400, err.Error())
			return
		}
	}
	if _, err := reloadNginx(); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, gin.H{"enabled": s.Enabled})
}

// panelProxySite 返回面板反代站点（system 站点，不在网站页显示）。
func (m *Module) panelProxySite(c *gin.Context) {
	var s Site
	if err := m.db.Where("system = ? AND name = ?", true, "panel-proxy").First(&s).Error; err != nil {
		core.OK(c, nil)
		return
	}
	_, confErr := os.Stat(confPath(s.Name, true))
	core.OK(c, gin.H{"site": s, "conf_exists": confErr == nil})
}

// panelProxyToggle 启用/停用面板反代（设置页开关）。
func (m *Module) panelProxyToggle(c *gin.Context) {
	var s Site
	if err := m.db.Where("system = ? AND name = ?", true, "panel-proxy").First(&s).Error; err != nil {
		core.Err(c, 404, "面板反代站点不存在")
		return
	}
	s.Enabled = !s.Enabled
	if err := m.db.Model(&s).Update("enabled", s.Enabled).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if s.Enabled {
		if err := writeConfWithCheck(confPath(s.Name, true), genConf(&s)); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		if out, err := reloadNginx(); err != nil {
			core.Err(c, 400, out+" "+err.Error())
			return
		}
		openWebPorts()
	} else {
		_ = os.Remove(confPath(s.Name, true))
		if out, err := reloadNginx(); err != nil {
			core.Err(c, 400, out+" "+err.Error())
			return
		}
	}
	core.OK(c, gin.H{"enabled": s.Enabled})
}

func (m *Module) siteLog(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	lines := c.DefaultQuery("lines", "100")
	if n, err := strconv.Atoi(lines); err != nil || n < 1 || n > 1000 {
		lines = "100"
	}
	kind := c.DefaultQuery("type", "access")
	if kind != "access" && kind != "error" {
		kind = "access"
	}
	path := fmt.Sprintf("/var/log/nginx/hanyuxin_%s.%s.log", s.Name, kind)
	out, _, err := execx.Run("website", 15*time.Second, "tail", "-n", lines, path)
	if err != nil && out == "" {
		core.Err(c, 404, "日志文件不存在或不可读: "+path)
		return
	}
	core.OK(c, gin.H{"path": path, "content": out})
}
