// clupanel —— 云枢面板（CluPanel）：Linux Web 管理面板（单二进制）。
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	webui "cnb.cool/hanyuxin/panel"
	"cnb.cool/hanyuxin/panel/internal/audit"
	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/modules/alert"
	"cnb.cool/hanyuxin/panel/internal/modules/appstore"
	"cnb.cool/hanyuxin/panel/internal/modules/cdn"
	"cnb.cool/hanyuxin/panel/internal/modules/cert"
	"cnb.cool/hanyuxin/panel/internal/modules/cron"
	"cnb.cool/hanyuxin/panel/internal/modules/dashboard"
	"cnb.cool/hanyuxin/panel/internal/modules/dbmgr"
	"cnb.cool/hanyuxin/panel/internal/modules/dns"
	"cnb.cool/hanyuxin/panel/internal/modules/filem"
	"cnb.cool/hanyuxin/panel/internal/modules/firewall"
	"cnb.cool/hanyuxin/panel/internal/modules/mcp"
	"cnb.cool/hanyuxin/panel/internal/modules/mcserver"
	"cnb.cool/hanyuxin/panel/internal/modules/node"
	"cnb.cool/hanyuxin/panel/internal/modules/paidcert"
	"cnb.cool/hanyuxin/panel/internal/modules/proc"
	rtm "cnb.cool/hanyuxin/panel/internal/modules/runtime"
	"cnb.cool/hanyuxin/panel/internal/modules/setting"
	"cnb.cool/hanyuxin/panel/internal/modules/term"
	"cnb.cool/hanyuxin/panel/internal/modules/traffic"
	"cnb.cool/hanyuxin/panel/internal/modules/virt"
	"cnb.cool/hanyuxin/panel/internal/modules/vulnscan"
	"cnb.cool/hanyuxin/panel/internal/modules/website"
	"cnb.cool/hanyuxin/panel/internal/notify"
	"cnb.cool/hanyuxin/panel/internal/objectstore"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

