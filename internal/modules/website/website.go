// Package website 网站管理：基于 Nginx 的静态站/PHP 站/反向代理。
// 配置生成到 /etc/nginx/conf.d/clupanel_<name>.conf，写入前 nginx -t 校验，失败自动回滚。
package website

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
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
	"cnb.cool/hanyuxin/panel/internal/modules/cdn"
	dnsm "cnb.cool/hanyuxin/panel/internal/modules/dns"
	"cnb.cool/hanyuxin/panel/internal/nginxcoord"
)

const confDir = "/etc/nginx/conf.d"

// siteRootBase 新建站点根目录的统一基础目录（前端按站点名自动填充，后端新建强制锚定；
// 「同步系统站点」导入与编辑既有站点不受限）。
const siteRootBase = "/www/wwwroot"

// 占位符页面模板：新建站点开箱可访问，用户部署正式内容时删除/替换即可（已有同名文件绝不覆盖）。
//
//go:embed placeholders/index.html
var placeholderIndex string

//go:embed placeholders/404.html
var placeholder404 string

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,62}[a-z0-9]$`)

// Site 站点定义。
type Site struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"uniqueIndex;size:64" json:"name"` // 小写域名式标识
	Type         string    `gorm:"size:16" json:"type"`             // static | php | proxy
	Root         string    `gorm:"size:256" json:"root"`            // 静态/PHP 站根目录
	PHPSocket    string    `gorm:"size:128" json:"php_socket"`      // unix:/run/php/php-fpm.sock 或 127.0.0.1:9000
	Upstream     string    `gorm:"size:256" json:"upstream"`        // proxy_pass 目标
	Locations    string    `gorm:"type:text" json:"locations"`      // 附加反代规则 JSON: [{prefix,target}]
	Domains      string    `gorm:"size:512" json:"domains"`         // 空格分隔
	SSLCert      string    `gorm:"size:256" json:"ssl_cert"`
	SSLKey       string    `gorm:"size:256" json:"ssl_key"`
	SubType      string    `json:"sub_type"` // 分类：html|php|proxy|java|node|go|python|dotnet|other（Tab 区分）
	ForceHTTPS   bool      `json:"force_https"`
	DnsAccountID uint      `gorm:"default:0" json:"dns_account_id"` // 建站/改站自动解析用的 DNS 账户（0=不解析）
	AccessMode   string    `gorm:"size:8" json:"access_mode"`       // 域名接入模式：direct|cdn|none（''=旧调用方未声明，后端自动异步解析）
	Enabled      bool      `json:"enabled"`
	System       bool      `json:"system"`                      // 系统站点（面板反代等），不在网站页显示
	SourceFile   string    `gorm:"size:256" json:"source_file"` // CLOUD-14：导入站点源配置（接管后指向备份路径）
	Antimap      bool      `json:"antimap"`                     // 反测绘与蜜罐规则（genConf 注入 snippets/antimap-server.conf，站点管理 API 维护）
	RealIPHeader string    `gorm:"size:64" json:"real_ip_header"` // 客户端真实 IP 请求头（CDN 透传 realip；空=不启用），如 X-Forwarded-For
	RealIPFrom   string    `gorm:"size:256" json:"real_ip_from"`  // realip 信任网段（空格分隔 IP/CIDR；空=信任所有来源）
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type proxyLoc struct {
	Prefix string `json:"prefix"`
	Target string `json:"target"`
}

