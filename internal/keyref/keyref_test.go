package keyref

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// genKeyPEM 生成真实 PKCS#8 私钥 PEM：validatePEM 走 pem.Decode 严格校验，
// fixture 必须是合法 base64 编码的 PEM 块。
func genKeyPEM(t *testing.T) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestResolvePEMPassthrough(t *testing.T) {
	key := genKeyPEM(t)
	got, err := ResolveKeyMaterial(key)
	if err != nil || got != strings.TrimSpace(key) {
		t.Fatalf("PEM 应原样返回: %q %v", got, err)
	}
}

func TestResolveURL(t *testing.T) {
	key := genKeyPEM(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(key))
	}))
	defer srv.Close()
	got, err := ResolveKeyMaterial(srv.URL)
	if err != nil || !strings.Contains(got, "PRIVATE KEY") {
		t.Fatalf("链接应解析出 PEM: %q %v", got, err)
	}
}

func TestResolveURLNotKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))
	defer srv.Close()
	if _, err := ResolveKeyMaterial(srv.URL); err == nil {
		t.Fatal("非私钥链接应报错")
	}
}

func TestResolveURLStatus404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	if _, err := ResolveKeyMaterial(srv.URL); err == nil {
		t.Fatal("404 链接应报错")
	}
}

func TestResolveURLTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, maxKeyBytes+2))
	}))
	defer srv.Close()
	if _, err := ResolveKeyMaterial(srv.URL); err == nil {
		t.Fatal("超 64KB 内容应报错")
	}
}

func TestResolvePath(t *testing.T) {
	key := genKeyPEM(t)
	p := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(p, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveKeyMaterial(p)
	if err != nil || !strings.Contains(got, "PRIVATE KEY") {
		t.Fatalf("路径应解析出 PEM: %q %v", got, err)
	}
}

func TestResolveTildePath(t *testing.T) {
	key := genKeyPEM(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(home, "id_rsa"), []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveKeyMaterial("~/id_rsa")
	if err != nil || !strings.Contains(got, "PRIVATE KEY") {
		t.Fatalf("~ 路径应解析出 PEM: %q %v", got, err)
	}
}

func TestRejectMalformedPEM(t *testing.T) {
	if _, err := ResolveKeyMaterial("-----BEGIN PRIVATE KEY-----\nnot-base64!!\n-----END PRIVATE KEY-----"); err == nil {
		t.Fatal("格式非法的 PEM 应报错")
	}
}

func TestRejectPublicKey(t *testing.T) {
	if _, err := ResolveKeyMaterial("-----BEGIN PUBLIC KEY-----\nabc\n-----END PUBLIC KEY-----"); err == nil {
		t.Fatal("公钥 PEM 应报错")
	}
}

func TestPassThroughOther(t *testing.T) {
	got, err := ResolveKeyMaterial("whatever-token")
	if err != nil || got != "whatever-token" {
		t.Fatalf("无法识别的内容应原样返回交签名层报错: %q %v", got, err)
	}
}

func TestEmpty(t *testing.T) {
	got, err := ResolveKeyMaterial("  ")
	if err != nil || got != "" {
		t.Fatalf("空输入应返回空: %q %v", got, err)
	}
}