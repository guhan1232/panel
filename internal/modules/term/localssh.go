// localssh.go —— 本机 SSH 服务管理（面板所在服务器）：修改本机登录密码、
// 生成/部署密钥启用密钥登录、密码登录开关（防自锁）、连接配置信息。
// 全部在本机直接执行（execx），不走 SSH 拨号；仅支持 Linux，
// sshd_config 修改均先备份、经 sshd -t 语法校验与 sshd -T 生效值验证，失败自动回滚。
package term

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	gossh "golang.org/x/crypto/ssh"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/keyref"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// ---- 命令执行边界（离线测试使用替身，绝不触碰宿主 sshd） ----

var (
	runLocal       = execx.Run
	runLocalStdin  = execx.RunStdin
	runLocalShell  = execx.RunShell
	sshdConfigPath = "/etc/ssh/sshd_config"
	sshdIncludeDir = "/etc/ssh/sshd_config.d"
)

// RegisterLocalSSH 本机 SSH 管理路由（挂 Admin/Operator 组，与终端同门槛）。
func RegisterLocalSSH(api gin.IRouter) {
	g := api.Group("/term/localssh")
	g.GET("/status", localSSHStatus)
	g.POST("/password", localSSHPassword)
	g.POST("/keygen", localSSHKeygen)
	g.POST("/enable-key", localSSHEnableKey)
	g.POST("/password-auth", localSSHPasswordAuth)
	g.GET("/config-info", localSSHConfigInfo)
}

// localSSHIsLinux 平台判定（测试可替身；本机 SSH 管理仅支持 Linux 服务器）。
var localSSHIsLinux = func() bool { return runtime.GOOS == "linux" }

func localUnsupported(c *gin.Context) bool {
	if localSSHIsLinux() {
		return false
	}
	core.Err(c, 400, "本机 SSH 服务管理仅支持 Linux 服务器（面板 Windows 桌面版不适用）")
	return true
}

// ---- 状态探测 ----

// AuthKeyFP authorized_keys 中一条公钥的指纹信息。
type AuthKeyFP struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
}

// LocalSSHStatus 本机 SSH 服务状态总览。
type LocalSSHStatus struct {
	Supported       bool        `json:"supported"`
	Running         bool        `json:"running"`
	ServiceName     string      `json:"service_name"`
	Port            int         `json:"port"`
	PasswordAuth    bool        `json:"password_auth"`
	PubkeyAuth      bool        `json:"pubkey_auth"`
	PermitRootLogin string      `json:"permit_root_login"`
	CurrentUser     string      `json:"current_user"`
	HomeDir         string      `json:"home_dir"`
	AuthKeys        []AuthKeyFP `json:"auth_keys"`
	ConfigPath      string      `json:"config_path"`
}

// parseSshdT 解析 sshd -T 有效配置输出（键小写）。
func parseSshdT(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) >= 2 {
			m[strings.ToLower(f[0])] = strings.ToLower(f[1])
		}
	}
	return m
}

// sshdTOutput 获取 sshd 有效配置（sshd -T），路径逐个尝试（发行版差异）。
func sshdTOutput() (string, error) {
	for _, bin := range []string{"sshd", "/usr/sbin/sshd", "/usr/local/sbin/sshd"} {
		if out, code, err := runLocal("localssh", 8*time.Second, bin, "-T"); err == nil && code == 0 {
			return out, nil
		}
	}
	return "", errors.New("无法获取 sshd 有效配置（sshd -T 失败）")
}

// sshdService 探测 sshd 服务名与运行状态（Debian 名 ssh、RHEL 名 sshd）。
func sshdService() (name string, running bool) {
	for _, svc := range []string{"sshd", "ssh"} {
		if _, code, err := runLocal("localssh", 8*time.Second, "systemctl", "is-active", "--quiet", svc); err == nil && code == 0 {
			return svc, true
		}
		if _, code, err := runLocal("localssh", 8*time.Second, "systemctl", "is-enabled", "--quiet", svc); err == nil && code == 0 {
			return svc, false
		}
	}
	if _, code, err := runLocal("localssh", 8*time.Second, "service", "sshd", "status"); err == nil && code == 0 {
		return "sshd", true
	}
	return "", false
}