type Module struct {
	db      *gorm.DB
	dataDir string
	runtime *siteRuntime // nil 使用真实 I/O；回归测试注入临时目录/模拟命令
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
	// 站点日志导出下载（全量文件流式传输，日志大不占内存）
	g.GET("/:id/log/download", m.siteLogDownload)
	g.GET("/panel-proxy", m.panelProxySite)
	g.POST("/:id/backup", m.siteBackup)
	g.GET("/backups", m.siteBackupList)
	g.GET("/backups/download", m.siteBackupDownload)
	g.POST("/backups/restore", m.siteBackupRestore)
	g.DELETE("/backups", m.siteBackupDelete)
	g.POST("/panel-proxy/toggle", m.panelProxyToggle)
	g.GET("/nginx/status", nginxStatus)
	g.POST("/nginx/reload", nginxReload)
	g.POST("/nginx/install", m.nginxInstall)
	g.POST("/nginx/action", nginxAction)
	g.GET("/nginx/configs", m.nginxConfigList)
	g.GET("/nginx/config", nginxConfigRead)
	g.POST("/nginx/config/save", nginxConfigSave)
	g.POST("/import", m.nginxImportScan)
	// 新建站点默认页面模板（index.html / 404.html 自定义，空 = 内置默认）
	g.GET("/placeholder", m.placeholderGet)
	g.POST("/placeholder", m.placeholderSet)
	// SSL 证书页「部署到网站」：证书 SAN 覆盖站点域名校验 + 绑定证书启用 HTTPS
	g.POST("/apply-cert", m.applyCert)
	// 站点反测绘与蜜罐（404 归一 + 慢速陷阱 + canary 令牌 + 自动封禁）：
	// 静态路由 /antimap/* 优先于 /:id 参数段（与 /panel-proxy 同段共存先例一致）
	g.GET("/antimap/status", m.antimapStatus)
	g.POST("/antimap/uninstall", m.antimapUninstall)
	g.POST("/:id/antimap/deploy", m.antimapDeploy)
	g.POST("/:id/antimap/remove", m.antimapRemove)
	// 站点客户端真实 IP（CDN 透传 realip）：每站点独立配置，genConf 注入
	// set_real_ip_from / real_ip_header / real_ip_recursive
	g.POST("/:id/realip", m.realipSet)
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

// realIPFromList realip 信任网段列表：配置为空时信任所有来源——CDN 回源网段
// 不固定时的唯一可行口径（客户端伪造请求头可自行填假 IP，属开启功能时的已知
// 取舍，real_ip_recursive on 已把非信任段伪造链剔除）；非空按空格/逗号/分号/
// 换行拆分（与 Domains 同口径，逐项经 validate 校验）。
func realIPFromList(from string) []string {
	fields := splitDomains(from)
	if len(fields) == 0 {
		return []string{"0.0.0.0/0", "::/0"}
	}
	return fields
}

// headerNameRe HTTP 请求头名称白名单：字母开头，字母/数字/中划线/下划线。
var headerNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// validIPField realip 信任网段单项校验：单个 IP 或 CIDR（IPv4/IPv6 均可）。
func validIPField(f string) bool {
	if strings.Contains(f, "/") {
		_, _, err := net.ParseCIDR(f)
		return err == nil
	}
	return net.ParseIP(f) != nil
}

func genConf(s *Site) string {
	domains := strings.Join(splitDomains(s.Domains), " ")
	logAcc := fmt.Sprintf("/var/log/nginx/clupanel_%s.access.log", s.Name)
	logErr := fmt.Sprintf("/var/log/nginx/clupanel_%s.error.log", s.Name)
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
	w("    access_log %s clupanel;\n    error_log %s;\n", logAcc, logErr)
	if s.Antimap {
		// 反测绘与蜜罐：站点 conf 内唯一与片段的连接点，genConf 按 DB 状态输出；
		// 片段内自带 404 归一版 error_page，下方 static/php 分支不再重复输出原行
		//（同 server 块两条同 code 的 error_page 会取先声明条目，双来源易歧义）。
		w("    # 反测绘与蜜罐（404 归一/慢速陷阱/canary 令牌）——由面板站点管理维护，勿手工删除\n")
		w("    include %s;\n", antimapInclude)
	}
	if s.RealIPHeader != "" {
		// 客户端真实 IP（CDN 透传）：nginx realip 模块按信任网段把指定请求头还原
		// 进 $remote_addr，访问日志、流量统计与反代透传给上游的 IP 均为真实访客。
		// recursive on 自右向左跳过信任段 IP：CDN 回源追加的链路 IP 被剔除，
		// 客户端伪造的头仅在整体位于信任网段之外时才可能生效。
		w("    # 客户端真实 IP（CDN 透传）——由面板站点管理维护，勿手工删除\n")
		for _, from := range realIPFromList(s.RealIPFrom) {
			w("    set_real_ip_from %s;\n", from)
		}
		w("    real_ip_header %s;\n    real_ip_recursive on;\n", s.RealIPHeader)
	}

	switch s.Type {
	case "static":
		w("    root %s;\n    index index.html index.htm;\n", s.Root)
		// 默认 404 页：根目录 404.html（创建站点时自动写入，接入腾讯公益404）；
		// try_files 兜底改 =404，否则任意路径都回 index.html，404 页永远不会触发。
		// 反测绘片段自带归一版 error_page（403/405/410 等一并改写），此处跳过
		if !s.Antimap {
			w("    error_page 404 /404.html;\n")
		}
		w("    location / {\n        try_files $uri $uri/ =404;\n    }\n")
	case "php":
		w("    root %s;\n    index index.php index.html;\n", s.Root)
		// nginx 层 404 兜底到 404.html；动态路由 404 仍由 PHP 框架输出
		if !s.Antimap {
			w("    error_page 404 /404.html;\n")
		}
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
		return filepath.Join(confDir, "clupanel_"+name+".conf")
	}
	return filepath.Join(confDir, "clupanel_"+name+".conf.off")
}

// ---- 日志格式（真实访客 IP）----

// logFormatFile clupanel 日志格式定义文件（log_format 只能定义在 http 块；
// conf.d/*.conf 由 nginx.conf 的 http 块 include，天然满足上下文要求）。
// 文件名用中划线，避开站点 conf 的 clupanel_<name>.conf 命名空间。
const logFormatFile = "clupanel-logformat.conf"

// logFormatLegacyFile 旧品牌日志格式定义文件名（迁移时删除，由新文件替代）。
const logFormatLegacyFile = "hanyuxin-logformat.conf"

// logFormatContent combined 基础上追加 xff 字段：CDN 回源时 $remote_addr 是
// CDN 节点 IP，X-Forwarded-For 的最左侧非内网 IP 才是真实访客。
const logFormatContent = `# 云枢面板：站点访问日志格式（combined + X-Forwarded-For，识别 CDN 接入的真实访客 IP）
log_format clupanel '$remote_addr - $remote_user [$time_local] '
                    '"$request" $status $body_bytes_sent '
                    '"$http_referer" "$http_user_agent" '
                    'xff="$http_x_forwarded_for"';
`

// accLogPlainRe 匹配「未指定格式名」的站点 access_log 行（已带 clupanel 的不匹配）。
var accLogPlainRe = regexp.MustCompile(`(?m)^(\s*)access_log\s+(/var/log/nginx/clupanel_[^\s;]+\.access\.log)\s*;`)

// migrateLegacyNginxNames 更名迁移：旧品牌 hanyuxin_ 前缀的站点 conf（含 .conf.off）
// 一律 rename 为 clupanel_ 前缀，同时把 conf 内容里的旧安装路径 /opt/hanyuxin 与旧
// 日志格式名 hanyuxin 替换为新名；旧日志格式定义文件直接删除（EnsureLogFormat 会重写）。
// 存量站点零改动接续工作；幂等：无旧前缀文件时零操作。
func migrateLegacyNginxNames(confDir string) {
	entries, err := os.ReadDir(confDir)
	if err != nil {
		return
	}
	renamed := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "hanyuxin") {
			continue
		}
		full := filepath.Join(confDir, name)
		if name == logFormatLegacyFile {
			if err := os.Remove(full); err == nil {
				renamed++
			}
			continue
		}
		if !strings.HasPrefix(name, "hanyuxin_") ||
			(!strings.HasSuffix(name, ".conf") && !strings.HasSuffix(name, ".conf.off")) {
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		text := strings.ReplaceAll(string(data), "/opt/hanyuxin", "/opt/clupanel")
		text = strings.ReplaceAll(text, "log_format hanyuxin", "log_format clupanel")
		text = strings.ReplaceAll(text, " hanyuxin;", " clupanel;")
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			slog.Warn("旧品牌站点 conf 内容迁移失败", "file", full, "err", err)
			continue
		}
		if err := os.Rename(full, filepath.Join(confDir, strings.Replace(name, "hanyuxin_", "clupanel_", 1))); err != nil {
			slog.Warn("旧品牌站点 conf 迁移失败", "file", full, "err", err)
			continue
		}
		renamed++
	}
	if renamed > 0 {
		slog.Info("已将旧品牌 hanyuxin_ 前缀 nginx 配置迁移为 clupanel_ 前缀", "files", renamed)
	}
}