func main() {
	cfgPath := flag.String("c", "config.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "加载配置失败:", err)
		os.Exit(1)
	}
	core.Setup(cfg.LogDir, cfg.LogLevel)
	slog.Info("云枢面板启动", "version", core.Version, "listen", cfg.Server.Listen)
	scheme := "http"
	if cfg.Server.TLS.Enabled {
		scheme = "https"
	}
	slog.Info("面板访问地址", "url", fmt.Sprintf("%s://<服务器IP>%s/s/%s", scheme, cfg.Server.Listen, cfg.Server.Entrance))

	db, err := core.OpenDB(cfg.DataDir)
	if err != nil {
		slog.Error("打开数据库失败", "err", err)
		os.Exit(1)
	}
	if err := core.BootstrapAdmin(db, cfg.DataDir); err != nil {
		slog.Error("初始化管理员失败", "err", err)
		os.Exit(1)
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(securityHeaders(cfg.Server.TLS.Enabled))
	// 不信任任何代理头（X-Forwarded-For 等）：来源 IP 一律取 TCP 对端地址，
	// 防止伪造请求头绕过登录锁定与限频；确有反向代理时在 config.yaml
	// 的 server.trusted_proxies 中声明可信网段。
	if err := r.SetTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		slog.Warn("设置可信代理失败，按不信任任何代理处理", "err", err)
	}

	authSvc := auth.New(db, cfg)

	// 跨站防护（域名/HTTP/HTTPS 三形态统一）：写方法校验 Origin/Referer 与请求
	// Host 同站，非浏览器客户端（APP/curl）不带这些头直接放行。
	r.Use(authSvc.SameOriginGuard())

	// SEC-08：统一 body 容量预算——普通 JSON/认证端点按 64MiB 上限（防慢 body/
	// 超大 body 资源耗尽）；分片上传路径豁免（其自身已有 64MiB 单片限制与逐片
	// 校验），WebSocket 升级为 GET 无 body 不受影响。
	r.Use(func(c *gin.Context) {
		if c.Request.Body != nil && c.Request.URL.Path != "/api/files/upload-chunk" {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<20)
		}
		c.Next()
	})

	// 安全入口
	r.GET("/s/:code", authSvc.HandleEntrance)

	// API：全部经过入口防护；登录之外的接口需要会话
	// NET-OPT P1-6（E3）：gzip 为组内最外层中间件，覆盖整条 /api 响应链
	auditMod := audit.New(db, cfg.DataDir)
	api := r.Group("/api", core.Gzip(), authSvc.EntranceRequired(), audit.Middleware(auditMod))
	authSvc.Register(api)
	protected := api.Group("", authSvc.Middleware())
	authSvc.RegisterAdmin(protected)      // 用户管理（仅 admin）
	authSvc.RegisterOAuthAdmin(protected) // 第三方 OAuth 登录配置（仅 admin）

	// 多节点（Agent 反连走独立端点，token 鉴权；管理面走会话权限）
	protectedRW := protected.Group("", authSvc.RequireRole(auth.RoleAdmin, auth.RoleOperator))
	protectedAdmin := protected.Group("", authSvc.RequireAdmin())
	nodeMod := node.New(db)
	if err := nodeMod.Start(); err != nil {
		slog.Error("节点模块启动失败", "err", err)
		os.Exit(1)
	}
	r.GET("/api/ws/agent", nodeMod.HandleAgent)
	nodeMod.Register(protected, protectedRW, protectedAdmin)
	// 节点终端为节点 root shell，viewer 不可用（WS 握手是 GET，必须显式限角色）
	r.GET("/api/ws/nodeterm/:id", authSvc.EntranceRequired(), authSvc.Middleware(),
		authSvc.RequireRole(auth.RoleAdmin, auth.RoleOperator), nodeMod.HandleNodeTerm)

	// 开放 API 与 MCP Server（外部脚本 / AI 客户端接入，凭 API Token 等效 admin）
	mcpMod := mcp.New(db, cfg, authSvc)
	mcpMod.Register(protected, protectedAdmin)

	// 计划任务（依赖节点执行通道，需在 nodeMod 之后组装）
	cronMod := cron.New(db, cfg.DataDir, nodeMod.ExecOnNode)
	if err := cronMod.Start(); err != nil {
		slog.Error("计划任务模块启动失败", "err", err)
		os.Exit(1)
	}
	cronMod.Register(protected)
	// 文件管理挂读写组（viewer 不可见），并拒止面板数据目录与 config.yaml，
	// 防止经文件接口绕过备份/数据库权限读取 panel.db 与配置
	fileMod := filem.New(cfg.DataDir, cfg.Path)
	fileMod.CleanExpiredChunks() // 启动清理 + 每日定时清理超过 24h 的未完成分片
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			fileMod.CleanExpiredChunks()
		}
	}()
	fileMod.Register(protectedRW)
	// 终端为系统 shell，viewer 角色禁止
	termGrp := protected.Group("", authSvc.RequireRole(auth.RoleAdmin, auth.RoleOperator))
	term.Register(termGrp, db)
	// 容器终端：docker exec 交互（同终端权限门槛，输入留痕）
	term.RegisterDockerExec(termGrp, db)
	// SSH 多标签终端：主机收藏 CRUD + SSH 拨号 WS（凭据加密落库）
	term.RegisterHosts(termGrp, db, cfg)
	term.RegisterSSH(termGrp, db, cfg)
	// SSH 运维：本机 SSH 服务管理（改密码、密钥登录、认证开关、连接配置）
	term.RegisterLocalSSH(termGrp)
	proc.Register(protected)
	certMod := cert.New(db, cfg.DataDir)
	settingMod := setting.New(db, cfg, certMod)
	// 面板 HTTPS 证书 ACME 自动续期回写：续期出的新证书直接覆盖面板证书路径，
	// TLS 握手按 mtime 动态加载（免重启热生效），IP 短期证书续期依赖此链路
	certMod.SetPanelCertHook(settingMod.SyncPanelCert)
	settingMod.Register(protected)
	// 在线升级残留自动清理：新版本启动并稳定运行 10 分钟（观察窗口）后删除
	// 旧二进制备份等升级残留；窗口内新版本若崩溃循环，备份保留可回滚
	settingMod.ScheduleResidualCleanup()
	// 面板备份下载（含明文凭据）：仅 admin，POST 方式
	settingMod.RegisterAdmin(protectedAdmin)
	// 开放 API Token 管理（独立于 MCP Token，见 docs/API.md）
	settingMod.RegisterTokenAdmin(protectedAdmin)
	// 面板品牌名：登录页/布局壳匿名可读（仍受安全入口防护）
	api.GET("/setting/brand", settingMod.BrandPublic)
	// 全局背景配置与背景图文件：登录页/内页共用，匿名可读（仍受安全入口防护）
	api.GET("/setting/bg", settingMod.BgPublic)
	api.GET("/setting/bg-file", settingMod.BgFile)
	certMod.Register(protected)

	// XinSSL 付费 SSL 证书（账户余额购买商业证书：下单 / DNS·文件·邮箱验证 / 导入托管证书库）
	paidcertMod := paidcert.New(db, cfg.DataDir, certMod)
	if err := paidcertMod.Start(); err != nil {
		slog.Error("付费证书模块启动失败", "err", err)
	}
	paidcertMod.Register(protected)
	// 邀请码发放与管理、官方价格手动同步：仅 admin
	paidcertMod.RegisterAdmin(protectedAdmin)

	// 域名解析（多云服务商解析账户/记录管理 + 网站自动解析）
	dnsMod := dns.New(db, cfg.DataDir)
	dnsMod.InitCrypt(cfg)
	if err := dnsMod.Start(); err != nil {
		slog.Error("域名解析模块启动失败", "err", err)
	}
	dnsMod.Register(protected)

	// CDN 加速（恒枢云 SCDN）：网站一键上 CDN，依赖 DNS 模块做 CNAME 自动解析
	cdnMod := cdn.New(db, cfg.DataDir)
	cdnMod.InitCrypt(cfg)
	if err := cdnMod.Start(); err != nil {
		slog.Error("CDN 模块启动失败", "err", err)
	}
	cdnMod.Register(protected)

	// P1 模块
	auditMod.Start()
	auditMod.Register(protected, protectedAdmin)
	notify.New(db).Register(protected)
	objectstore.New(db).Register(protected)
	firewall.Register(protected, cfg.Server.Listen, db)
	websiteMod := website.New(db, cfg.DataDir)
	if err := websiteMod.Start(); err != nil {
		slog.Error("网站模块启动失败", "err", err)
	}
	websiteMod.Register(protected)
	// 站点日志升级为 clupanel 格式（记录 X-Forwarded-For）：流量统计据此识别
	// CDN 接入站点的真实访客 IP（幂等；后台执行，不阻塞启动）
	go func() {
		if err := websiteMod.EnsureLogFormat(); err != nil {
			slog.Warn("站点日志格式升级未完成（真实 IP 记录暂不可用）", "err", err)
		}
	}()
	// 网站流量统计：增量解析托管站点的 Nginx 访问日志，聚合 PV/UV/IP/归属地
	// （入口：系统设置 → 网站流量；默认开启，Setting key: traffic_enabled）
	trafficMod := traffic.New(db)
	if err := trafficMod.Start(); err != nil {
		slog.Error("流量统计模块启动失败", "err", err)
	}
	trafficMod.Register(protected)
	trafficMod.RegisterWrite(protectedRW)
	certMod.Start()
	dbmgr.New(db, cfg.DataDir).Register(protected)

	// 运行时版本管理器（宝塔式：多版本共存/设默认/卸载）
	runtimeMod := rtm.New(db, cfg.DataDir)
	if err := runtimeMod.Start(); err != nil {
		slog.Error("运行时模块启动失败", "err", err)
	}
	runtimeMod.Register(protected)

	// P2 模块
	dash := dashboard.New(db)
	dash.Register(protected)
	// NET-OPT P1-3（A11）：远程节点告警指标改读节点模块内存快照，
	// 不再每轮对每节点查一次 node_metrics
	alertMod := alert.New(db, dash, func(nodeID uint) (cpu, mem, load1 float64, ok bool) {
		latest, ok := nodeMod.LatestMetric(nodeID)
		if !ok || time.Since(latest.Time) > 5*time.Minute {
			return 0, 0, 0, false
		}
		return latest.CPU, latest.MemPct, latest.Load1, true
	})
	if err := alertMod.Start(); err != nil {
		slog.Error("告警模块启动失败", "err", err)
	}
	alertMod.Register(protected)
	appstoreMod := appstore.New(db, cfg.DataDir)
	if err := appstoreMod.Start(); err != nil {
		slog.Error("应用商店模块启动失败", "err", err)
	}
	appstoreMod.Register(protected, protectedRW, protectedAdmin)

	// 安全中心：设备组件漏洞扫描（OSV 确定性匹配 + AI 分析补全）
	vulnMod := vulnscan.New(db, cfg.DataDir)
	if err := vulnMod.Start(); err != nil {
		slog.Error("安全中心模块启动失败", "err", err)
	}
	vulnMod.Register(protected, protectedRW, protectedAdmin)

	// MC 开服（MSLX 式开服：核心下载/Java 联动/进程守护/Web 控制台），
	// 联动计划任务（定时备份）、防火墙（放行端口）、网站（状态页反代）、运行时管理（OpenJDK）
	mcMod := mcserver.New(db, cfg.DataDir)
	if err := mcMod.Start(); err != nil {
		slog.Error("MC 开服模块启动失败", "err", err)
	}
	mcMod.SetCron(cronMod)
	mcMod.Register(protected, protectedRW)
	// 控制台 WS：握手是 GET，显式限角色（同节点终端）
	r.GET("/api/ws/mc/:id", authSvc.EntranceRequired(), authSvc.Middleware(),
		authSvc.RequireRole(auth.RoleAdmin, auth.RoleOperator), mcMod.HandleConsoleWS)
	defer mcMod.Shutdown()

	// 虚拟化（LXC / KVM / Incus 三入口）：实例管理、镜像、任务、自定义门槛。
	// 面板重启不影响运行中的实例（实例由 libvirtd / lxc / incusd 托管，非面板子进程）
	virtMod := virt.New(db, cfg.DataDir)
	if err := virtMod.Start(); err != nil {
		slog.Error("虚拟化模块启动失败", "err", err)
	}
	virtMod.Register(protected, protectedRW, protectedAdmin)
	defer virtMod.Stop()
	// 文本控制台与 VNC 转发：控制台等同于物理接触机器，握手处限终端执行权限
	r.GET("/api/ws/virt/console/:id", authSvc.EntranceRequired(), authSvc.Middleware(),
		auth.RequireExecution(), virtMod.HandleConsoleWS)
	r.GET("/api/ws/virt/vnc/:id", authSvc.EntranceRequired(), authSvc.Middleware(),
		auth.RequireExecution(), virtMod.HandleVNCWS)

	// SPA 静态资源（嵌入前端）
	spaFS := webui.FS()
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if p == "/api" || strings.HasPrefix(p, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "not found"})
			return
		}
		if !authSvc.SpaAllowed(c) {
			// SEC-11：无入口 Cookie 的页面请求返回通用 404——302 到 /s/<入口> 会把
			// 隐藏入口直接写进 Location 头，违背「未知入口隐藏面板」的设计语义；
			// 已知入口的用户经入口链接正常进入（HandleEntrance 写 Cookie 后回首页）。
			c.String(http.StatusNotFound, "404 page not found")
			return
		}
		// 真实静态资源（/assets/*、favicon 等）由 embed 文件系统输出（assets 带长缓存头）
		if f, err := spaFS.Open(strings.TrimPrefix(p, "/")); err == nil {
			defer f.Close()
			if st, statErr := f.Stat(); statErr == nil && !st.IsDir() {
				webui.ServeStatic(c.Writer, c.Request, spaFS)
				return
			}
		}
		// 其余路径（SPA history 路由 / 根路径）一律回 index.html，200
		webui.ServeIndex(c.Writer, c.Request, spaFS)
	})

	srv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second, // Slowloris 防护；WebSocket hijack 后不受影响
		IdleTimeout:       120 * time.Second,
	}
	go serve(srv, cfg, cfg.DataDir, certMod)

	// 优雅退出
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	slog.Info("正在停止面板...")
	mcMod.StopAllForShutdown() // 先优雅停 MC 实例（服务端存档落盘），避免 systemd 强杀遗留 java
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	slog.Info("面板已停止")
}