// parseAuthorizedKeysFile 解析 authorized_keys 内容为指纹列表（跳过空行/注释行）。
func parseAuthorizedKeysFile(content string) []AuthKeyFP {
	var out []AuthKeyFP
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, comment, _, _, err := gossh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			continue
		}
		out = append(out, AuthKeyFP{Type: key.Type(), Fingerprint: gossh.FingerprintSHA256(key), Comment: comment})
	}
	return out
}

func localSSHStatus(c *gin.Context) {
	if localUnsupported(c) {
		return
	}
	st := LocalSSHStatus{Supported: true, Port: 22, PasswordAuth: true, PubkeyAuth: true,
		PermitRootLogin: "prohibit-password", ConfigPath: sshdConfigPath}
	// 主目录以 HOME 环境变量为准（面板服务场景即运行用户家目录），user.Current 兜底
	st.HomeDir, _ = os.UserHomeDir()
	if cur, err := user.Current(); err == nil {
		st.CurrentUser = cur.Username
		if st.HomeDir == "" {
			st.HomeDir = cur.HomeDir
		}
	}
	// 有效配置优先（sshd -T 含 Include 生效值），失败回退主配置文本解析
	if out, err := sshdTOutput(); err == nil {
		m := parseSshdT(out)
		st.Port, _ = strconv.Atoi(m["port"])
		if st.Port <= 0 {
			st.Port = 22
		}
		st.PasswordAuth = m["passwordauthentication"] != "no"
		st.PubkeyAuth = m["pubkeyauthentication"] != "no"
		if v := m["permitrootlogin"]; v != "" {
			st.PermitRootLogin = v
		}
	} else if content, err := os.ReadFile(sshdConfigPath); err == nil {
		m := parseSshdConfigText(string(content))
		if v := m["port"]; v != "" {
			st.Port, _ = strconv.Atoi(v)
		}
		if v := m["passwordauthentication"]; v != "" {
			st.PasswordAuth = strings.EqualFold(v, "yes")
		}
		if v := m["pubkeyauthentication"]; v != "" {
			st.PubkeyAuth = strings.EqualFold(v, "yes")
		}
		if v := m["permitrootlogin"]; v != "" {
			st.PermitRootLogin = v
		}
	}
	st.ServiceName, st.Running = sshdService()
	if home := st.HomeDir; home != "" {
		if b, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys")); err == nil {
			st.AuthKeys = parseAuthorizedKeysFile(string(b))
		}
	}
	core.OK(c, st)
}

// parseSshdConfigText 解析 sshd_config 文本（首个生效值语义）。
func parseSshdConfigText(content string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, _, ok := strings.Cut(line, " "); ok {
			if key, val, found := strings.Cut(line, " "); found {
				key = strings.ToLower(key)
				if _, exists := m[key]; !exists {
					m[key] = strings.TrimSpace(val)
				}
			}
		}
	}
	return m
}

// ---- 修改本机密码 ----

var localUserRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}(\$)?$`)

// localSSHPassword POST /term/localssh/password
// 本机 chpasswd 修改指定用户（默认 root）登录密码；密码经 stdin 传入，
// 不进命令行参数、不落日志。
func localSSHPassword(c *gin.Context) {
	if localUnsupported(c) {
		return
	}
	var req struct {
		Username    string `json:"username"`
		NewPassword string `json:"new_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Username == "" {
		req.Username = "root"
	}
	if !localUserRe.MatchString(req.Username) {
		core.Err(c, 400, "用户名仅允许小写字母、数字、下划线、短横线（1-32 位）")
		return
	}
	if err := validateNewPassword(req.NewPassword); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	out, code, err := runLocalStdin("localssh", 15*time.Second, req.Username+":"+req.NewPassword+"\n", "chpasswd")
	if err != nil || code != 0 {
		core.Err(c, 500, fmt.Sprintf("修改密码失败(exit %d): %s", code, strings.TrimSpace(out)))
		return
	}
	slog.Info("本机 SSH 登录密码已修改", "user", req.Username, "operator", c.GetString("user"))
	core.OK(c, gin.H{"ok": true})
}

// ---- 密钥登录 ----