// EnsureLogFormat 确保 Nginx 站点日志使用带 X-Forwarded-For 的 clupanel 格式（幂等，可重复调用）：
//  1. 写入/校准 conf.d/clupanel-logformat.conf；
//  2. 存量站点 conf（含 .conf.off）的 access_log 追加 clupanel 格式名；
//  3. 有变更时 nginx -t 校验，失败整体回滚，成功后 reload。
//
// 未安装 nginx 时静默跳过；reload 失败不回滚配置（下次启动自动生效）。
func (m *Module) EnsureLogFormat() error {
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	r := m.siteRuntime()
	if _, err := os.Stat(r.dir); err != nil {
		return nil // 未安装 nginx
	}
	migrateLegacyNginxNames(r.dir)
	type edit struct {
		path    string
		orig    []byte
		created bool
	}
	var edits []edit
	changed := false

	// 1) 日志格式定义文件
	formatPath := filepath.Join(r.dir, logFormatFile)
	if data, err := os.ReadFile(formatPath); err != nil || strings.TrimSpace(string(data)) != strings.TrimSpace(logFormatContent) {
		edits = append(edits, edit{path: formatPath, orig: data, created: err != nil})
		if err := r.write(formatPath, []byte(logFormatContent), 0o644); err != nil {
			return err
		}
		changed = true
	}

	// 2) 存量站点 conf 升级（conf.d 内全部 clupanel_ 前缀文件，不依赖站点表）
	entries, err := os.ReadDir(r.dir)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasPrefix(name, "clupanel_") ||
				(!strings.HasSuffix(name, ".conf") && !strings.HasSuffix(name, ".conf.off")) {
				continue
			}
			full := filepath.Join(r.dir, name)
			data, err := os.ReadFile(full)
			if err != nil || !accLogPlainRe.MatchString(string(data)) {
				continue // 已升级或读取失败
			}
			edits = append(edits, edit{path: full, orig: data})
			// ${1} 不能写成 $1access_log：Go 模板把 "$1access_log" 整体当变量名
			// 解析失败替换为空串，access_log 关键字丢失 → nginx unknown directive
			newText := accLogPlainRe.ReplaceAllString(string(data), "${1}access_log $2 clupanel;")
			if err := r.write(full, []byte(newText), 0o644); err != nil {
				slog.Warn("日志格式升级失败", "file", full, "err", err)
			}
			changed = true
		}
	}

	if !changed {
		return nil
	}

	// 3) 整体校验：失败回滚全部改动
	if err := r.run("-t"); err != nil {
		for _, e := range edits {
			if e.created {
				_ = os.Remove(e.path)
			} else {
				_ = r.write(e.path, e.orig, 0o644)
			}
		}
		return fmt.Errorf("nginx -t 校验失败，已回滚: %v", err)
	}
	if running, known := r.running(); known && running {
		if err := r.run("-s", "reload"); err != nil {
			slog.Warn("日志格式升级后 reload 失败（重启 nginx 后生效）", "err", err)
		}
	} else if known {
		slog.Warn("nginx 未运行，日志格式升级已写入（nginx 启动后生效），跳过 reload")
	} else {
		if err := r.run("-s", "reload"); err != nil {
			slog.Warn("日志格式升级后 reload 失败（重启 nginx 后生效）", "err", err)
		}
	}
	slog.Info("nginx 站点日志已升级为 clupanel 格式（记录 X-Forwarded-For 真实访客 IP）")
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
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	if running, known := nginxcoord.IsRunning(); known && !running {
		core.Err(c, 400, "nginx 未运行，无法重载（请先启动 nginx）")
		return
	}
	if out, err := reloadNginx(); err != nil {
		core.Err(c, 500, out+" "+err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) nginxInstall(c *gin.Context) {
	script := `if command -v apt-get >/dev/null 2>&1; then apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y nginx; elif command -v dnf >/dev/null 2>&1; then dnf install -y nginx && systemctl enable --now nginx; elif command -v yum >/dev/null 2>&1; then yum install -y nginx && systemctl enable --now nginx; else echo "未找到 apt-get/dnf/yum"; exit 1; fi`
	out, code, err := execx.RunShell("website:install", 10*time.Minute, script)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("安装失败(exit %d): %s", code, out))
		return
	}
	core.OK(c, nil)
	// 面板可能先于 nginx 启动，启动时的日志格式升级会静默跳过；装完立即补齐，
	// 否则首个站点 conf 引用 clupanel 格式时 nginx -t 会 unknown log format
	if err := m.EnsureLogFormat(); err != nil {
		slog.Warn("nginx 安装后日志格式初始化失败", "err", err)
	}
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
	switch s.AccessMode {
	case "", "direct", "cdn", "none":
	default:
		return fmt.Errorf("接入方式非法")
	}
	// 客户端真实 IP（CDN 透传）配置校验（/sites/:id/realip 独立端点也走这里）
	if s.RealIPHeader != "" {
		if !headerNameRe.MatchString(s.RealIPHeader) {
			return fmt.Errorf("真实 IP 请求头名称非法（字母开头，仅字母/数字/中划线/下划线）")
		}
		for _, from := range splitDomains(s.RealIPFrom) {
			if !validIPField(from) {
				return fmt.Errorf("信任网段非法: %s（应为 IP 或 CIDR，如 173.245.48.0/20）", from)
			}
		}
	}
	return nil
}

