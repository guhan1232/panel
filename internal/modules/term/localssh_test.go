package term

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	gossh "golang.org/x/crypto/ssh"
)

func parseResp(b []byte) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// ---- 纯函数 ----

func TestParseSshdT(t *testing.T) {
	m := parseSshdT("port 2222\nPasswordAuthentication no\npubkeyauthentication YES\npermitrootlogin prohibit-password\nmaxauthtries 6\n")
	if m["port"] != "2222" || m["passwordauthentication"] != "no" || m["pubkeyauthentication"] != "yes" || m["permitrootlogin"] != "prohibit-password" {
		t.Fatalf("解析结果异常: %v", m)
	}
}

func TestParseSshdConfigText(t *testing.T) {
	m := parseSshdConfigText("#PasswordAuthentication yes\nPort 22\nPort 2222\nPasswordAuthentication no\n")
	if m["port"] != "22" {
		t.Fatalf("重复 key 应取首个生效值: %v", m["port"])
	}
	if m["passwordauthentication"] != "no" {
		t.Fatalf("注释行不应生效: %v", m)
	}
}

func TestRewriteSshdOption(t *testing.T) {
	// 存在非注释行：替换，其余行原样保留
	in := "# comment\nPort 22\nPasswordAuthentication yes\nPermitRootLogin yes\n"
	out, found := rewriteSshdOption(in, "PasswordAuthentication", "no")
	if !found || !strings.Contains(out, "PasswordAuthentication no") || strings.Contains(out, "PasswordAuthentication yes") {
		t.Fatalf("替换失败: %q", out)
	}
	if !strings.Contains(out, "Port 22\n") || !strings.Contains(out, "PermitRootLogin yes") {
		t.Fatalf("无关行被改动: %q", out)
	}
	// 仅注释行：注释保留，末尾追加
	out, found = rewriteSshdOption("#PasswordAuthentication yes\nPort 22\n", "PasswordAuthentication", "no")
	if found {
		t.Fatalf("注释行不应算 found: %q", out)
	}
	if !strings.Contains(out, "#PasswordAuthentication yes") || !strings.HasSuffix(out, "PasswordAuthentication no\n") {
		t.Fatalf("追加失败: %q", out)
	}
	// 多个非注释行：全部统一
	out, found = rewriteSshdOption("PasswordAuthentication yes\nPubkeyAuthentication yes\nPasswordAuthentication yes\n", "PasswordAuthentication", "no")
	if !found || strings.Count(out, "PasswordAuthentication") != 2 {
		t.Fatalf("多行应全部替换: %q", out)
	}
	// 大小写不敏感匹配
	out, found = rewriteSshdOption("passwordauthentication no\n", "PasswordAuthentication", "yes")
	if !found || !strings.Contains(out, "PasswordAuthentication yes") || strings.Contains(out, "passwordauthentication") {
		t.Fatalf("大小写归一失败: %q", out)
	}
	// 已是目标值：不重复追加
	out, found = rewriteSshdOption("PasswordAuthentication yes\n", "PasswordAuthentication", "yes")
	if !found || strings.Count(out, "PasswordAuthentication") != 1 {
		t.Fatalf("目标值已存在不应追加: %q", out)
	}
	// 空文件
	out, _ = rewriteSshdOption("", "PubkeyAuthentication", "yes")
	if out != "PubkeyAuthentication yes\n" {
		t.Fatalf("空文件追加异常: %q", out)
	}
}

func TestLocalUserRe(t *testing.T) {
	for _, ok := range []string{"root", "deploy", "systemd-coredump", "www-data", "git_1", "svc$"} {
		if !localUserRe.MatchString(ok) {
			t.Fatalf("%q 应合法", ok)
		}
	}
	for _, bad := range []string{"", "Admin", "1abc", "ro'ot", "a;rm", strings.Repeat("a", 33), "ro ot"} {
		if localUserRe.MatchString(bad) {
			t.Fatalf("%q 应非法", bad)
		}
	}
}

func TestValidateNewPassword(t *testing.T) {
	if err := validateNewPassword("Abc123"); err != nil {
		t.Fatalf("正常密码被拒绝: %v", err)
	}
	for name, p := range map[string]string{"过短": "Abc12", "过长": strings.Repeat("a", 129), "含换行": "Abc\nx", "含回车": "Abc\rx", "含控制字符": "Abc\x01x"} {
		if err := validateNewPassword(p); err == nil {
			t.Fatalf("%s 应被拒绝", name)
		}
	}
}