// homeSShDir 面板运行用户的 ~/.ssh（密钥部署目标；本机管理场景即登录用户）。
func homeSShDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if cur, uerr := user.Current(); uerr == nil {
			home = cur.HomeDir
		}
	}
	if home == "" {
		return "", errors.New("无法定位用户主目录")
	}
	return filepath.Join(home, ".ssh"), nil
}

// deployLocalKey 把公钥行幂等写入本机 ~/.ssh/authorized_keys（含目录与权限）。
func deployLocalKey(pubLine string) error {
	dir, err := homeSShDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建 ~/.ssh 失败: %w", err)
	}
	path := filepath.Join(dir, "authorized_keys")
	var existing string
	if b, err := os.ReadFile(path); err == nil {
		existing = string(b)
	}
	fields := strings.Fields(pubLine)
	b64 := ""
	if len(fields) >= 2 {
		b64 = fields[1]
	}
	if b64 != "" && strings.Contains(existing, b64) {
		return nil // 已部署，幂等跳过
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("写入 authorized_keys 失败: %w", err)
	}
	defer f.Close()
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		if _, err := f.WriteString("\n"); err != nil {
			return err
		}
	}
	if _, err := f.WriteString(pubLine + "\n"); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

// localSSHKeygen POST /term/localssh/keygen：本机侧生成密钥对（私钥只回传不落库）。
func localSSHKeygen(c *gin.Context) {
	if localUnsupported(c) {
		return
	}
	var req struct {
		KeyType string `json:"key_type"`
		Comment string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.KeyType == "" {
		req.KeyType = "ed25519"
	}
	if req.KeyType != "ed25519" && req.KeyType != "rsa" {
		core.Err(c, 400, "密钥类型仅支持 ed25519 / rsa")
		return
	}
	if req.Comment != "" && !keyCommentRe.MatchString(req.Comment) {
		core.Err(c, 400, "备注仅允许字母数字与 @ . _ -（最长 64 位）")
		return
	}
	pubLine, privPEM, fingerprint, err := genKeyPair(req.KeyType, req.Comment)
	if err != nil {
		core.Err(c, 500, "密钥生成失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"public_key": pubLine, "private_key": privPEM, "fingerprint": fingerprint, "key_type": req.KeyType})
}

// localSSHEnableKey POST /term/localssh/enable-key
// 部署公钥到本机 authorized_keys → 确保 PubkeyAuthentication 开启 →
// sshd -t 语法校验 → 重载；配置修改失败自动回滚（防半改状态）。
func localSSHEnableKey(c *gin.Context) {
	if localUnsupported(c) {
		return
	}
	var req struct {
		PrivateKey string `json:"private_key" binding:"required"`
		Passphrase string `json:"passphrase"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	material, err := keyref.ResolveKeyMaterial(req.PrivateKey)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	signer, err := makeSigner([]byte(material), req.Passphrase)
	if err != nil {
		core.Err(c, 400, "私钥解析失败: "+err.Error())
		return
	}
	pubLine, err := authorizedKeyLine(signer, "")
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := deployLocalKey(pubLine); err != nil {
		core.Err(c, 500, "部署公钥失败: "+err.Error())
		return
	}
	// 有效配置已开启公钥认证则不动 sshd_config
	var rollback func()
	if out, terr := sshdTOutput(); terr == nil {
		if parseSshdT(out)["pubkeyauthentication"] == "no" {
			rb, err := setSshdOption("PubkeyAuthentication", "yes")
			if err != nil {
				core.Err(c, 500, "启用公钥认证失败: "+err.Error())
				return
			}
			rollback = rb
		}
	}
	if err := validateAndReload(rollback); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("本机已启用密钥登录", "fingerprint", gossh.FingerprintSHA256(signer.PublicKey()), "operator", c.GetString("user"))
	core.OK(c, gin.H{"ok": true, "public_key": pubLine})
}

// ---- 密码登录开关（防自锁） ----

// localSSHPasswordAuth POST /term/localssh/password-auth
// 切换本机 sshd 的 PasswordAuthentication；禁用前校验密钥登录已就绪，
// 防止把管理员锁在服务器外。
func localSSHPasswordAuth(c *gin.Context) {
	if localUnsupported(c) {
		return
	}
	var req struct {
		Enable bool `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	value := "yes"
	if !req.Enable {
		// 防自锁：禁用密码登录前必须确认密钥登录可用
		out, err := sshdTOutput()
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		dir, derr := homeSShDir()
		if derr != nil {
			core.Err(c, 400, "无法定位 ~/.ssh："+derr.Error())
			return
		}
		b, rerr := os.ReadFile(filepath.Join(dir, "authorized_keys"))
		if rerr != nil || len(parseAuthorizedKeysFile(string(b))) == 0 {
			core.Err(c, 400, "拒绝禁用：尚未部署任何可用公钥，禁用密码登录将无法登录服务器（防自锁保护）。请先启用密钥登录")
			return
		}
		if parseSshdT(out)["pubkeyauthentication"] == "no" {
			core.Err(c, 400, "拒绝禁用：sshd 当前未开启公钥认证（PubkeyAuthentication=no），请先启用密钥登录")
			return
		}
		value = "no"
	}
	rollback, err := setSshdOption("PasswordAuthentication", value)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := validateAndReload(rollback); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("本机 SSH 密码登录已切换", "enable", req.Enable, "operator", c.GetString("user"))
	core.OK(c, gin.H{"ok": true, "password_auth": req.Enable})
}

// ---- sshd_config 修改（备份 + 校验 + 回滚） ----

// sshdConfigFiles 主配置与 Include 目录下全部 .conf 文件（存在者）。
// 全部统一改写为同一目标值，规避 Include 文件（如云主机 50-cloud-init.conf）覆盖。
func sshdConfigFiles() []string {
	files := []string{}
	if _, err := os.Stat(sshdConfigPath); err == nil {
		files = append(files, sshdConfigPath)
	}
	if entries, err := os.ReadDir(sshdIncludeDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".conf") {
				files = append(files, filepath.Join(sshdIncludeDir, e.Name()))
			}
		}
	}
	return files
}

// rewriteSshdOption 在配置文本中改写关键字：非注释行替换为目标值；
// 不存在该关键字行时在末尾追加。返回新内容与"是否存在非注释关键字行"。
func rewriteSshdOption(content, key, value string) (string, bool) {
	lineRe := regexp.MustCompile(`(?i)^\s*` + regexp.QuoteMeta(key) + `\s+\S+`)
	target := key + " " + value
	lines := strings.Split(content, "\n")
	found := false
	for i, line := range lines {
		if lineRe.MatchString(line) {
			found = true
			lines[i] = target
		}
	}
	if found {
		return strings.Join(lines, "\n"), true
	}
	if trimmed := strings.TrimRight(content, "\n"); trimmed != "" {
		return trimmed + "\n\n" + target + "\n", false
	}
	return target + "\n", false
}

// backupFile 备份单个配置文件到同目录 .bak.<时间戳>。
func backupFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	bak := path + ".bak." + strconv.FormatInt(time.Now().Unix(), 10)
	if err := os.WriteFile(bak, b, 0o600); err != nil {
		return "", err
	}
	return bak, nil
}

// setSshdOption 修改 sshd 配置：备份 → 全部配置文件统一改写 →
// sshd -T 生效值验证 → 失败回滚。语法校验与重载由调用方 validateAndReload 完成。
// DATA-12：关键字不存在的文件不追加（防 Include 子配置重复写入），仅主配置追加；
// 任一文件写入失败立即回滚全部已改文件；返回 rollback 闭包供 validateAndReload
// 在语法校验失败/reload+restart 双失败时恢复原文（此前失败路径未完整恢复）。
func setSshdOption(key, value string) (func(), error) {
	files := sshdConfigFiles()
	if len(files) == 0 {
		return nil, errors.New("未找到 sshd 配置文件（" + sshdConfigPath + "）")
	}
	originals := map[string]string{}
	changed := map[string]bool{}
	rollback := func() {
		for path := range changed {
			if orig, ok := originals[path]; ok {
				_ = os.WriteFile(path, []byte(orig), 0o600)
			}
		}
	}
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		originals[path] = string(b)
		newContent, did := rewriteSshdOption(string(b), key, value)
		// DATA-12：关键字不存在的文件不追加（防 conf.d 子配置重复写入），仅主配置追加
		appendHere := !did && path == sshdConfigPath
		if (did || appendHere) && newContent != originals[path] {
			if _, err := backupFile(path); err != nil {
				rollback()
				return nil, fmt.Errorf("备份 %s 失败: %w（已回滚已修改文件）", path, err)
			}
			if err := os.WriteFile(path, []byte(newContent), 0o600); err != nil {
				rollback()
				return nil, fmt.Errorf("写入 %s 失败: %w（已回滚已修改文件）", path, err)
			}
			changed[path] = true
		}
	}
	// 生效值验证：sshd -T 期望值不符则回滚全部修改
	want := strings.ToLower(value)
	ok := false
	if out, err := sshdTOutput(); err == nil {
		ok = parseSshdT(out)[strings.ToLower(key)] == want
	} else {
		ok = true // 无 sshd -T 环境时以 sshd -t 语法校验兜底（validateAndReload）
	}
	if !ok {
		rollback()
		return nil, fmt.Errorf("修改 %s=%s 未生效（可能被 Include 或 Match 块覆盖），已自动回滚；请检查 %s", key, value, sshdConfigPath)
	}
	slog.Info("sshd 配置已修改", "key", key, "value", value)
	return rollback, nil
}