func (m *Module) create(c *gin.Context) {
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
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
	// 根目录留空：新建的静态/PHP 站按站点标识自动生成默认目录（如 /www/wwwroot/new-site）
	if s.Root == "" && (s.Type == "static" || s.Type == "php") && s.Name != "" {
		s.Root = siteRootBase + "/" + s.Name
	}
	if err := m.validate(&s); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	// 新建站点根目录统一锚定 /www/wwwroot 下（导入站点与编辑不受限），并自动创建目录
	if s.Type == "static" || s.Type == "php" {
		root := filepath.Clean(s.Root)
		if !strings.HasPrefix(root, siteRootBase+"/") || len(root) <= len(siteRootBase)+1 {
			core.Err(c, 400, "网站根目录需位于 "+siteRootBase+" 下（如 /www/wwwroot/站点标识）")
			return
		}
		_ = os.MkdirAll(root, 0o755) // 尽力而为：目录建好 nginx 才能直接服务
		// 占位符页面（index.html/404.html）：开箱可访问，部署正式内容时删除/替换即可；
		// 用户在「默认页面模板」配置了自定义模板时优先使用，空 = 内置默认
		writePlaceholder(filepath.Join(root, "index.html"), m.tplFor(core.KSiteTplIndexHTML, placeholderIndex))
		writePlaceholder(filepath.Join(root, "404.html"), m.tplFor(core.KSiteTpl404HTML, placeholder404))
	}
	if err := m.saveSite(&s, true); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 站点启用 80/443 对外服务：放行防火墙（未装防火墙时静默跳过）
	openWebPorts()
	// 自动解析：仅旧调用方（未声明接入模式）保留建站后异步解析；
	// Web 流程声明了 access_mode，由前端建站完成后调 /dns/resolve-site 同步解析并反馈结果
	if s.DnsAccountID > 0 && s.AccessMode == "" {
		dnsm.ResolveForSiteAsync(m.db, s.DnsAccountID, s.Name, splitDomains(s.Domains))
	}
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
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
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
	// Name/Enabled/System/CreatedAt 使用锁内读取的旧值，编辑不能改变启停状态。
	s.Type, s.Root, s.PHPSocket = req.Type, req.Root, req.PHPSocket
	s.Upstream, s.Locations, s.Domains = req.Upstream, req.Locations, req.Domains
	s.SSLCert, s.SSLKey, s.ForceHTTPS = req.SSLCert, req.SSLKey, req.ForceHTTPS
	s.DnsAccountID = req.DnsAccountID
	s.AccessMode = req.AccessMode
	if err := m.validate(&s); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 域名变更时自动解析（仅旧调用方；Web 流程声明 access_mode 由同步接入接管）
	if s.DnsAccountID > 0 && s.AccessMode == "" {
		dnsm.ResolveForSiteAsync(m.db, s.DnsAccountID, s.Name, splitDomains(s.Domains))
	}
	core.OK(c, s)
}