func TestParseAuthorizedKeysFile(t *testing.T) {
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.ParsePrivateKey([]byte(privPEM))
	if err != nil {
		t.Fatal(err)
	}
	pubLine := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey())))
	content := "# 注释\n\n" + pubLine + " panel\nnot-a-valid-key-line\n"
	keys := parseAuthorizedKeysFile(content)
	if len(keys) != 1 || keys[0].Type != "ssh-ed25519" || keys[0].Comment != "panel" {
		t.Fatalf("解析结果异常: %+v", keys)
	}
	if keys[0].Fingerprint != gossh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatalf("指纹不符: %s", keys[0].Fingerprint)
	}
}

func TestGenKeyPair(t *testing.T) {
	for _, kt := range []string{"ed25519", "rsa"} {
		pubLine, privPEM, fp, err := genKeyPair(kt, "panel-test")
		if err != nil {
			t.Fatalf("%s 生成失败: %v", kt, err)
		}
		if !strings.HasPrefix(privPEM, "-----BEGIN OPENSSH PRIVATE KEY-----") {
			t.Fatalf("%s 私钥不是 OpenSSH PEM", kt)
		}
		signer, err := gossh.ParsePrivateKey([]byte(privPEM))
		if err != nil {
			t.Fatalf("%s 私钥回读失败: %v", kt, err)
		}
		key, comment, _, _, err := gossh.ParseAuthorizedKey([]byte(pubLine))
		if err != nil || comment != "panel-test" {
			t.Fatalf("%s 公钥行解析失败: %v %q", kt, err, comment)
		}
		if !bytes.Equal(key.Marshal(), signer.PublicKey().Marshal()) {
			t.Fatalf("%s 公私钥不匹配", kt)
		}
		if fp != gossh.FingerprintSHA256(key) {
			t.Fatalf("%s 指纹不一致", kt)
		}
	}
}

func TestAuthorizedKeyLineComment(t *testing.T) {
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := gossh.ParsePrivateKey([]byte(privPEM))
	if _, err := authorizedKeyLine(signer, ""); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"a'b", "a\"b", "a;b", "a b", "a$b", strings.Repeat("a", 65)} {
		if _, err := authorizedKeyLine(signer, bad); err == nil {
			t.Fatalf("注入备注 %q 应被拒绝", bad)
		}
	}
}

// ---- 替身环境（firewall 模式：替换命令边界，绝不触碰宿主 sshd） ----

// stubLocal 替换本机命令边界为替身：sshd -T 返回给定有效配置，systemctl/sshd -t 全成功。
// 同时把平台判定替身为 Linux（本机是 Windows 开发机）。
func stubLocal(t *testing.T, tOut string) *[]string {
	return stubLocalCmd(t, func() (string, int, error) { return tOut, 0, nil })
}

// stubLocalDynamic 动态替身：sshd -T 按当前 sshdConfigPath 文件内容生成（模拟真实生效值），
// 用于配置修改后验证生效的 E2E 流程。
func stubLocalDynamic(t *testing.T) *[]string {
	return stubLocalCmd(t, func() (string, int, error) {
		b, err := os.ReadFile(sshdConfigPath)
		if err != nil {
			return "", 1, err
		}
		m := parseSshdConfigText(string(b))
		var sb strings.Builder
		for k, v := range m {
			sb.WriteString(strings.ToLower(k) + " " + v + "\n")
		}
		return sb.String(), 0, nil
	})
}

func stubLocalCmd(t *testing.T, sshdT func() (string, int, error)) *[]string {
	t.Helper()
	oldRun, oldStdin, oldLinux := runLocal, runLocalStdin, localSSHIsLinux
	calls := &[]string{}
	t.Cleanup(func() { runLocal, runLocalStdin, localSSHIsLinux = oldRun, oldStdin, oldLinux })
	localSSHIsLinux = func() bool { return true }
	rec := func(name string, args ...string) {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
	}
	runLocal = func(_ string, _ time.Duration, name string, args ...string) (string, int, error) {
		rec(name, args...)
		switch {
		case name == "sshd" && len(args) == 1 && args[0] == "-T":
			return sshdT()
		case name == "sshd" && len(args) == 1 && args[0] == "-t":
			return "", 0, nil
		case name == "systemctl":
			return "", 0, nil
		case name == "service":
			return "", 0, nil
		}
		return "", 0, nil
	}
	runLocalStdin = func(_ string, _ time.Duration, stdin string, name string, args ...string) (string, int, error) {
		rec(name, args...)
		*calls = append(*calls, "stdin:"+stdin)
		return "", 0, nil
	}
	return calls
}