// validateAndReload sshd -t 语法校验 + 重载服务（校验不过不重载）。
// DATA-12：语法校验失败、reload 与 restart 双失败时调用 rollback 恢复配置原文——
// 此前语法校验失败仅提示「已保留原配置」而新配置仍在盘上（sshd 起不来即失联），
// reload 失败继续 restart 掩盖风险；失败恢复而非用 restart 掩盖。
func validateAndReload(rollback func()) error {
	checked := false
	for _, bin := range []string{"sshd", "/usr/sbin/sshd", "/usr/local/sbin/sshd"} {
		if _, code, err := runLocal("localssh", 8*time.Second, bin, "-t"); err == nil && code == 0 {
			checked = true
			break
		}
	}
	if !checked {
		if rollback != nil {
			rollback()
		}
		return errors.New("sshd 语法校验失败（sshd -t 未通过），已回滚保留原配置；请检查 sshd_config")
	}
	name, _ := sshdService()
	if name == "" {
		return errors.New("未检测到 sshd 服务，请确认服务器已安装 OpenSSH Server")
	}
	if _, code, err := runLocal("localssh", 15*time.Second, "systemctl", "reload", name); err != nil || code != 0 {
		if _, code, rerr := runLocal("localssh", 20*time.Second, "systemctl", "restart", name); rerr != nil || code != 0 {
			if rollback != nil {
				rollback()
			}
			return errors.New("sshd 重载与重启均失败，已回滚保留原配置；请手动检查 sshd 服务状态后重试")
		}
	}
	return nil
}

