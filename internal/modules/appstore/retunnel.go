package appstore

// ReTunnel 专属管理（rtps 服务端 / rtcp 客户端）。
//
// 两条管理通道：
//  1. CLI 直驱（无需密码）：rtps client issue 签发客户端（stdout 携带 24h 注册码）、
//     rtps admin reset-password、rtcp cert import 导入配对包、rtcp status 连接检测；
//     store.json 只读解析客户端/隧道列表。
//  2. Web 控制台代理（需 ReTunnel 管理密码）：POST /api/v2/clients、
//     clients/{id}/enroll-code 重生成注册码、clients/{id}/{action} 吊销轮换、
//     tunnels CRUD、clients/{id}/bundle 配对包下载——CSRF cookie + X-CSRF-Token
//     会话在面板内存缓存，401 自动重登一次。

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pelletier/go-toml/v2"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

func (m *Module) registerRetunnelRoutes(g gin.IRouter, rw gin.IRouter) {
	r := g.Group("/tunnel/retunnel")
	// N4：overview 在改密前返回 admin_one_time_password，viewer 不可读
	rw.GET("/apps/tunnel/retunnel/overview", m.rtOverview)
	r.POST("/issue", m.rtIssue)
	r.GET("/pairing", m.rtPairingDownload)
	r.POST("/console", m.rtConsole)
	r.GET("/bundle", m.rtBundleDownload)
	r.POST("/import", m.rtImportPairing)
	r.POST("/check", m.rtCheck)
	r.POST("/reset-password", m.rtResetPassword)
	r.POST("/uninstall", m.tunnelUninstall)
}

// rtSafePurgeDir 卸载清理目录的安全校验：仅允许应用专有目录前缀，
// 且深度 ≥3；系统关键根与面板自身根受保护。
func rtSafePurgeDir(dir string) bool {
	if dir == "" {
		return false
	}
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return false
	}
	abs = filepath.ToSlash(abs)
	// 深度下限：/opt/retunnel 形态（split 后 3 段）允许；/opt、/etc 等根（2 段）拒绝
	if abs == "/" || len(strings.Split(abs, "/")) < 3 {
		return false
	}
	allowed := false
	for _, prefix := range []string{"/opt/", "/srv/", "/root/", "/home/", "/var/lib/", "/etc/retunnel", "/var/log/retunnel"} {
		if strings.HasPrefix(abs, prefix) {
			allowed = true
			break
		}
	}
	if !allowed {
		return false
	}
	// N8：面板自身整棵树不可清除（旧逻辑只拒两个精确值，/opt/clupanel/data/certs-managed
	// 等子目录都能通过并在"卸载并清理"时被 RemoveAll）。
	if abs == "/opt/clupanel" || strings.HasPrefix(abs, "/opt/clupanel/") {
		return false
	}
	// 容器运行时存储根同样不可整目录清除
	for _, banned := range []string{"/var/lib/docker", "/var/lib/containerd", "/var/lib/kubelet"} {
		if abs == banned || strings.HasPrefix(abs, banned+"/") {
			return false
		}
	}
	return true
}

