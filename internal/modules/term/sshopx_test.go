package term

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	gossh "golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
)

// ---- 纯函数 ----

func TestValidateNewPassword(t *testing.T) {
	if err := validateNewPassword("Abc123"); err != nil {
		t.Fatalf("正常密码被拒绝: %v", err)
	}
	if err := validateNewPassword(strings.Repeat("a", 128)); err != nil {
		t.Fatalf("128 位应通过: %v", err)
	}
	for name, p := range map[string]string{
		"过短":     "Abc12",
		"过长":     strings.Repeat("a", 129),
		"含换行":    "Abc12\nx",
		"含回车":    "Abc12\rx",
		"含控制字符":  "Abc12\x01",
	} {
		if err := validateNewPassword(p); err == nil {
			t.Fatalf("%s 应被拒绝", name)
		}
	}
}

func TestGenKeyPair(t *testing.T) {
	for _, kt := range []string{"ed25519", "rsa"} {
		pubLine, privPEM, fp, err := genKeyPair(kt, "panel-test")
		if err != nil {
			t.Fatalf("%s 生成失败: %v", kt, err)
		}
		if !strings.HasPrefix(privPEM, "-----BEGIN OPENSSH PRIVATE KEY-----") {
			t.Fatalf("%s 私钥不是 OpenSSH PEM: %q", kt, privPEM[:32])
		}
		signer, err := gossh.ParsePrivateKey([]byte(privPEM))
		if err != nil {
			t.Fatalf("%s 私钥回读失败: %v", kt, err)
		}
		key, comment, _, _, err := gossh.ParseAuthorizedKey([]byte(pubLine))
		if err != nil {
			t.Fatalf("%s 公钥行解析失败: %v", kt, err)
		}
		if comment != "panel-test" {
			t.Fatalf("%s 公钥行备注=%q", kt, comment)
		}
		if !bytes.Equal(key.Marshal(), signer.PublicKey().Marshal()) {
			t.Fatalf("%s 公私钥不匹配", kt)
		}
		if fp != gossh.FingerprintSHA256(signer.PublicKey()) {
			t.Fatalf("%s 指纹不一致: %s vs %s", kt, fp, gossh.FingerprintSHA256(signer.PublicKey()))
		}
	}
}

func TestAuthorizedKeyLineComment(t *testing.T) {
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.ParsePrivateKey([]byte(privPEM))
	if err != nil {
		t.Fatal(err)
	}
	line, err := authorizedKeyLine(signer, "host.a-1@x")
	if err != nil {
		t.Fatalf("合法备注被拒绝: %v", err)
	}
	if !strings.HasPrefix(line, "ssh-ed25519 ") {
		t.Fatalf("公钥行算法前缀异常: %q", line)
	}
	for _, bad := range []string{"a'b", "a\"b", "a;b", "a b", "a$b", "`x`", strings.Repeat("a", 65)} {
		if _, err := authorizedKeyLine(signer, bad); err == nil {
			t.Fatalf("注入备注 %q 应被拒绝", bad)
		}
	}
}

func TestBuildKeyDeployPlan(t *testing.T) {
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := gossh.ParsePrivateKey([]byte(privPEM))
	line, err := authorizedKeyLine(signer, "panel")
	if err != nil {
		t.Fatal(err)
	}
	plan := buildKeyDeployPlan(line)
	if len(plan.Setup) != 2 ||
		!strings.Contains(plan.Setup[0], "mkdir -p ~/.ssh") || !strings.Contains(plan.Setup[0], "chmod 700") ||
		!strings.Contains(plan.Setup[1], "touch ~/.ssh/authorized_keys") || !strings.Contains(plan.Setup[1], "chmod 600") {
		t.Fatalf("Setup 命令不符合预期: %v", plan.Setup)
	}
	b64 := strings.Fields(line)[1]
	if plan.Check != fmt.Sprintf("grep -qF '%s' ~/.ssh/authorized_keys", b64) {
		t.Fatalf("Check 异常: %q", plan.Check)
	}
	if plan.Append != fmt.Sprintf("echo '%s' >> ~/.ssh/authorized_keys", line) {
		t.Fatalf("Append 异常: %q", plan.Append)
	}
}

// ---- 内存 SSH server（真握手：密码/公钥认证 + exec/stdin 全走 SSH 协议） ----

type fakeExec struct{ cmd, stdin string }

type fakeSSHServer struct {
	mu         sync.Mutex
	execs      []fakeExec
	rejectKeys bool
	// onExec 决定命令退出码（nil = 全部 0）。grep -qF 的退出码有语义：
	// 0=已存在 1=不存在 >1=执行出错，测试据此模拟真实 authorized_keys 状态。
	onExec   func(cmd string) int
	listener net.Listener
	cfg      *gossh.ServerConfig
}