// ---- 连接配置信息 ----

// SshAddr 客户端连接本机的候选地址（分类标注，供前端展示与默认选中公网）。
type SshAddr struct {
	IP     string `json:"ip"`
	Kind   string `json:"kind"`   // public | private | ipv6
	Source string `json:"source"` // cloud-metadata | egress | nic
	Note   string `json:"note"`   // 来源说明（如云厂商名）
}

// metadataProbe 一条云元数据公网 IP 端点（云主机公网 IPv4 经 NAT/EIP 映射，
// 网卡上没有公网地址，必须经实例元数据服务获取；入站 IP 最准确）。
type metadataProbe struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	AWSIMDS bool              `json:"-"` // AWS IMDSv2：先 PUT token 再 GET
	Note    string            `json:"note"`
}

// cloudMetadataEndpoints 各云厂商实例元数据端点（国内云优先；非云机上
// 链路本地地址不可达会快速失败，全局超时兜底）。
var cloudMetadataEndpoints = []metadataProbe{
	{URL: "http://metadata.tencentyun.com/latest/meta-data/public-ipv4", Note: "腾讯云"},
	{URL: "http://100.100.100.200/latest/meta-data/eipv4", Note: "阿里云（EIP）"},
	{URL: "http://100.100.100.200/latest/meta-data/public-ipv4", Note: "阿里云"},
	{URL: "http://169.254.169.254/latest/meta-data/public-ipv4", Note: "通用（腾讯/华为/AWS）"},
	{URL: "http://metadata.google.internal/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip", Headers: map[string]string{"Metadata-Flavor": "Google"}, Note: "Google Cloud"},
	{URL: "http://169.254.169.254/metadata/instance/network/interface/0/ipv4/ipAddress/0/publicIpAddress?api-version=2021-02-01&format=text", Headers: map[string]string{"Metadata": "true"}, Note: "Azure"},
	{URL: "http://169.254.169.254/latest/meta-data/public-ipv4", AWSIMDS: true, Note: "AWS（IMDSv2）"},
}