// tunnelUninstall 卸载非面板来源的隧道实例：systemd 服务（disable+删 unit）与
// Docker 容器（rm -f）。面板安装实例由前端分流走软件商店 /apps/:id/uninstall。
func (m *Module) tunnelUninstall(c *gin.Context) {
	var req struct {
		ID    string `binding:"required" json:"id"`
		Purge bool   `json:"purge"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok {
		core.Err(c, 404, "实例不存在或已失效，请重新扫描")
		return
	}
	switch inst.Source {
	case "system":
		unit := inst.Service
		// N7：双重校验（白名单字符 + .service 后缀，拒绝路径分隔符）
		if !unitNameRe.MatchString(unit) || strings.HasPrefix(unit, "clupanel") {
			core.Err(c, 400, "非法服务单元: "+unit)
			return
		}
		_, _, _ = execx.Run("tunnel", 60*time.Second, "systemctl", "disable", "--now", unit)
		_ = os.Remove(filepath.Join("/etc/systemd/system", unit))
		_, _, _ = execx.Run("tunnel", 30*time.Second, "systemctl", "daemon-reload")
		// unit 文件已删的 failed (not-found) 残留条目：reset-failed 清掉 systemd 里的
		// 失败记录，否则 list-units --all 会一直列出这个幽灵条目
		_, _, _ = execx.Run("tunnel", 30*time.Second, "systemctl", "reset-failed", unit)
		detail := "服务已停止并移除"
		if req.Purge {
			purged := false
			for _, dir := range []string{inst.ConfigDir, m.rtDataDir(inst)} {
				if rtSafePurgeDir(dir) {
					_ = os.RemoveAll(dir)
					purged = true
				}
			}
			if purged {
				detail += "，配置与数据目录已清理"
			}
		}
		slogTunnel("隧道服务已卸载", inst, unit)
		core.OK(c, gin.H{"ok": true, "detail": detail})
	case "docker":
		out, code, err := execx.Run("appstore", 60*time.Second, "docker", "rm", "-f", inst.Name)
		if err != nil {
			core.Err(c, 500, fmt.Sprintf("容器删除失败(exit %d): %s", code, strings.TrimSpace(out)))
			return
		}
		slogTunnel("隧道容器已卸载", inst, inst.Name)
		core.OK(c, gin.H{"ok": true, "detail": "容器已删除；宿主机挂载的配置文件保留，如需清理请用文件管理"})
	default:
		core.Err(c, 400, "该来源不支持在隧道页卸载（裸进程请自行停止）")
	}
}

// ---- 实例定位辅助 ----

// rtBinName 按工具 Key 返回二进制名。
func rtBinName(tool string) string {
	if tool == "retunnel-client" {
		return "rtcp"
	}
	return "rtps"
}

// rtBin 定位实例的二进制路径：panel 安装目录 → systemd ExecStart → PATH。
func (m *Module) rtBin(inst *tunnelInst) string {
	name := rtBinName(inst.Tool)
	if inst.Source == "panel" && inst.ConfigDir != "" {
		if dir, err := filepath.Abs(inst.ConfigDir); err == nil {
			p := filepath.Join(dir, name)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	if inst.Source == "system" && inst.Service != "" {
		if out, _, err := execx.Run("tunnel", 15*time.Second, "systemctl", "cat", inst.Service); err == nil {
			for _, line := range strings.Split(out, "\n") {
				toks := strings.Fields(strings.TrimSpace(line))
				if len(toks) > 0 && strings.HasPrefix(toks[0], "ExecStart=") {
					bin := strings.TrimPrefix(toks[0], "ExecStart=")
					if _, serr := os.Stat(bin); serr == nil {
						return bin
					}
				}
			}
		}
	}
	if out, _, err := execx.Run("tunnel", 5*time.Second, "which", name); err == nil {
		if p := strings.TrimSpace(out); p != "" {
			return p
		}
	}
	return ""
}

// rtConfigPath 实例主配置文件（server.toml / client.toml）。
func (m *Module) rtConfigPath(inst *tunnelInst) string {
	name := "server.toml"
	if inst.Tool == "retunnel-client" {
		name = "client.toml"
	}
	if len(inst.ConfigFiles) > 0 {
		for _, f := range inst.ConfigFiles {
			if strings.EqualFold(filepath.Base(f), name) {
				return f
			}
		}
		return inst.ConfigFiles[0]
	}
	if inst.ConfigDir != "" {
		if dir, err := filepath.Abs(inst.ConfigDir); err == nil {
			return filepath.Join(dir, name)
		}
	}
	return ""
}

// rtDataDir 解析实例数据目录（config data_dir，默认 "data"，相对配置目录）。
func (m *Module) rtDataDir(inst *tunnelInst) string {
	cfgPath := m.rtConfigPath(inst)
	dataDir := "data"
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var cfg struct {
			DataDir string `toml:"data_dir"`
		}
		if toml.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.DataDir) != "" {
			dataDir = cfg.DataDir
		}
	}
	base := inst.ConfigDir
	if base == "" {
		base = filepath.Dir(cfgPath)
	}
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	if filepath.IsAbs(dataDir) {
		return filepath.Clean(dataDir)
	}
	return filepath.Join(base, dataDir)
}

// rtWebAddr 从 server.toml 解析 [web] addr（默认 127.0.0.1:7500）与 tls 开关。
func (m *Module) rtWebInfo(inst *tunnelInst) (addr string, tlsOn bool, enroll bool) {
	addr = "127.0.0.1:7500"
	cfgPath := m.rtConfigPath(inst)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return
	}
	var cfg struct {
		Web struct {
			Addr          string `toml:"addr"`
			TLS           bool   `toml:"tls"`
			EnrollEnabled bool   `toml:"enroll_enabled"`
		} `toml:"web"`
	}
	if toml.Unmarshal(raw, &cfg) != nil {
		return
	}
	if strings.TrimSpace(cfg.Web.Addr) != "" {
		addr = cfg.Web.Addr
	}
	return addr, cfg.Web.TLS, cfg.Web.EnrollEnabled
}

// ---- store.json 只读解析 ----

type rtClientRec struct {
	ID            string    `json:"id"`
	Remark        string    `json:"remark"`
	CertSN        uint64    `json:"cert_sn"`
	CreatedAt     time.Time `json:"created_at"`
	Revoked       bool      `json:"revoked"`
	EnrollCode    string    `json:"enroll_code,omitempty"`
	EnrollExpires time.Time `json:"enroll_expires,omitempty"`
}

type rtTunnelRec struct {
	ID       string `json:"id"`
	ClientID string `json:"client_id"`
	Mode     string `json:"mode"`
	Port     uint32 `json:"port"`
	Host     string `json:"host"`
	Shared   bool   `json:"shared,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Remark   string `json:"remark"`
}

type rtStoreSnapshot struct {
	Clients map[string]*rtClientRec `json:"clients"`
	Tunnels map[string]*rtTunnelRec `json:"tunnels"`
	Admin   *struct {
		PasswordHash string `json:"password_hash"`
		MustChange   bool   `json:"must_change"`
	} `json:"admin"`
}

func (m *Module) rtReadStore(dataDir string) *rtStoreSnapshot {
	raw, err := os.ReadFile(filepath.Join(dataDir, "store.json"))
	if err != nil {
		return &rtStoreSnapshot{Clients: map[string]*rtClientRec{}, Tunnels: map[string]*rtTunnelRec{}}
	}
	var snap rtStoreSnapshot
	if json.Unmarshal(raw, &snap) != nil {
		return &rtStoreSnapshot{Clients: map[string]*rtClientRec{}, Tunnels: map[string]*rtTunnelRec{}}
	}
	if snap.Clients == nil {
		snap.Clients = map[string]*rtClientRec{}
	}
	if snap.Tunnels == nil {
		snap.Tunnels = map[string]*rtTunnelRec{}
	}
	return &snap
}

// ---- 概览 ----

func (m *Module) rtOverview(c *gin.Context) {
	inst, ok := m.resolveTunnelInst(c.Query("id"))
	if !ok || (inst.Tool != "retunnel-server" && inst.Tool != "retunnel-client") {
		core.Err(c, 404, "ReTunnel 实例不存在或已失效，请重新扫描")
		return
	}
	dataDir := m.rtDataDir(inst)
	out := gin.H{
		"id": inst.ID, "tool": inst.Tool, "name": inst.Name, "source": inst.Source,
		"status": inst.Status, "config_file": m.rtConfigPath(inst),
		"bin": m.rtBin(inst), "data_dir": dataDir,
	}
	if inst.Tool == "retunnel-server" {
		webAddr, tlsOn, enroll := m.rtWebInfo(inst)
		out["web_addr"] = webAddr
		out["web_tls"] = tlsOn
		out["enroll_enabled"] = enroll
		snap := m.rtReadStore(dataDir)
		clients := []gin.H{}
		for id, cl := range snap.Clients {
			clients = append(clients, gin.H{
				"id": id, "remark": cl.Remark, "created_at": cl.CreatedAt.Unix(),
				"revoked":        cl.Revoked,
				"has_code":       cl.EnrollCode != "" && (cl.EnrollExpires.IsZero() || cl.EnrollExpires.After(time.Now())),
				"enroll_expires": unixOrZero(cl.EnrollExpires),
			})
		}
		tunnels := []gin.H{}
		for id, t := range snap.Tunnels {
			tunnels = append(tunnels, gin.H{
				"id": id, "client_id": t.ClientID, "mode": t.Mode, "port": t.Port,
				"host": t.Host, "shared": t.Shared, "disabled": t.Disabled, "remark": t.Remark,
			})
		}
		out["clients"] = clients
		out["tunnels"] = tunnels
		out["admin_must_change"] = snap.Admin != nil && snap.Admin.MustChange
		// 一次性管理员密码（改密后文件自动删除）
		if raw, err := os.ReadFile(filepath.Join(dataDir, "admin-one-time-password.txt")); err == nil {
			out["admin_one_time_password"] = strings.TrimSpace(string(raw))
		}
		// CLI 签发产生的配对包 zip
		zips := []string{}
		if matches, _ := filepath.Glob(filepath.Join(dataDir, "pairing-*.zip")); len(matches) > 0 {
			for _, p := range matches {
				zips = append(zips, filepath.Base(p))
			}
		}
		out["pairing_zips"] = zips
	} else {
		raw, _ := os.ReadFile(m.rtConfigPath(inst))
		var cfg struct {
			ClientID   string `toml:"client_id"`
			ServerAddr string `toml:"server_addr"`
		}
		_ = toml.Unmarshal(raw, &cfg)
		out["client_id"] = cfg.ClientID
		out["server_addr"] = cfg.ServerAddr
		_, err := os.Stat(filepath.Join(dataDir, "client.pem"))
		out["identity_ready"] = err == nil
		out["bootstrap_addr"] = "127.0.0.1:8800"
	}
	core.OK(c, out)
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// ---- CLI：签发客户端（注册码直出）----

func (m *Module) rtIssue(c *gin.Context) {
	var req struct {
		ID       string `binding:"required" json:"id"`
		ClientID string `binding:"required" json:"client_id"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok || inst.Tool != "retunnel-server" {
		core.Err(c, 404, "ReTunnel 服务端实例不存在或已失效")
		return
	}
	if !rtClientIDRe.MatchString(req.ClientID) {
		core.Err(c, 400, "客户端 ID 非法（小写字母数字与短横线）")
		return
	}
	hint := "客户端在 127.0.0.1:8800 引导页选「注册码」填服务端地址与此码完成接入；" +
		"远程客户端需在 server.toml [web] 配置公网监听 + TLS（tls = true + 证书），或改用配对包导入。"
	// 首选：Web 控制台 API（运行中的服务持数据目录锁，控制台是运行时正规管理面，无中断）
	if req.Password != "" {
		webAddr, webTLS, _ := m.rtWebInfo(inst)
		status, data, err := m.rtConsoleCall(inst, webAddr, webTLS, req.Password, "POST", "/api/v2/clients", map[string]any{"id": req.ClientID})
		if err != nil {
			core.Err(c, 502, "控制台调用失败: "+err.Error())
			return
		}
		if status != 200 {
			core.Err(c, status, "签发失败: "+apiMsgOf(data, status))
			return
		}
		var env struct {
			Data struct {
				ID         string `json:"id"`
				EnrollCode string `json:"enroll_code"`
			} `json:"data"`
		}
		_ = json.Unmarshal(data, &env)
		slogTunnel("ReTunnel 客户端已签发（控制台）", inst, req.ClientID)
		core.OK(c, gin.H{"client_id": env.Data.ID, "enroll_code": env.Data.EnrollCode, "via": "console", "hint": hint})
		return
	}
	// 无密码：CLI 离线签发——数据目录被运行中的服务 flock 锁定，自动停服→签发→启服
	bin := m.rtBin(inst)
	if bin == "" {
		core.Err(c, 400, "未找到 rtps 二进制")
		return
	}
	dataDir := m.rtDataDir(inst)
	outDir := filepath.Join(dataDir, "pairing-"+req.ClientID)
	_ = os.RemoveAll(outDir)
	if inst.RestartKind != "systemd" || inst.Service == "" {
		core.Err(c, 400, "该实例非 systemd 托管，无法自动停启；请填写 Web 管理密码走控制台签发（无中断）")
		return
	}
	if _, scode, serr := execx.Run("tunnel", 30*time.Second, "systemctl", "stop", inst.Service); serr != nil || scode != 0 {
		core.Err(c, 500, "停服失败（CLI 签发需短暂停服窗口）")
		return
	}
	startAgain := func() error {
		if _, _, err := execx.Run("tunnel", 60*time.Second, "systemctl", "start", inst.Service); err != nil {
			return fmt.Errorf("签发后启服失败，请手动执行 systemctl start %s", inst.Service)
		}
		return nil
	}
	out, code, err := execx.Run("tunnel", 60*time.Second, bin, "client", "issue", "--data", dataDir, "--id", req.ClientID, "--out", outDir)
	if err != nil {
		_ = startAgain()
		msg := strings.TrimSpace(out)
		if code == 0 {
			msg = err.Error()
		}
		core.Err(c, 400, "签发失败: "+msg)
		return
	}
	if serr := startAgain(); serr != nil {
		core.Err(c, 500, serr.Error())
		return
	}
	// stdout 形如：Enrollment code (valid 24h): <code>
	enrollCode := ""
	for _, line := range strings.Split(out, "\n") {
		if idx := strings.Index(line, "Enrollment code (valid 24h):"); idx >= 0 {
			enrollCode = strings.TrimSpace(line[idx+len("Enrollment code (valid 24h):"):])
		}
	}
	if enrollCode == "" {
		core.Err(c, 500, "签发完成但未从输出中解析到注册码: "+strings.TrimSpace(out))
		return
	}
	// 打包配对目录为 zip 供下载
	zipPath := filepath.Join(dataDir, "pairing-"+req.ClientID+".zip")
	if err := rtZipDir(outDir, zipPath); err != nil {
		core.Err(c, 500, "配对包打包失败: "+err.Error())
		return
	}
	slogTunnel("ReTunnel 客户端已签发（CLI 停服窗口）", inst, req.ClientID)
	core.OK(c, gin.H{
		"client_id": req.ClientID, "enroll_code": enrollCode, "via": "cli",
		"zip": filepath.Base(zipPath), "hint": hint,
	})
}

// rtClientIDRe 与 ReTunnel bridge.ValidClientID 同口径（小写字母数字短横线）。
var rtClientIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$|^_[a-z0-9_-]{2,62}$`)

// rtZipDir 目录打包为 zip（top-level 文件）。
func rtZipDir(dir, dst string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	buf := &bytes.Buffer{}
	w := zip.NewWriter(buf)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		f, err := w.Create(e.Name())
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(dst, buf.Bytes(), 0o600)
}

// rtZipFingerprint 从配对包 zip 内提取 fingerprint.txt 首行。
func rtZipFingerprint(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "fingerprint.txt") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		raw, _ := io.ReadAll(io.LimitReader(rc, 4<<10))
		return strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
	}
	return ""
}

// rtPairingDownload 下载 CLI 签发产生的配对包 zip。
func (m *Module) rtPairingDownload(c *gin.Context) {
	inst, ok := m.resolveTunnelInst(c.Query("id"))
	if !ok || inst.Tool != "retunnel-server" {
		core.Err(c, 404, "实例不存在")
		return
	}
	name := filepath.Base(c.Query("zip"))
	if !strings.HasPrefix(name, "pairing-") || !strings.HasSuffix(name, ".zip") || strings.Contains(name, "..") {
		core.Err(c, 400, "文件名非法")
		return
	}
	data, err := os.ReadFile(filepath.Join(m.rtDataDir(inst), name))
	if err != nil {
		core.Err(c, 404, "配对包不存在")
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	c.Data(200, "application/zip", data)
}

// ---- Web 控制台代理 ----

// rtConsoleSession 缓存的控制台会话（cookie+CSRF）。
type rtConsoleSession struct {
	mu       sync.Mutex
	password string
	base     string
	client   *http.Client
	cookies  []*http.Cookie
	csrf     string
	at       time.Time
}

var (
	rtConsoleMu           sync.Mutex
	rtConsoleSessions     = map[string]*rtConsoleSession{} // key: inst.ID + "|" + password
	rtConsoleMaxSessions             = 64                  // N27：缓存上限，超出淘汰最久未用的会话
)

// rtConsoleCall 代理一次控制台 API 调用；401 自动重登一次。
func (m *Module) rtConsoleCall(inst *tunnelInst, webAddr string, webTLS bool, password, method, path string, body any) (int, json.RawMessage, error) {
	scheme := "http"
	if webTLS {
		scheme = "https"
	}
	base := scheme + "://" + webAddr
	key := inst.ID + "|" + password
	rtConsoleMu.Lock()
	sess := rtConsoleSessions[key]
	if sess == nil {
		jar, _ := cookiejar.New(nil)
		sess = &rtConsoleSession{
			password: password,
			base:     base,
			client: &http.Client{
				Timeout:   20 * time.Second,
				Jar:       jar,
				Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: webTLS}},
			},
		}
		rtConsoleSessions[key] = sess
		// N27：缓存无上限且 key 含口令——超过上限时按最近使用时间淘汰，防止长驻增长
		if len(rtConsoleSessions) > rtConsoleMaxSessions {
			oldestKey, oldestAt := "", time.Now()
			for k, s := range rtConsoleSessions {
				if oldestKey == "" || s.at.Before(oldestAt) {
					oldestKey, oldestAt = k, s.at
				}
			}
			if oldestKey != "" {
				delete(rtConsoleSessions, oldestKey)
			}
		}
	} else {
		sess.mu.Lock()
		sess.at = time.Now()
		sess.mu.Unlock()
	}
	rtConsoleMu.Unlock()

	status, data, err := sess.call(method, path, body)
	if err == nil && status == 401 {
		// 会话失效：重登一次
		sess.mu.Lock()
		sess.cookies = nil
		sess.csrf = ""
		sess.mu.Unlock()
		if lerr := sess.login(password); lerr != nil {
			return 0, nil, lerr
		}
		status, data, err = sess.call(method, path, body)
	}
	return status, data, err
}

