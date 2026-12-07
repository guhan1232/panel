// sshopx.go —— SSH 运维操作：在线修改密码、生成密钥对、部署公钥并自由切换认证方式。
// 复用收藏主机（term_hosts）的加密凭据与 TOFU 指纹校验；改密码经 chpasswd 的
// stdin 传入（不进远程命令行/不落日志），密钥切换前先验证新凭据可登录再落库。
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
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	gossh "golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/keyref"
	"cnb.cool/hanyuxin/panel/internal/sshfp"
)

// RegisterSSHOps SSH 运维操作路由（须挂 Admin/Operator 组，与终端同门槛）。
func RegisterSSHOps(api gin.IRouter, db *gorm.DB, cfg *config.Config) {
	initCrypt(cfg)
	if err := db.AutoMigrate(&SSHHost{}); err != nil {
		slog.Warn("SSH 主机表迁移失败", "err", err)
	}
	sshfp.EnsureTable(db)
	g := api.Group("/term")
	g.POST("/sshkeygen", func(c *gin.Context) { genKeypairHandler(c) })
	g.POST("/hosts/:id/password", func(c *gin.Context) { changeHostPassword(c, db) })
	g.POST("/hosts/:id/switch-key", func(c *gin.Context) { switchHostToKey(c, db) })
	g.POST("/hosts/:id/switch-password", func(c *gin.Context) { switchHostToPassword(c, db) })
}

func loadHostOr404(c *gin.Context, db *gorm.DB) (*SSHHost, bool) {
	id, _ := strconv.Atoi(c.Param("id"))
	var h SSHHost
	if err := db.First(&h, id).Error; err != nil {
		core.Err(c, 404, "主机不存在")
		return nil, false
	}
	return &h, true
}

// ---- 远程命令执行（无 PTY，stdin 支持） ----

// opsRun 在 SSH 连接上执行命令，stdin 可选（0 = 无 stdin）。输出合并 stdout/stderr。
func opsRun(cli *gossh.Client, timeout time.Duration, cmd string, stdin io.Reader) (string, int, error) {
	sess, err := cli.NewSession()
	if err != nil {
		return "", -1, err
	}
	defer sess.Close()
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if stdin != nil {
		sess.Stdin = stdin
	}
	var out strings.Builder
	sess.Stdout, sess.Stderr = &out, &out
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case err := <-done:
		code := 0
		if ee, ok := err.(*gossh.ExitError); ok {
			code = ee.ExitStatus()
		}
		if err != nil && code == 0 {
			code = -1
		}
		return out.String(), code, err
	case <-time.After(timeout):
		sess.Close()
		return out.String(), -1, fmt.Errorf("命令超时(%s)", timeout)
	}
}

// opsDial 按 TOFU 指纹校验建立 SSH 连接（IPv4/IPv6 通吃）。
func opsDial(db *gorm.DB, h *SSHHost, auth gossh.AuthMethod) (*gossh.Client, error) {
	cfg := &gossh.ClientConfig{
		User:            h.Username,
		Auth:            []gossh.AuthMethod{auth},
		HostKeyCallback: sshfp.Callback(db, h.Host, h.Port),
		Timeout:         12 * time.Second,
	}
	return gossh.Dial("tcp", net.JoinHostPort(h.Host, strconv.Itoa(h.Port)), cfg)
}

// hostAuth 按收藏记录构建现有凭据的认证方式（改密码/部署公钥时用于连接）。
func hostAuth(h *SSHHost) (gossh.AuthMethod, error) {
	switch h.AuthType {
	case "key":
		material := decrypt(h.PrivateKey)
		if material == "" {
			return nil, errors.New("私钥未配置")
		}
		signer, err := makeSigner([]byte(material), decrypt(h.Passphrase))
		if err != nil {
			return nil, fmt.Errorf("私钥解析失败: %w", err)
		}
		return gossh.PublicKeys(signer), nil
	default:
		p := decrypt(h.Password)
		if p == "" {
			return nil, errors.New("密码未配置：请先使用「修改密码」设置密码")
		}
		return gossh.Password(p), nil
	}
}