// metadataHTTPClient 元数据探测专用短超时客户端（config-info 为手动触发，可控总耗时）。
var metadataHTTPClient = &http.Client{Timeout: 2 * time.Second}

// isRoutableIPv4 是否可路由的公网 IPv4（排除环回/私网/链路本地/未指定）。
func isRoutableIPv4(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() {
		return false
	}
	return !(v4[0] == 10 || (v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) || (v4[0] == 192 && v4[1] == 168))
}

// cloudPublicIPv4 依次探测云元数据端点，返回首个合法公网 IPv4 与来源说明。
// 全局 5s 截止（非云机全部快速失败或超时），失败返回空串。
func cloudPublicIPv4() (string, string) {
	deadline := time.Now().Add(5 * time.Second)
	for _, ep := range cloudMetadataEndpoints {
		if time.Now().After(deadline) {
			return "", ""
		}
		ip, ok := probeMetadataIP(ep)
		if ok && isRoutableIPv4(ip) {
			return ip.String(), ep.Note
		}
	}
	return "", ""
}

// probeMetadataIP 请求单个元数据端点（AWSIMDS 端点先 PUT 获取 IMDSv2 token）。
func probeMetadataIP(ep metadataProbe) (net.IP, bool) {
	var token string
	if ep.AWSIMDS {
		// token 与数据端点同源（IMDSv2：PUT /latest/api/token 取 token，GET 时携带）
		u, perr := url.Parse(ep.URL)
		if perr != nil || u.Host == "" {
			return nil, false
		}
		req, err := http.NewRequest(http.MethodPut, u.Scheme+"://"+u.Host+"/latest/api/token", nil)
		if err != nil {
			return nil, false
		}
		req.Header.Set("X-aws-ec2-metadata-token-ttl-seconds", "300")
		resp, err := metadataHTTPClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			return nil, false
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		token = strings.TrimSpace(string(b))
		if token == "" {
			return nil, false
		}
	}
	req, err := http.NewRequest(http.MethodGet, ep.URL, nil)
	if err != nil {
		return nil, false
	}
	for k, v := range ep.Headers {
		req.Header.Set(k, v)
	}
	if token != "" {
		req.Header.Set("X-aws-ec2-metadata-token", token)
	}
	resp, err := metadataHTTPClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return nil, false
	}
	ip := net.ParseIP(strings.TrimSpace(string(b)))
	if ip == nil {
		return nil, false
	}
	return ip, true
}

// egressPublicIPv4 出站探测公网出口 IPv4 兜底（selfcert.PublicIPs 含外部服务
// 出口探测；NAT 网关场景出口与入站可能不同，前端标注提示）。可测试替身。
var egressPublicIPv4 = func() string {
	for _, ip := range selfcert.PublicIPs() {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ""
}

// localNicAddrs 本机网卡非环回/非链路本地地址（可测试替身）。
var localNicAddrs = func() []string {
	var out []string
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.IsLinkLocalUnicast() || ipn.IP.IsUnspecified() {
			continue
		}
		out = append(out, ipn.IP.String())
	}
	return out
}