func (m *Module) remove(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	// CLOUD-10：Nginx 生命周期锁只覆盖本地必要变更（查站/删库/配置/reload）；
	// 云端清理（CDN/DNS 慢外呼）与网站文件删除移到锁外执行，不阻塞其他站点更新。
	nginxLifecycleMu.Lock()
	var sErr error
	var notFound bool
	if err := m.db.First(&s, id).Error; err != nil {
		notFound = true
	} else {
		sErr = m.applySiteConfig(&s, nil, func(tx *gorm.DB) error { return tx.Delete(&s).Error })
	}
	nginxLifecycleMu.Unlock()
	if notFound {
		core.Err(c, 404, "站点不存在")
		return
	}
	if sErr != nil {
		core.Err(c, 500, sErr.Error())
		return
	}
	// files=1：同时删除网站文件。仅限锚定目录 /www/wwwroot 下的根目录（导入站点等
	// 任意路径一律不动，防误删）；删除失败不阻断站点移除，原因随响应带回。
	var warn string
	if c.Query("files") == "1" && (s.Type == "static" || s.Type == "php") && s.Root != "" {
		root := filepath.Clean(s.Root)
		if strings.HasPrefix(root, siteRootBase+"/") && len(root) > len(siteRootBase)+1 {
			if err := os.RemoveAll(root); err != nil {
				warn = "网站文件删除失败: " + err.Error()
			}
		} else {
			warn = "根目录不在 " + siteRootBase + " 下，未删除网站文件"
		}
	}
	// 删除链路（尽力而为，不阻断站点移除）：恒枢云 CDN 站点 + 接入解析记录。
	// CLOUD-10：DNS 清理结果不再丢弃，随响应带回（失败项可见，非全部成功）。
	_, cdnErrs := cdn.DestroyForSite(m.db, s.ID)
	dnsItems := dnsm.RemoveForSite(m.db, s.DnsAccountID, s.Name, splitDomains(s.Domains))
	var dnsErrs []string
	for _, item := range dnsItems {
		if item.Status != "success" && item.Status != "skipped" {
			dnsErrs = append(dnsErrs, item.Domain+": "+item.Status)
		}
	}
	core.OK(c, gin.H{"warn": warn, "cdn_errors": cdnErrs, "dns_errors": dnsErrs})
}