// tempSSHHome 把用户主目录指到临时目录（密钥部署落点隔离）。
func tempSSHHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	return tmp
}

// tempSSHConfig 把 sshd 配置路径指到临时文件。
func tempSSHConfig(t *testing.T, content string) string {
	t.Helper()
	tmp := t.TempDir()
	oldPath, oldDir := sshdConfigPath, sshdIncludeDir
	sshdConfigPath = filepath.Join(tmp, "sshd_config")
	sshdIncludeDir = filepath.Join(tmp, "sshd_config.d")
	t.Cleanup(func() { sshdConfigPath, sshdIncludeDir = oldPath, oldDir })
	if err := os.WriteFile(sshdConfigPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return tmp
}

func newLocalSSHEnv(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterLocalSSH(r.Group("/api"))
	return r
}

func postJSONLocal(r *gin.Engine, path string, body string) (int, map[string]any) {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, parseResp(w.Body.Bytes())
}

// ---- E2E（替身命令 + 临时配置文件） ----

func TestLocalSSHPasswordHandler(t *testing.T) {
	r := newLocalSSHEnv(t)
	calls := stubLocal(t, "port 22\n")
	code, body := postJSONLocal(r, "/api/term/localssh/password", `{"username":"root","new_password":"NewPass123"}`)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("改密码失败: %d %v", code, body)
	}
	found := false
	for _, call := range *calls {
		if call == "stdin:root:NewPass123\n" {
			found = true
		}
	}
	if !found {
		t.Fatalf("chpasswd stdin 不符: %v", *calls)
	}
	if !containsCall(*calls, "chpasswd") {
		t.Fatalf("未调用 chpasswd: %v", *calls)
	}
	// 坏用户名/坏密码：本地校验拒绝，不触发命令
	before := len(*calls)
	code, body = postJSONLocal(r, "/api/term/localssh/password", `{"username":"1abc","new_password":"NewPass123"}`)
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("坏用户名应 400: %d %v", code, body)
	}
	code, _ = postJSONLocal(r, "/api/term/localssh/password", `{"new_password":"12345"}`)
	if code != 200 {
		t.Fatalf("坏密码应业务 400: %d", code)
	}
	if len(*calls) != before {
		t.Fatalf("本地校验拒绝不应触发命令: %v", *calls)
	}
}

func containsCall(calls []string, name string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, name+" ") || c == name {
			return true
		}
	}
	return false
}

func TestDeployLocalKeyIdempotent(t *testing.T) {
	home := tempSSHHome(t)
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := gossh.ParsePrivateKey([]byte(privPEM))
	pubLine := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey())))
	if err := deployLocalKey(pubLine); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".ssh", "authorized_keys")
	b, _ := os.ReadFile(path)
	if strings.Count(string(b), pubLine) != 1 {
		t.Fatalf("首次部署失败: %q", string(b))
	}
	if err := deployLocalKey(pubLine); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if strings.Count(string(b), pubLine) != 1 {
		t.Fatalf("重复部署应幂等: %q", string(b))
	}
	_, priv2, _, _ := genKeyPair("ed25519", "")
	signer2, _ := gossh.ParsePrivateKey([]byte(priv2))
	pub2 := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer2.PublicKey())))
	if err := deployLocalKey(pub2); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if strings.Count(string(b), pubLine) != 1 || strings.Count(string(b), pub2) != 1 {
		t.Fatalf("不同公钥应各一行: %q", string(b))
	}
}