func startFakeSSH(t *testing.T, acceptPassword string, rejectKeys bool) *fakeSSHServer {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := gossh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	srv := &fakeSSHServer{rejectKeys: rejectKeys}
	cfg := &gossh.ServerConfig{
		PasswordCallback: func(_ gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			if acceptPassword == "" || string(password) == acceptPassword {
				return &gossh.Permissions{}, nil
			}
			return nil, fmt.Errorf("密码错误")
		},
		PublicKeyCallback: func(_ gossh.ConnMetadata, _ gossh.PublicKey) (*gossh.Permissions, error) {
			if srv.rejectKeys {
				return nil, fmt.Errorf("公钥不在授权列表")
			}
			return &gossh.Permissions{}, nil
		},
	}
	cfg.AddHostKey(hostKey)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.listener, srv.cfg = l, cfg
	go srv.serve()
	t.Cleanup(func() { _ = l.Close() })
	return srv
}

func (s *fakeSSHServer) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *fakeSSHServer) handleConn(conn net.Conn) {
	sconn, chans, reqs, err := gossh.NewServerConn(conn, s.cfg)
	if err != nil {
		_ = conn.Close()
		return
	}
	go gossh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(gossh.UnknownChannelType, "unsupported")
			continue
		}
		ch, chReqs, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, chReqs)
	}
	_ = sconn.Wait()
}

// handleSession 处理 exec 请求：读完 stdin 到 EOF 后记录命令与输入，回 exit 0。
// 与 chpasswd 的 stdin 模式一致（密码经 stdin 传入）。
func (s *fakeSSHServer) handleSession(ch gossh.Channel, reqs <-chan *gossh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" {
			if req.WantReply {
				_ = req.Reply(false, nil)
			}
			continue
		}
		n := binary.BigEndian.Uint32(req.Payload)
		cmd := string(req.Payload[4 : 4+n])
		_ = req.Reply(true, nil)
		var stdin strings.Builder
		buf := make([]byte, 4096)
		for {
			rn, err := ch.Read(buf)
			if rn > 0 {
				stdin.Write(buf[:rn])
			}
			if err != nil {
				break
			}
		}
		s.mu.Lock()
		s.execs = append(s.execs, fakeExec{cmd: cmd, stdin: stdin.String()})
		s.mu.Unlock()
		code := 0
		if s.onExec != nil {
			code = s.onExec(cmd)
		}
		payload := make([]byte, 4)
		binary.BigEndian.PutUint32(payload, uint32(code))
		_, _ = ch.SendRequest("exit-status", false, payload)
		return
	}
}

func (s *fakeSSHServer) recorded() []fakeExec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeExec(nil), s.execs...)
}

func (s *fakeSSHServer) port() int { return s.listener.Addr().(*net.TCPAddr).Port }

// ---- HTTP 测试环境 ----

func newOpsTestEnv(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := core.OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	cfg := &config.Config{DataDir: dir}
	cfg.Server.Secret = strings.Repeat("ab", 32)
	r := gin.New()
	g := r.Group("/api")
	RegisterHosts(g, db, cfg)
	RegisterSSHOps(g, db, cfg)
	return r, db
}

func postJSON(r *gin.Engine, path string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, parseResp(w.Body.Bytes())
}

func parseResp(b []byte) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func createHost(t *testing.T, db *gorm.DB, mutate func(*SSHHost)) SSHHost {
	t.Helper()
	h := SSHHost{Name: "测试机", Host: "127.0.0.1", Username: "root", AuthType: "password", Sort: 0}
	mutate(&h)
	if err := db.Create(&h).Error; err != nil {
		t.Fatal(err)
	}
	return h
}

// ---- E2E ----

func TestChangePasswordE2E(t *testing.T) {
	r, db := newOpsTestEnv(t)
	srv := startFakeSSH(t, "", false)
	h := createHost(t, db, func(h *SSHHost) {
		h.Port = srv.port()
		h.Password = encrypt("oldpass123")
	})
	code, body := postJSON(r, fmt.Sprintf("/api/term/hosts/%d/password", h.ID), map[string]any{"new_password": "NewPass123"})
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("改密码失败: %d %v", code, body)
	}
	ex := srv.recorded()
	if len(ex) != 1 || ex[0].cmd != "chpasswd" || ex[0].stdin != "root:NewPass123\n" {
		t.Fatalf("远程命令/输入不符合预期: %+v", ex)
	}
	var got SSHHost
	if err := db.First(&got, h.ID).Error; err != nil {
		t.Fatal(err)
	}
	if decrypt(got.Password) != "NewPass123" {
		t.Fatalf("收藏密码未同步更新")
	}
	// 短密码与含换行密码均被本地校验拒绝（不产生远程连接）
	for _, bad := range []string{"123", "Abc12\nx"} {
		code, _ = postJSON(r, fmt.Sprintf("/api/term/hosts/%d/password", h.ID), map[string]any{"new_password": bad})
		if code != 200 {
			t.Fatalf("本地校验错误应为 200+code400: %d", code)
		}
	}
	if len(srv.recorded()) != 1 {
		t.Fatalf("非法密码不应触发远程连接: %+v", srv.recorded())
	}
}