// securityHeaders 基础安全响应头：防点击劫持（DENY）、MIME 嗅探（nosniff）、
// referer 泄露与脚本注入面（CSP）。script-src 需 'unsafe-inline'：index.html 的
// 主题预载内联脚本（防暗色模式首屏闪烁）hash 随构建变化，无法用固定 hash/nonce
// 白名单——脚本注入面由 connect-src/base-uri/object-src/frame-ancestors 收紧兜底。
// 字体/样式全量自托管（MiSans VF、JetBrains Mono 打进 dist），style-src/font-src
// 只需 'self'；vite 侧已禁止字体内联为 data: URI（font-src 不放行 data:）。
// img-src 放行任意 https
// 图片（管理员可配外链背景图——仅图片面，脚本注入不受影响）。
// HSTS 仅在 TLS 启用时下发（关闭 TLS 时下发会导致 HTTP 访问被浏览器强制跳转）。
func securityHeaders(tlsEnabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline'; connect-src 'self' ws: wss:; img-src 'self' data: blob: https:; "+
				"style-src 'self' 'unsafe-inline'; font-src 'self'; "+
				"frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'")
		if tlsEnabled {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

// certLoader 面板证书文件动态加载器：TLS 握手时按证书文件 mtime 缓存加载，
// 续期/重签覆盖 panel.crt 后新握手自动使用新证书（免重启）。IP 证书（Let's Encrypt
// shortlived，约 6 天有效期）的自动续期依赖此机制热生效。重新加载失败时沿用已加载
// 证书，避免证书文件短暂异常导致服务中断。
type certLoader struct {
	certPath, keyPath string
	mu                sync.Mutex
	loaded            *tls.Certificate
	mtime             time.Time
}

func (l *certLoader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fi, err := os.Stat(l.certPath)
	if err != nil && l.loaded == nil {
		return nil, err // 首次加载即读不到证书：必须报错
	}
	if err == nil && (l.loaded == nil || !fi.ModTime().Equal(l.mtime)) {
		if c, loadErr := tls.LoadX509KeyPair(l.certPath, l.keyPath); loadErr == nil {
			l.loaded, l.mtime = &c, fi.ModTime()
		} else if l.loaded == nil {
			return nil, loadErr // 首次加载即失败：必须报错
		} else {
			slog.Warn("面板证书重新加载失败，沿用已加载证书", "err", loadErr)
		}
	}
	return l.loaded, nil
}

// firstPublicIPv4 取第一个公网 IPv4（无则空串），首启 Let's Encrypt IP 证书签发目标。
func firstPublicIPv4() string {
	for _, ip := range selfcert.PublicIPs() {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ""
}

// firstBootIssueIPCert 首启后台签发 Let's Encrypt IP 证书（install.sh 预检通过时写入
// tls.acme_first_boot 标记）：签发成功经 panelHook 回写到 config 生效路径，TLS 握手按
// mtime 动态加载、免重启换新；失败/超时保留兜底证书继续运行（降级红线：签发绝不影响
// 面板可用性）。120s 仅是"首启不无限等待"的观察窗口，超时后签发仍在后台继续，成功
// 结果不浪费（hook 照常回写）。
func firstBootIssueIPCert(cfg *config.Config, certMod *cert.Module, ip string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := certMod.IssuePublicCert(ip, setting.AcmeEmailDefault(ip, "")); err != nil {
			slog.Warn("首启 Let's Encrypt IP 证书签发失败，保留兜底证书继续运行（可稍后在系统设置重试）", "ip", ip, "err", err)
		} else {
			slog.Info("首启 Let's Encrypt IP 证书签发成功，已自动换新（免重启）", "ip", ip)
		}
	}()
	select {
	case <-done:
	case <-time.After(120 * time.Second):
		slog.Warn("首启 Let's Encrypt IP 证书签发超时（面板已用兜底证书运行），后台任务完成后若成功将自动换新", "ip", ip)
	}
}

func serve(srv *http.Server, cfg *config.Config, dataDir string, certMod *cert.Module) {
	var err error
	if cfg.Server.TLS.Enabled {
		cert, key := cfg.Server.TLS.Cert, cfg.Server.TLS.Key
		if cert == "" || key == "" {
			cert, key, err = selfcert.Ensure(filepath.Join(dataDir, "certs"))
			if err != nil {
				slog.Error("生成中间 CA 证书失败", "err", err)
				os.Exit(1)
			}
			slog.Info("已生成中间 CA 证书", "cert", cert)
			// 兜底证书路径写回 config：首启 LE 签发回写与后续自动续期依赖 config 中的生效路径
			cfg.Server.TLS.Cert, cfg.Server.TLS.Key = cert, key
			if cfg.Server.TLS.AcmeFirstBoot {
				// install.sh 预检通过：后台尝试 Let's Encrypt IP 证书（成功免重启换新，失败保留兜底）。
				// 一次性标记，进入签发流程即清除。
				cfg.Server.TLS.AcmeFirstBoot = false
				if ip := firstPublicIPv4(); ip != "" {
					slog.Info("检测到首启 Let's Encrypt 免费签发标记，后台签发中", "ip", ip)
					go firstBootIssueIPCert(cfg, certMod, ip)
				} else {
					slog.Warn("未探测到公网 IPv4，跳过首启 Let's Encrypt 签发（沿用内置 CA/自签兜底证书）")
				}
			}
			_ = cfg.Save(cfg.Path)
		} else if changed, migrateErr := selfcert.ReplaceSelfSigned(cert, key); migrateErr != nil {
			// 迁移失败不阻断启动：老系统 OpenSSL<3.5 无法用内置 ML-DSA CA 重签，保留现有证书继续跑
			slog.Warn("旧自签证书迁移失败，保留现有证书继续运行（内置 ML-DSA CA 签发需系统 OpenSSL 3.5+）", "err", migrateErr)
		} else if changed {
			slog.Info("旧自签证书已迁移到内置面板中间 CA", "cert", cert)
		}
		// 证书动态加载：握手时按 mtime 检测证书文件变化，自动续期（含 IP 短期证书）免重启生效。
		// NextProtos 与原 ListenAndServeTLS(cert, key) 默认行为一致（h2 + http/1.1）。
		srv.TLSConfig = &tls.Config{
			MinVersion:     tls.VersionTLS12,
			NextProtos:     []string{"h2", "http/1.1"},
			GetCertificate: (&certLoader{certPath: cert, keyPath: key}).get,
		}
		slog.Info("HTTPS 服务已启动", "addr", cfg.Server.Listen)
		err = srv.ListenAndServeTLS("", "")
	} else {
		slog.Warn("HTTPS 未启用（可在 config.yaml 中开启 server.tls.enabled）", "addr", cfg.Server.Listen)
		slog.Warn("TLS 关闭期间会话 Cookie 不携带 Secure 标志，凭据可能随明文请求泄露；建议尽快启用 HTTPS")
		err = srv.ListenAndServe()
	}
	if err != nil && err != http.ErrServerClosed {
		slog.Error("服务异常退出", "err", err)
		os.Exit(1)
	}
}