// login 完整登录流程：csrf → login。
func (s *rtConsoleSession) login(password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.at) < 5*time.Minute && s.csrf != "" {
		return nil
	}
	code, data, err := s.do("GET", "/api/v2/auth/csrf", nil, false)
	if err != nil || code != 200 {
		return fmt.Errorf("控制台不可达（%s）%s", s.base, errStringOrEmpty(err))
	}
	var csrfResp struct {
		Code int `json:"code"`
		Data struct {
			CSRF string `json:"csrf"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &csrfResp) != nil || csrfResp.Data.CSRF == "" {
		return fmt.Errorf("获取控制台 CSRF 失败")
	}
	s.cookies = s.client.Jar.Cookies(mustParse(s.base))
	body := map[string]string{"account": "admin", "password": password}
	payload, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", s.base+"/api/v2/auth/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfResp.Data.CSRF)
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("控制台登录失败: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var loginResp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			CSRF    string `json:"csrf"`
			Session struct {
				Admin      bool `json:"admin"`
				MustChange bool `json:"mustChange"`
			} `json:"session"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &loginResp) != nil || resp.StatusCode != 200 || loginResp.Code != 200 {
		return fmt.Errorf("控制台登录失败: %s", strings.TrimSpace(apiMsgOf(raw, resp.StatusCode)))
	}
	s.csrf = loginResp.Data.CSRF
	s.at = time.Now()
	return nil
}