func TestSwitchKeyAndBackE2E(t *testing.T) {
	r, db := newOpsTestEnv(t)
	srv := startFakeSSH(t, "", false)
	pubLine, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	h := createHost(t, db, func(h *SSHHost) {
		h.Port = srv.port()
		h.Password = encrypt("oldpass123")
	})
	// 模拟真实 authorized_keys：首次 grep 不存在(1)，重复部署时已存在(0)
	greps := 0
	srv.onExec = func(cmd string) int {
		if strings.HasPrefix(cmd, "grep -qF") {
			greps++
			if greps == 1 {
				return 1
			}
			return 0
		}
		return 0
	}
	code, body := postJSON(r, fmt.Sprintf("/api/term/hosts/%d/switch-key", h.ID), map[string]any{"private_key": privPEM})
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("切换密钥失败: %d %v", code, body)
	}
	ex := srv.recorded()
	if len(ex) != 4 {
		t.Fatalf("部署命令序列应为 4 条(mkdir/touch/grep/echo): %+v", ex)
	}
	plan := buildKeyDeployPlan(pubLine)
	if ex[2].cmd != plan.Check || ex[3].cmd != plan.Append {
		t.Fatalf("grep/echo 命令不符: %q %q", ex[2].cmd, ex[3].cmd)
	}
	var got SSHHost
	if err := db.First(&got, h.ID).Error; err != nil {
		t.Fatal(err)
	}
	// 落库材料经 keyref 规范化（TrimSpace），按等价密钥材料断言
	if got.AuthType != "key" || strings.TrimSpace(decrypt(got.PrivateKey)) != strings.TrimSpace(privPEM) {
		t.Fatalf("收藏未切换为密钥认证: %s", got.AuthType)
	}
	// 幂等：重复切换，grep 命中后不再追加（第二次共 3 条命令）
	code, _ = postJSON(r, fmt.Sprintf("/api/term/hosts/%d/switch-key", h.ID), map[string]any{"private_key": privPEM})
	if code != 200 {
		t.Fatalf("重复切换失败: %d", code)
	}
	if len(srv.recorded()) != 7 { // 4 + 3（grep 命中跳过 echo）
		t.Fatalf("重复部署应幂等: %+v", srv.recorded())
	}
	// 切回密码认证（用已存密码验证）
	code, body = postJSON(r, fmt.Sprintf("/api/term/hosts/%d/switch-password", h.ID), nil)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("切回密码失败: %d %v", code, body)
	}
	db.First(&got, h.ID)
	if got.AuthType != "password" {
		t.Fatalf("收藏未切回密码认证: %s", got.AuthType)
	}
}

func TestSwitchKeyVerifyFailKeepsPassword(t *testing.T) {
	r, db := newOpsTestEnv(t)
	srv := startFakeSSH(t, "", true) // 拒绝一切公钥
	srv.onExec = func(cmd string) int {
		if strings.HasPrefix(cmd, "grep -qF") {
			return 1 // 不存在，执行追加
		}
		return 0
	}
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	h := createHost(t, db, func(h *SSHHost) {
		h.Port = srv.port()
		h.Password = encrypt("oldpass123")
	})
	code, body := postJSON(r, fmt.Sprintf("/api/term/hosts/%d/switch-key", h.ID), map[string]any{"private_key": privPEM})
	if code != 200 || body["code"].(float64) == 0 {
		t.Fatalf("验证失败应报业务错误: %d %v", code, body)
	}
	var got SSHHost
	db.First(&got, h.ID)
	if got.AuthType != "password" {
		t.Fatalf("验证失败仍应保持密码认证: %s", got.AuthType)
	}
	if len(srv.recorded()) != 4 {
		t.Fatalf("公钥应已部署(失败无害保留): %+v", srv.recorded())
	}
}

func TestSwitchPasswordRequiresStoredPassword(t *testing.T) {
	r, db := newOpsTestEnv(t)
	startFakeSSH(t, "", false) // 不应发生连接
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	h := createHost(t, db, func(h *SSHHost) {
		h.AuthType = "key"
		h.Password = ""
		h.PrivateKey = encrypt(privPEM)
	})
	code, body := postJSON(r, fmt.Sprintf("/api/term/hosts/%d/switch-password", h.ID), nil)
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("无密码切回应 400: %d %v", code, body)
	}
}

func TestKeygenHandler(t *testing.T) {
	r, _ := newOpsTestEnv(t)
	code, body := postJSON(r, "/api/term/sshkeygen", map[string]any{"key_type": "dsa"})
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("非法类型应 400: %d %v", code, body)
	}
	code, body = postJSON(r, "/api/term/sshkeygen", map[string]any{"key_type": "ed25519", "comment": "a'b"})
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("注入备注应 400: %d %v", code, body)
	}
	code, body = postJSON(r, "/api/term/sshkeygen", map[string]any{"key_type": "ed25519", "comment": "web-1"})
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("生成失败: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	if !strings.HasPrefix(data["private_key"].(string), "-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Fatal("私钥应为 OpenSSH PEM")
	}
	if !strings.HasPrefix(data["fingerprint"].(string), "SHA256:") {
		t.Fatalf("指纹格式异常: %v", data["fingerprint"])
	}
	if _, _, _, _, err := gossh.ParseAuthorizedKey([]byte(data["public_key"].(string))); err != nil {
		t.Fatalf("公钥行不可解析: %v", err)
	}
}