// ---- 在线修改密码 ----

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

// changeHostPassword POST /term/hosts/:id/password
// 用收藏现有凭据连接目标机，经 chpasswd 的 stdin 修改该用户登录密码；
// 成功后同步更新收藏中的密码密文（当前为密钥认证时也存密码，便于随时切回）。
func changeHostPassword(c *gin.Context, db *gorm.DB) {
	h, ok := loadHostOr404(c, db)
	if !ok {
		return
	}
	var req struct {
		NewPassword string `json:"new_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if err := validateNewPassword(req.NewPassword); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	auth, err := hostAuth(h)
	if err != nil {
		core.Err(c, 400, "无法用现有凭据连接: "+err.Error())
		return
	}
	cli, err := opsDial(db, h, auth)
	if err != nil {
		core.Err(c, 502, "SSH 连接失败: "+err.Error())
		return
	}
	defer cli.Close()
	// 密码经 stdin 传入 chpasswd，不进远程命令行（ps 不可见），也不落任何日志
	stdin := strings.NewReader(h.Username + ":" + req.NewPassword + "\n")
	out, code, err := opsRun(cli, 20*time.Second, "chpasswd", stdin)
	if err != nil || code != 0 {
		core.Err(c, 500, fmt.Sprintf("修改密码失败(exit %d): %s", code, strings.TrimSpace(out)))
		return
	}
	if err := db.Model(h).Update("password", encrypt(req.NewPassword)).Error; err != nil {
		core.Err(c, 500, "密码已在服务器生效，但同步收藏失败: "+err.Error())
		return
	}
	slog.Info("SSH 密码已在线修改", "host", h.Host, "port", h.Port, "user", h.Username, "operator", c.GetString("user"))
	core.OK(c, gin.H{"ok": true})
}

// ---- 密钥对生成 ----

var keyCommentRe = regexp.MustCompile(`^[A-Za-z0-9@._-]{0,64}$`)

// genKeypairHandler POST /term/sshkeygen
// 面板侧生成 SSH 密钥对（ed25519 默认 / rsa-4096），返回 OpenSSH 格式 PEM
// 与 authorized_keys 公钥行。私钥只回传不落库不记日志，由前端展示/下载，
// 并在「切换为密钥认证」时提交部署。
func genKeypairHandler(c *gin.Context) {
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

// ---- 公钥部署与认证方式切换 ----

// keyDeployPlan 幂等部署公钥的远程命令计划：
// Setup 落地 ~/.ssh 与 authorized_keys 权限；Check 判断公钥是否已存在
//（退出码 0=已存在、1=不存在、>1=执行出错）；Append 追加公钥行。
type keyDeployPlan struct {
	Setup  []string
	Check  string
	Append string
}

// buildKeyDeployPlan 构造部署计划。pubLine 只含算法名、base64 与已校验备注
//（无 shell 元字符），单引号包裹安全；重复检测用 base64 部分前缀匹配，
// 对已带 options 前缀的旧条目同样幂等。
func buildKeyDeployPlan(pubLine string) keyDeployPlan {
	fields := strings.Fields(pubLine)
	b64 := ""
	if len(fields) >= 2 {
		b64 = fields[1]
	}
	return keyDeployPlan{
		Setup: []string{
			"mkdir -p ~/.ssh && chmod 700 ~/.ssh",
			"touch ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys",
		},
		Check:  fmt.Sprintf("grep -qF '%s' ~/.ssh/authorized_keys", b64),
		Append: fmt.Sprintf("echo '%s' >> ~/.ssh/authorized_keys", pubLine),
	}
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

// deployPublicKey 经现有连接把公钥幂等写入 authorized_keys。
func deployPublicKey(cli *gossh.Client, plan keyDeployPlan) error {
	for _, cmd := range plan.Setup {
		out, code, err := opsRun(cli, 15*time.Second, cmd, nil)
		if err != nil || code != 0 {
			return fmt.Errorf("准备 ~/.ssh 失败(exit %d): %s", code, strings.TrimSpace(out))
		}
	}
	out, code, err := opsRun(cli, 15*time.Second, plan.Check, nil)
	switch {
	case err == nil && code == 0:
		return nil // 已部署，幂等跳过
	case code <= 1: // 1 = 不存在，正常追加
		out2, code2, err2 := opsRun(cli, 15*time.Second, plan.Append, nil)
		if err2 != nil || code2 != 0 {
			return fmt.Errorf("追加公钥失败(exit %d): %s", code2, strings.TrimSpace(out2))
		}
		return nil
	default:
		return fmt.Errorf("检查 authorized_keys 失败(exit %d): %s", code, strings.TrimSpace(out))
	}
}

// switchHostToKey POST /term/hosts/:id/switch-key
// 密码（或旧密钥）认证 → 密钥认证：解析新私钥并导出公钥，用现有凭据连接
// 幂等部署 authorized_keys，再用新私钥重新拨号验证，全部通过后才更新收藏。
func switchHostToKey(c *gin.Context, db *gorm.DB) {
	h, ok := loadHostOr404(c, db)
	if !ok {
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
	// 1. 现有凭据连接并幂等部署公钥
	auth, err := hostAuth(h)
	if err != nil {
		core.Err(c, 400, "无法用现有凭据连接: "+err.Error())
		return
	}
	cli, err := opsDial(db, h, auth)
	if err != nil {
		core.Err(c, 502, "SSH 连接失败: "+err.Error())
		return
	}
	if err := deployPublicKey(cli, buildKeyDeployPlan(pubLine)); err != nil {
		cli.Close()
		core.Err(c, 500, "部署公钥失败: "+err.Error())
		return
	}
	cli.Close()
	// 2. 新私钥重新拨号验证（握手即完成公钥认证）
	cli2, err := opsDial(db, h, gossh.PublicKeys(signer))
	if err != nil {
		core.Err(c, 502, "公钥已部署，但新私钥登录验证失败，未切换: "+err.Error())
		return
	}
	cli2.Close()
	// 3. 验证通过才更新收藏（私钥/口令 AES-GCM 加密落库）
	updates := map[string]any{
		"auth_type":   "key",
		"private_key": encrypt(material),
		"passphrase":  encrypt(req.Passphrase),
	}
	if err := db.Model(h).Updates(updates).Error; err != nil {
		core.Err(c, 500, "密钥验证通过，但更新收藏失败: "+err.Error())
		return
	}
	slog.Info("SSH 主机已切换为密钥认证", "host", h.Host, "port", h.Port, "user", h.Username, "fingerprint", gossh.FingerprintSHA256(signer.PublicKey()), "operator", c.GetString("user"))
	core.OK(c, gin.H{"ok": true, "public_key": pubLine})
}

// switchHostToPassword POST /term/hosts/:id/switch-password
// 密钥认证 → 密码认证：先用已存密码拨号验证，通过后切换 AuthType。
func switchHostToPassword(c *gin.Context, db *gorm.DB) {
	h, ok := loadHostOr404(c, db)
	if !ok {
		return
	}
	if h.Password == "" {
		core.Err(c, 400, "尚未存储密码：请先使用「修改密码」设置密码后再切换")
		return
	}
	cli, err := opsDial(db, h, gossh.Password(decrypt(h.Password)))
	if err != nil {
		core.Err(c, 502, "密码验证失败，未切换: "+err.Error())
		return
	}
	cli.Close()
	if err := db.Model(h).Update("auth_type", "password").Error; err != nil {
		core.Err(c, 500, "更新收藏失败: "+err.Error())
		return
	}
	slog.Info("SSH 主机已切换为密码认证", "host", h.Host, "port", h.Port, "user", h.Username, "operator", c.GetString("user"))
	core.OK(c, gin.H{"ok": true})
}