// call 单次 API 调用（自动确保已登录）。
func (s *rtConsoleSession) call(method, path string, body any) (int, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.csrf == "" {
		s.mu.Unlock()
		err := s.login(s.password)
		s.mu.Lock()
		if err != nil {
			return 0, nil, err
		}
	}
	return s.do(method, path, body, true)
}

// do 底层请求（需已持锁或登录前阶段）。
func (s *rtConsoleSession) do(method, path string, body any, withCSRF bool) (int, []byte, error) {
	var payload io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, s.base+path, payload)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if withCSRF && s.csrf != "" {
		req.Header.Set("X-CSRF-Token", s.csrf)
	}
	if u, perr := url.Parse(s.base); perr == nil {
		for _, ck := range s.cookies {
			req.AddCookie(ck)
		}
		_ = u
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, raw, nil
}

func mustParse(base string) *url.URL {
	u, _ := url.Parse(base)
	return u
}

func apiMsgOf(raw []byte, status int) string {
	var env struct {
		Msg string `json:"msg"`
	}
	if json.Unmarshal(raw, &env) == nil && env.Msg != "" {
		return env.Msg
	}
	return fmt.Sprintf("HTTP %d", status)
}

func errStringOrEmpty(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// rtConsole 控制台代理端点：body {id, password, op, ...params}。
func (m *Module) rtConsole(c *gin.Context) {
	var req struct {
		ID       string          `binding:"required" json:"id"`
		Password string          `binding:"required" json:"password"`
		Op       string          `binding:"required" json:"op"`
		ClientID string          `json:"client_id"`
		Action   string          `json:"action"`
		TunnelID string          `json:"tunnel_id"`
		Params   json.RawMessage `json:"params"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok || inst.Tool != "retunnel-server" {
		core.Err(c, 404, "ReTunnel 服务端实例不存在或已失效")
		return
	}
	webAddr, webTLS, enroll := m.rtWebInfo(inst)
	_ = enroll
	if webAddr == "" {
		core.Err(c, 400, "无法解析 Web 控制台地址（server.toml [web] addr）")
		return
	}
	method, path := "", ""
	var body any
	switch req.Op {
	case "clients":
		method, path = "GET", "/api/v2/clients"
	case "tunnels":
		method, path = "GET", "/api/v2/proxies"
	case "create-client":
		if req.ClientID == "" {
			core.Err(c, 400, "缺少 client_id")
			return
		}
		method, path = "POST", "/api/v2/clients"
		body = map[string]any{"id": req.ClientID}
	case "regen-code":
		if req.ClientID == "" {
			core.Err(c, 400, "缺少 client_id")
			return
		}
		method, path = "POST", "/api/v2/clients/"+url.PathEscape(req.ClientID)+"/enroll-code"
	case "client-action":
		if req.ClientID == "" || req.Action == "" {
			core.Err(c, 400, "缺少 client_id 或 action")
			return
		}
		if req.Action != "revoke" && req.Action != "rotate" {
			core.Err(c, 400, "action 仅支持 revoke/rotate")
			return
		}
		method, path = "POST", "/api/v2/clients/"+url.PathEscape(req.ClientID)+"/"+req.Action
	case "create-tunnel":
		method, path = "POST", "/api/v2/tunnels"
		if len(req.Params) > 0 {
			var p map[string]any
			if json.Unmarshal(req.Params, &p) == nil {
				body = p
			}
		}
		if body == nil {
			core.Err(c, 400, "缺少隧道参数")
			return
		}
	case "tunnel-action":
		if req.TunnelID == "" || req.Action == "" {
			core.Err(c, 400, "缺少 tunnel_id 或 action")
			return
		}
		if req.Action != "start" && req.Action != "stop" && req.Action != "delete" {
			core.Err(c, 400, "action 仅支持 start/stop/delete")
			return
		}
		method, path = "POST", "/api/v2/tunnels/"+url.PathEscape(req.TunnelID)+"/"+req.Action
	case "change-password":
		var p struct {
			Old string `json:"old"`
			New string `json:"new"`
		}
		if json.Unmarshal(req.Params, &p) != nil || p.Old == "" || p.New == "" {
			core.Err(c, 400, "缺少 old/new 密码")
			return
		}
		method, path = "POST", "/api/v2/auth/change-password"
		body = map[string]string{"old_password": p.Old, "new_password": p.New}
		// 改密成功后作废该实例全部缓存会话
		defer func() {
			rtConsoleMu.Lock()
			for k := range rtConsoleSessions {
				if strings.HasPrefix(k, inst.ID+"|") {
					delete(rtConsoleSessions, k)
				}
			}
			rtConsoleMu.Unlock()
		}()
	case "bundle":
		// 配对包下载走 GET /bundle（流式），此处不支持
		core.Err(c, 400, "bundle 请使用 GET /tunnel/retunnel/bundle")
		return
	default:
		core.Err(c, 400, "未知操作: "+req.Op)
		return
	}
	status, data, err := m.rtConsoleCall(inst, webAddr, webTLS, req.Password, method, path, body)
	if err != nil {
		core.Err(c, 502, "控制台调用失败: "+err.Error())
		return
	}
	if status == 403 {
		core.Err(c, 403, "控制台拒绝（首次登录需在 Web 控制台修改初始密码后再试，或密码错误）")
		return
	}
	if status != 200 {
		core.Err(c, status, "控制台返回错误: "+apiMsgOf(data, status))
		return
	}
	// 透传 JSON envelope
	var env map[string]any
	if json.Unmarshal(data, &env) != nil {
		core.Err(c, 502, "控制台响应解析失败")
		return
	}
	core.OK(c, env["data"])
}

// rtBundleDownload 经控制台下载客户端配对包 zip（需 Web 管理密码）。
func (m *Module) rtBundleDownload(c *gin.Context) {
	id := c.Query("id")
	password := c.Query("password")
	clientID := c.Query("client")
	if id == "" || password == "" || clientID == "" {
		core.Err(c, 400, "缺少 id/password/client 参数")
		return
	}
	inst, ok := m.resolveTunnelInst(id)
	if !ok || inst.Tool != "retunnel-server" {
		core.Err(c, 404, "实例不存在")
		return
	}
	webAddr, webTLS, _ := m.rtWebInfo(inst)
	scheme := "http"
	if webTLS {
		scheme = "https"
	}
	base := scheme + "://" + webAddr
	// 独立会话：csrf → login → GET bundle
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 30 * time.Second, Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: webTLS}}}
	getCSRF := func() string {
		resp, err := client.Get(base + "/api/v2/auth/csrf")
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var env struct {
			Data struct {
				CSRF string `json:"csrf"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &env)
		return env.Data.CSRF
	}
	csrf := getCSRF()
	payload, _ := json.Marshal(map[string]string{"account": "admin", "password": password})
	req, _ := http.NewRequest("POST", base+"/api/v2/auth/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := client.Do(req)
	if err != nil {
		core.Err(c, 502, "控制台不可达: "+err.Error())
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		core.Err(c, 401, "控制台登录失败: "+apiMsgOf(raw, resp.StatusCode))
		return
	}
	bundleReq, _ := http.NewRequest("GET", base+"/api/v2/clients/"+url.PathEscape(clientID)+"/bundle", nil)
	bundleReq.Header.Set("X-CSRF-Token", csrf)
	bundleResp, err := client.Do(bundleReq)
	if err != nil {
		core.Err(c, 502, "配对包下载失败: "+err.Error())
		return
	}
	defer bundleResp.Body.Close()
	if bundleResp.StatusCode != 200 {
		raw2, _ := io.ReadAll(io.LimitReader(bundleResp.Body, 64<<10))
		core.Err(c, bundleResp.StatusCode, "配对包获取失败: "+apiMsgOf(raw2, bundleResp.StatusCode))
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", clientID+"-pairing.zip"))
	c.Data(200, "application/zip", streamBytes(c.Request.Context(), bundleResp.Body))
}

func streamBytes(ctx interface{ Done() <-chan struct{} }, r io.Reader) []byte {
	data, _ := io.ReadAll(r)
	return data
}

// ---- 客户端：导入配对包 / 连接检测 ----

func (m *Module) rtImportPairing(c *gin.Context) {
	id := c.PostForm("id")
	clientID := strings.TrimSpace(c.PostForm("client_id"))
	fingerprint := strings.TrimSpace(c.PostForm("fingerprint"))
	if id == "" || clientID == "" {
		core.Err(c, 400, "缺少 id 或 client_id")
		return
	}
	inst, ok := m.resolveTunnelInst(id)
	if !ok || inst.Tool != "retunnel-client" {
		core.Err(c, 404, "ReTunnel 客户端实例不存在或已失效")
		return
	}
	file, err := c.FormFile("bundle")
	if err != nil {
		core.Err(c, 400, "请上传配对包 zip")
		return
	}
	bin := m.rtBin(inst)
	if bin == "" {
		core.Err(c, 400, "未找到 rtcp 二进制")
		return
	}
	dataDir := m.rtDataDir(inst)
	tmp := filepath.Join(dataDir, "import-"+fmt.Sprint(time.Now().Unix())+".zip")
	if err := c.SaveUploadedFile(file, tmp); err != nil {
		core.Err(c, 500, "保存上传文件失败: "+err.Error())
		return
	}
	defer os.Remove(tmp)
	// cert import 强制要求 --expected-fingerprint（防导错包）：优先用上传值，
	// 未填时从配对包内 fingerprint.txt 自动提取
	if fingerprint == "" {
		if fp := rtZipFingerprint(tmp); fp != "" {
			fingerprint = fp
		}
	}
	args := []string{"cert", "import", "--bundle", tmp, "--data", dataDir, "--id", clientID}
	if fingerprint != "" {
		args = append(args, "--expected-fingerprint", fingerprint)
	} else {
		core.Err(c, 400, "配对包内缺少 fingerprint.txt，请手动填写服务端指纹（SPKI SHA-256）")
		return
	}
	// cert import 是离线命令：运行中的客户端持数据目录锁，需停服窗口
	stopped := false
	if inst.RestartKind == "systemd" && inst.Service != "" {
		if _, scode, serr := execx.Run("tunnel", 30*time.Second, "systemctl", "stop", inst.Service); serr == nil && scode == 0 {
			stopped = true
		}
	}
	out, code, err := execx.Run("tunnel", 60*time.Second, bin, args...)
	if err != nil && code != 0 {
		if stopped {
			_, _, _ = execx.Run("tunnel", 60*time.Second, "systemctl", "start", inst.Service)
		}
		core.Err(c, 400, "导入失败: "+strings.TrimSpace(out))
		return
	}
	// 导入成功后重启客户端服务开始转发
	if inst.RestartKind != "" {
		if _, rerr := m.restartTunnelInst(inst); rerr != nil {
			core.OK(c, gin.H{"ok": true, "restart": "导入成功但重启失败: " + rerr.Error() + "，请手动重启"})
			return
		}
	} else if stopped {
		_, _, _ = execx.Run("tunnel", 60*time.Second, "systemctl", "start", inst.Service)
	}
	slogTunnel("ReTunnel 配对包已导入", inst, clientID)
	core.OK(c, gin.H{"ok": true, "restart": "，服务已重启并开始转发"})
}

// rtResetPassword 重置 Web 管理员密码：停服 → rtps admin reset-password → 启服 → 回显新密码。
// 适用场景：一次性密码文件已被服务重启清除（admin 存在时每次启动都删除该文件）且密码丢失。
func (m *Module) rtResetPassword(c *gin.Context) {
	var req struct {
		ID string `binding:"required" json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok || inst.Tool != "retunnel-server" {
		core.Err(c, 404, "ReTunnel 服务端实例不存在或已失效")
		return
	}
	bin := m.rtBin(inst)
	if bin == "" {
		core.Err(c, 400, "未找到 rtps 二进制")
		return
	}
	if inst.RestartKind != "systemd" || inst.Service == "" {
		core.Err(c, 400, "该实例非 systemd 托管，请在服务器上手动执行 "+rtBinName(inst.Tool)+" admin reset-password --data <数据目录>")
		return
	}
	if _, scode, serr := execx.Run("tunnel", 30*time.Second, "systemctl", "stop", inst.Service); serr != nil || scode != 0 {
		core.Err(c, 500, "停服失败")
		return
	}
	out, _, err := execx.Run("tunnel", 60*time.Second, bin, "admin", "reset-password", "--data", m.rtDataDir(inst))
	if _, _, serr := execx.Run("tunnel", 60*time.Second, "systemctl", "start", inst.Service); serr != nil {
		_ = err
	}
	password := ""
	for _, line := range strings.Split(out, "\n") {
		if idx := strings.Index(line, "One-time administrator password:"); idx >= 0 {
			password = strings.TrimSpace(line[idx+len("One-time administrator password:"):])
		}
	}
	if password == "" {
		core.Err(c, 500, "重置完成但未解析到新密码: "+strings.TrimSpace(out))
		return
	}
	slogTunnel("ReTunnel 管理员密码已重置", inst, "")
	core.OK(c, gin.H{"password": password})
}

func (m *Module) rtCheck(c *gin.Context) {
	var req struct {
		ID string `binding:"required" json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	inst, ok := m.resolveTunnelInst(req.ID)
	if !ok || (inst.Tool != "retunnel-server" && inst.Tool != "retunnel-client") {
		core.Err(c, 404, "实例不存在")
		return
	}
	if inst.Tool == "retunnel-client" {
		bin := m.rtBin(inst)
		if bin == "" {
			core.Err(c, 400, "未找到 rtcp 二进制")
			return
		}
		cfgPath := m.rtConfigPath(inst)
		if abs, aerr := filepath.Abs(cfgPath); aerr == nil {
			cfgPath = abs
		}
		out, _, err := execx.Run("tunnel", 30*time.Second, bin, "status", "--config", cfgPath)
		if err != nil {
			// status 失败也会输出诊断信息
			core.OK(c, gin.H{"ok": false, "detail": strings.TrimSpace(out)})
			return
		}
		core.OK(c, gin.H{"ok": true, "detail": strings.TrimSpace(out)})
		return
	}
	// 服务端：Web 控制台探活
	webAddr, webTLS, _ := m.rtWebInfo(inst)
	scheme := "http"
	if webTLS {
		scheme = "https"
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := client.Get(scheme + "://" + webAddr + "/api/v2/auth/csrf")
	if err != nil {
		core.OK(c, gin.H{"ok": false, "detail": "Web 控制台不可达: " + err.Error()})
		return
	}
	resp.Body.Close()
	core.OK(c, gin.H{"ok": resp.StatusCode < 500, "detail": fmt.Sprintf("Web 控制台 %s 响应 %d", webAddr, resp.StatusCode)})
}