func (m *Module) toggle(c *gin.Context) {
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	s.Enabled = !s.Enabled
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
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
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	var s Site
	if err := m.db.Where("system = ? AND name = ?", true, "panel-proxy").First(&s).Error; err != nil {
		core.Err(c, 404, "面板反代站点不存在")
		return
	}
	s.Enabled = !s.Enabled
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if s.Enabled {
		openWebPorts()
	}
	core.OK(c, gin.H{"enabled": s.Enabled})
}

// nginxLogDir Nginx 站点日志目录（测试注入临时目录；包级变量仅测试改写，运行期只读）。
var nginxLogDir = "/var/log/nginx"

// siteLogFilePath 站点日志文件路径（clupanel_<name>.<access|error>.log）。
// 站点名经 validate 的 nameRe 白名单校验（小写字母/数字/点/短横线），无路径穿越风险。
func siteLogFilePath(name, kind string) string {
	return filepath.Join(nginxLogDir, fmt.Sprintf("clupanel_%s.%s.log", name, kind))
}

func (m *Module) siteLog(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	n, _ := strconv.Atoi(c.DefaultQuery("lines", "100"))
	if n < 1 || n > 1000 {
		n = 100
	}
	kind := c.DefaultQuery("type", "access")
	if kind != "access" && kind != "error" {
		kind = "access"
	}
	path := siteLogFilePath(s.Name, kind)
	out, err := tailFile(path, n)
	if err != nil {
		core.Err(c, 404, "日志文件不存在或不可读: "+path)
		return
	}
	core.OK(c, gin.H{"path": path, "content": out})
}