func TestEnableKeyAndDisablePasswordE2E(t *testing.T) {
	r := newLocalSSHEnv(t)
	stubLocalDynamic(t) // -T 按配置文件动态生成，配置修改后生效值随之变化
	home := tempSSHHome(t)
	tempSSHConfig(t, "Port 22\nPasswordAuthentication yes\nPubkeyAuthentication yes\n")
	// 启用密钥登录：genKeyPair 私钥 → 部署公钥 + sshd 校验 + reload
	_, privPEM, _, err := genKeyPair("ed25519", "")
	if err != nil {
		t.Fatal(err)
	}
	code, body := postJSONLocal(r, "/api/term/localssh/enable-key", fmt.Sprintf(`{"private_key":%q}`, privPEM))
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("启用密钥失败: %d %v", code, body)
	}
	b, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if err != nil || !strings.Contains(string(b), "ssh-ed25519 ") {
		t.Fatalf("公钥未部署: %v %q", err, string(b))
	}
	// 禁用密码登录（密钥已就绪）：配置改为 no
	code, body = postJSONLocal(r, "/api/term/localssh/password-auth", `{"enable":false}`)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("禁用密码失败: %d %v", code, body)
	}
	content, _ := os.ReadFile(sshdConfigPath)
	if !strings.Contains(string(content), "PasswordAuthentication no") {
		t.Fatalf("配置未更新: %q", string(content))
	}
	// 防自锁：无公钥时禁用被拒绝
	os.Remove(filepath.Join(home, ".ssh", "authorized_keys"))
	code, body = postJSONLocal(r, "/api/term/localssh/password-auth", `{"enable":false}`)
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("无公钥禁用应 400: %d %v", code, body)
	}
	// PubkeyAuthentication=no 时禁用也被拒绝
	stubLocal(t, "port 22\npasswordauthentication yes\npubkeyauthentication no\n")
	code, body = postJSONLocal(r, "/api/term/localssh/password-auth", `{"enable":false}`)
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("公钥认证未开启时禁用应 400: %d %v", code, body)
	}
}

func TestSetSshdOptionRollbackOnVerifyFail(t *testing.T) {
	newLocalSSHEnv(t)
	// 替身 sshd -T 恒返回 yes：目标 no 永远不生效 → 必须回滚
	stubLocal(t, "port 22\npasswordauthentication yes\npubkeyauthentication yes\n")
	tempSSHConfig(t, "Port 22\nPasswordAuthentication yes\n")
	rb, err := setSshdOption("PasswordAuthentication", "no")
	if err == nil {
		t.Fatal("生效值验证失败应报错")
	}
	// DATA-12：验证失败路径内部已回滚，rollback 应为 nil（无需调用方再回滚）
	if rb != nil {
		t.Fatal("验证失败路径内部已回滚，rollback 应为 nil")
	}
	content, _ := os.ReadFile(sshdConfigPath)
	if !strings.Contains(string(content), "PasswordAuthentication yes") || strings.Contains(string(content), "PasswordAuthentication no") {
		t.Fatalf("未回滚: %q", string(content))
	}
	// 备份文件已生成
	matches, _ := filepath.Glob(sshdConfigPath + ".bak.*")
	if len(matches) != 1 {
		t.Fatalf("应有 1 份备份: %v", matches)
	}
}