// buildAddressList 汇总连接候选地址：云元数据公网 > 出站出口 > 网卡地址，
// 分类标注并去重（网卡多地址/多网卡重复 IP 只保留一条）。
func buildAddressList(nicIPs []string, cloudIP, cloudNote, egressIP string) []SshAddr {
	out := []SshAddr{}
	seen := map[string]bool{}
	add := func(ip, kind, source, note string) {
		if ip == "" || seen[ip] {
			return
		}
		seen[ip] = true
		out = append(out, SshAddr{IP: ip, Kind: kind, Source: source, Note: note})
	}
	add(cloudIP, "public", "cloud-metadata", cloudNote)
	add(egressIP, "public", "egress", "出口探测")
	for _, s := range nicIPs {
		ip := net.ParseIP(s)
		if ip == nil {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			if isRoutableIPv4(v4) {
				add(v4.String(), "public", "nic", "网卡公网")
			} else {
				add(v4.String(), "private", "nic", "内网")
			}
		} else if !ip.IsPrivate() && !ip.IsLinkLocalUnicast() {
			add(ip.String(), "ipv6", "nic", "IPv6")
		}
	}
	return out
}

// localSSHConfigInfo GET /term/localssh/config-info：连接配置素材（IP 候选/端口/用户/认证方式）。
func localSSHConfigInfo(c *gin.Context) {
	if localUnsupported(c) {
		return
	}
	out, err := sshdTOutput()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	m := parseSshdT(out)
	port, _ := strconv.Atoi(m["port"])
	if port <= 0 {
		port = 22
	}
	username := "root"
	if cur, uerr := user.Current(); uerr == nil && cur.Username != "" {
		username = cur.Username
	}
	// 公网 IPv4：云元数据优先（NAT/EIP 映射的入站公网 IP，最准确），失败出站探测兜底
	cloudIP, cloudNote := cloudPublicIPv4()
	egressIP := ""
	if cloudIP == "" {
		egressIP = egressPublicIPv4()
	}
	core.OK(c, gin.H{
		"addresses":     buildAddressList(localNicAddrs(), cloudIP, cloudNote, egressIP),
		"port":          port,
		"username":      username,
		"password_auth": m["passwordauthentication"] != "no",
		"pubkey_auth":   m["pubkeyauthentication"] != "no",
	})
}

// ---- 通用工具（本机 keygen 与远程实现共用；密码校验同 chpasswd 约束） ----

var keyCommentRe = regexp.MustCompile(`^[A-Za-z0-9@._-]{0,64}$`)

// validateNewPassword 密码强度与字符集校验（chpasswd 按行解析，禁换行/控制字符）。
func validateNewPassword(p string) error {
	if len(p) < 6 || len(p) > 128 {
		return errors.New("密码长度需为 6-128 位")
	}
	for _, r := range p {
		if r == '\r' || r == '\n' || r < 0x20 {
			return errors.New("密码不能包含换行或控制字符")
		}
	}
	return nil
}

// genKeyPair 生成密钥对：公钥行（authorized_keys 一行）、OpenSSH PEM 私钥、SHA256 指纹。
func genKeyPair(keyType, comment string) (string, string, string, error) {
	var rawPub gossh.PublicKey
	var priv any
	switch keyType {
	case "rsa":
		key, err := rsa.GenerateKey(rand.Reader, 4096)
		if err != nil {
			return "", "", "", err
		}
		priv = key
		pub, err := gossh.NewPublicKey(&key.PublicKey)
		if err != nil {
			return "", "", "", err
		}
		rawPub = pub
	default: // ed25519
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return "", "", "", err
		}
		priv = &key
		sshPub, err := gossh.NewPublicKey(pub)
		if err != nil {
			return "", "", "", err
		}
		rawPub = sshPub
	}
	line := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(rawPub)))
	if comment != "" {
		line += " " + comment
	}
	block, err := gossh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return "", "", "", err
	}
	pemBytes := pem.EncodeToMemory(block)
	return line, string(pemBytes), gossh.FingerprintSHA256(rawPub), nil
}

// authorizedKeyLine 从 signer 导出 authorized_keys 公钥行（可选备注，已防注入）。
func authorizedKeyLine(signer gossh.Signer, comment string) (string, error) {
	line := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey())))
	if line == "" {
		return "", errors.New("公钥序列化失败")
	}
	if comment != "" && !keyCommentRe.MatchString(comment) {
		return "", errors.New("备注仅允许字母数字与 @ . _ -（最长 64 位）")
	}
	if comment != "" {
		line += " " + comment
	}
	return line, nil
}