// siteLogDownload 站点日志导出下载（GET /sites/:id/log/download?type=access|error）。
// FileAttachment 流式传输整个日志文件，日志再大也不占内存；文件名与实际日志文件一致。
func (m *Module) siteLogDownload(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	kind := c.DefaultQuery("type", "access")
	if kind != "access" && kind != "error" {
		kind = "access" // 与 siteLog 同口径：非法类型回退访问日志
	}
	name := fmt.Sprintf("clupanel_%s.%s.log", s.Name, kind)
	path := siteLogFilePath(s.Name, kind)
	if _, err := os.Stat(path); err != nil {
		core.Err(c, 404, "日志文件不存在或不可读: "+path)
		return
	}
	slog.Info("站点日志导出", "site", s.Name, "kind", kind, "by", c.GetString("user"))
	c.FileAttachment(path, name)
}

// writePlaceholder 写入占位符文件；目标已存在（用户内容或上次占位）一律跳过，绝不覆盖。
func writePlaceholder(path, content string) {
	if _, err := os.Stat(path); err == nil {
		return
	}
	_ = os.WriteFile(path, []byte(content), 0o644)
}

// ---- 默认页面模板：新建站点占位页可自定义，空 = 内置默认 ----

// maxTplSize 单份模板大小上限（存 Setting KV，防止超大文本拖垮配置读写）。
const maxTplSize = 256 << 10

// tplFor 返回新建站点占位页模板：自定义内容（TrimSpace 非空）优先，否则内置默认。
func (m *Module) tplFor(key, fallback string) string {
	if v := core.GetSetting(m.db, key); strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

// placeholderGet 回读自定义模板原文（前端编辑用；空串 = 当前用内置默认）。
func (m *Module) placeholderGet(c *gin.Context) {
	core.OK(c, gin.H{
		"index_html":    core.GetSetting(m.db, core.KSiteTplIndexHTML),
		"notfound_html": core.GetSetting(m.db, core.KSiteTpl404HTML),
	})
}

// placeholderSet 保存自定义模板（两份可分别设置，空串 = 恢复内置默认）。
func (m *Module) placeholderSet(c *gin.Context) {
	var req struct {
		IndexHTML    string `json:"index_html"`
		NotfoundHTML string `json:"notfound_html"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	for name, content := range map[string]string{"index.html": req.IndexHTML, "404.html": req.NotfoundHTML} {
		if len(content) > maxTplSize {
			core.Err(c, 400, fmt.Sprintf("%s 模板过大（上限 %dKB）", name, maxTplSize>>10))
			return
		}
	}
	if err := core.SetSetting(m.db, core.KSiteTplIndexHTML, req.IndexHTML); err != nil {
		core.Err(c, 500, "保存模板失败: "+err.Error())
		return
	}
	if err := core.SetSetting(m.db, core.KSiteTpl404HTML, req.NotfoundHTML); err != nil {
		core.Err(c, 500, "保存模板失败: "+err.Error())
		return
	}
	slog.Info("新建站点默认页面模板已更新", "by", c.GetString("user"),
		"index_custom", strings.TrimSpace(req.IndexHTML) != "", "404_custom", strings.TrimSpace(req.NotfoundHTML) != "")
	core.OK(c, gin.H{"ok": true})
}

// tailFile Go 原生读文件末尾（替代 fork tail 子进程，日志弹窗秒开）：
// 最多回读 1MB，返回最后 n 行；文件更大时丢弃可能被截断的首行并标注。
func tailFile(path string, n int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	const maxRead = int64(1 << 20)
	read := st.Size()
	if read > maxRead {
		read = maxRead
	}
	text := ""
	if read > 0 {
		buf := make([]byte, read)
		if _, err := f.ReadAt(buf, st.Size()-read); err != nil && err != io.EOF {
			return "", err
		}
		text = strings.TrimRight(string(buf), "\n")
	}
	if text == "" {
		return "", nil
	}
	lines := strings.Split(text, "\n")
	truncated := int64(read) < st.Size()
	if truncated {
		if len(lines) > 1 {
			lines = lines[1:] // 首行多半被截断，丢弃
		} else {
			lines = []string{"…"}
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.Join(lines, "\n")
	if truncated {
		out = "…（日志较大，仅显示末尾部分）\n" + out
	}
	return out, nil
}