func TestSetSshdOptionWithIncludeOverrides(t *testing.T) {
	newLocalSSHEnv(t)
	// sshd -T 返回 no（替身），目标 no → 全部文件（含 Include）统一改写后验证通过
	stubLocal(t, "port 22\npasswordauthentication no\npubkeyauthentication yes\n")
	tmp := tempSSHConfig(t, "Include "+sshdIncludeDir+"/*.conf\nPort 22\nPasswordAuthentication yes\n")
	if err := os.MkdirAll(sshdIncludeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cloudInit := filepath.Join(sshdIncludeDir, "50-cloud-init.conf")
	if err := os.WriteFile(cloudInit, []byte("PasswordAuthentication yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rollback, err := setSshdOption("PasswordAuthentication", "no")
	if err != nil {
		t.Fatalf("改写失败: %v", err)
	}
	if rollback == nil {
		t.Fatal("成功改写后应返回 rollback 闭包（供 validateAndReload 失败时恢复原文）")
	}
	for _, path := range []string{sshdConfigPath, cloudInit} {
		content, _ := os.ReadFile(path)
		if !strings.Contains(string(content), "PasswordAuthentication no") || strings.Contains(string(content), "PasswordAuthentication yes") {
			t.Fatalf("%s 未统一改写: %q", path, string(content))
		}
	}
	_ = tmp
}

func TestSshdConfigFiles(t *testing.T) {
	newLocalSSHEnv(t)
	tempSSHConfig(t, "Port 22\n")
	if err := os.MkdirAll(sshdIncludeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshdIncludeDir, "50-cloud.conf"), []byte("PasswordAuthentication yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshdIncludeDir, "notes.txt"), []byte("skip"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := sshdConfigFiles()
	if len(files) != 2 {
		t.Fatalf("应含主配置与 1 个 .conf: %v", files)
	}
}

func TestLocalSSHKeygenHandler(t *testing.T) {
	r := newLocalSSHEnv(t)
	stubLocal(t, "port 22\n")
	code, body := postJSONLocal(r, "/api/term/localssh/keygen", `{"key_type":"dsa"}`)
	if code != 200 || body["code"].(float64) != 400 {
		t.Fatalf("非法类型应 400: %d %v", code, body)
	}
	code, body = postJSONLocal(r, "/api/term/localssh/keygen", `{"key_type":"ed25519","comment":"web-1"}`)
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("生成失败: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	if !strings.HasPrefix(data["private_key"].(string), "-----BEGIN OPENSSH PRIVATE KEY-----") {
		t.Fatal("私钥应为 OpenSSH PEM")
	}
	if _, _, _, _, err := gossh.ParseAuthorizedKey([]byte(data["public_key"].(string))); err != nil {
		t.Fatalf("公钥行不可解析: %v", err)
	}
}

func TestLocalSSHStatus(t *testing.T) {
	r := newLocalSSHEnv(t)
	stubLocal(t, "port 2222\npasswordauthentication no\npubkeyauthentication yes\npermitrootlogin prohibit-password\n")
	tempSSHConfig(t, "Port 22\n")
	home := tempSSHHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, privPEM, _, _ := genKeyPair("ed25519", "")
	signer, _ := gossh.ParsePrivateKey([]byte(privPEM))
	pubLine := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey())))
	if err := os.WriteFile(filepath.Join(home, ".ssh", "authorized_keys"), []byte(pubLine+" me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, body := postGetJSON(r, "/api/term/localssh/status")
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("状态查询失败: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	if data["port"].(float64) != 2222 || data["password_auth"].(bool) || !data["pubkey_auth"].(bool) {
		t.Fatalf("有效配置解析异常: %v", data)
	}
	if !data["running"].(bool) || data["service_name"] == "" {
		t.Fatalf("服务探测异常: %v", data)
	}
	keys := data["auth_keys"].([]any)
	if len(keys) != 1 {
		t.Fatalf("指纹列表异常: %v", keys)
	}
}

func postGetJSON(r *gin.Engine, path string) (int, map[string]any) {
	req := httptest.NewRequest("GET", path, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, parseResp(w.Body.Bytes())
}
// ---- 公网 IP 探测（云元数据 + 出站兜底） ----

func findAddr(list []SshAddr, ip string) *SshAddr {
	for i := range list {
		if list[i].IP == ip {
			return &list[i]
		}
	}
	return nil
}

func TestBuildAddressList(t *testing.T) {
	out := buildAddressList(
		[]string{"10.2.0.4", "10.2.0.4", "172.17.0.1", "203.0.113.7", "2402:4e00:c054:d300::1", "fe80::1"},
		"1.2.3.4", "腾讯云", "",
	)
	if len(out) == 0 || out[0].IP != "1.2.3.4" || out[0].Kind != "public" || out[0].Source != "cloud-metadata" {
		t.Fatalf("云元数据公网应排首位: %+v", out)
	}
	seen := map[string]bool{}
	for _, a := range out {
		if seen[a.IP] {
			t.Fatalf("地址重复: %s", a.IP)
		}
		seen[a.IP] = true
	}
	if a := findAddr(out, "10.2.0.4"); a == nil || a.Kind != "private" {
		t.Fatalf("内网地址分类异常: %+v", a)
	}
	if a := findAddr(out, "172.17.0.1"); a == nil || a.Kind != "private" {
		t.Fatalf("docker 网桥应归内网: %+v", a)
	}
	if a := findAddr(out, "203.0.113.7"); a == nil || a.Kind != "public" || a.Source != "nic" {
		t.Fatalf("网卡公网分类异常: %+v", a)
	}
	if a := findAddr(out, "2402:4e00:c054:d300::1"); a == nil || a.Kind != "ipv6" {
		t.Fatalf("公网 IPv6 分类异常: %+v", a)
	}
	if findAddr(out, "fe80::1") != nil {
		t.Fatal("链路本地地址应被排除")
	}
	// 出站兜底排在元数据之后、网卡之前
	out2 := buildAddressList([]string{"10.2.0.4"}, "", "", "5.6.7.8")
	if len(out2) < 2 || out2[0].IP != "5.6.7.8" || out2[0].Source != "egress" {
		t.Fatalf("出站出口应排首位: %+v", out2)
	}
	// 无任何公网来源：仅内网/IPv6
	out3 := buildAddressList([]string{"10.2.0.4"}, "", "", "")
	if len(out3) != 1 || out3[0].Kind != "private" {
		t.Fatalf("仅网卡地址: %+v", out3)
	}
}

func TestCloudPublicIPv4(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/private", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "10.0.0.1") })
	mux.HandleFunc("/public", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "1.2.3.4") })
	mux.HandleFunc("/garbage", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "not-an-ip") })
	mux.HandleFunc("/notfound", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	old := cloudMetadataEndpoints
	t.Cleanup(func() { cloudMetadataEndpoints = old })

	// 私网响应应被跳过，继续探测下一个端点
	cloudMetadataEndpoints = []metadataProbe{{URL: srv.URL + "/private", Note: "假私网"}, {URL: srv.URL + "/public", Note: "假公网"}}
	if ip, note := cloudPublicIPv4(); ip != "1.2.3.4" || note != "假公网" {
		t.Fatalf("应取到公网: %q %q", ip, note)
	}
	// 非法响应/404/垃圾内容全部失败 → 空串
	cloudMetadataEndpoints = []metadataProbe{{URL: srv.URL + "/garbage"}, {URL: srv.URL + "/notfound"}}
	if ip, _ := cloudPublicIPv4(); ip != "" {
		t.Fatalf("非法响应应返回空: %q", ip)
	}
	// 端点为空直接返回
	cloudMetadataEndpoints = nil
	if ip, note := cloudPublicIPv4(); ip != "" || note != "" {
		t.Fatalf("无端点应返回空: %q %q", ip, note)
	}
}

func TestAWSIMDSv2TokenFlow(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/api/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.WriteHeader(405)
			return
		}
		_, _ = io.WriteString(w, "TOKEN123")
	})
	mux.HandleFunc("/latest/meta-data/public-ipv4", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-aws-ec2-metadata-token") != "TOKEN123" {
			w.WriteHeader(401)
			return
		}
		_, _ = io.WriteString(w, "1.2.3.4")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := cloudMetadataEndpoints
	t.Cleanup(func() { cloudMetadataEndpoints = old })
	cloudMetadataEndpoints = []metadataProbe{{URL: srv.URL + "/latest/meta-data/public-ipv4", AWSIMDS: true, Note: "AWS（IMDSv2）"}}
	ip, note := cloudPublicIPv4()
	if ip != "1.2.3.4" || note != "AWS（IMDSv2）" {
		t.Fatalf("IMDSv2 流程失败: %q %q", ip, note)
	}
}

func TestLocalSSHConfigInfoHandler(t *testing.T) {
	r := newLocalSSHEnv(t)
	stubLocal(t, "port 2222\npasswordauthentication yes\npubkeyauthentication yes\n")
	// 公网来源替身：清空真实元数据端点（避免测试环境外呼），出站探测返回固定值
	oldEps, oldEgress := cloudMetadataEndpoints, egressPublicIPv4
	t.Cleanup(func() { cloudMetadataEndpoints, egressPublicIPv4 = oldEps, oldEgress })
	cloudMetadataEndpoints = nil
	egressPublicIPv4 = func() string { return "203.0.113.9" }
	code, body := postGetJSON(r, "/api/term/localssh/config-info")
	if code != 200 || body["code"].(float64) != 0 {
		t.Fatalf("config-info 失败: %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	if data["port"].(float64) != 2222 || data["username"] == "" {
		t.Fatalf("素材异常: %v", data)
	}
	addrs := data["addresses"].([]any)
	if len(addrs) == 0 {
		t.Fatal("地址列表为空")
	}
	first := addrs[0].(map[string]any)
	if first["ip"] != "203.0.113.9" || first["source"] != "egress" || first["kind"] != "public" {
		t.Fatalf("公网应排首位: %+v", first)
	}
}