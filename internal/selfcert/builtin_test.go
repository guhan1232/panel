package selfcert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func requireOpenSSL(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl unavailable")
	}
}

func runOpenSSL(t *testing.T, args ...string) []byte {
	t.Helper()
	out, err := exec.Command("openssl", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("openssl %v: %v\n%s", args, err, out)
	}
	return out
}

func TestIssueFromBuiltinCA(t *testing.T) {
	requireOpenSSL(t)
	for _, tc := range []struct {
		name string
		ca   string
		root string
	}{
		{name: "panel", ca: BuiltinPanelCA, root: "pki/rootcag.crt"},
		{name: "frp", ca: BuiltinFRPCA, root: "pki/frp-classic-ca.crt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			certPEM, keyPEM, err := IssueFromBuiltinCA(tc.ca, "test.example", []net.IP{net.ParseIP("127.0.0.1")}, []string{"test.example"}, x509.ExtKeyUsageServerAuth)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
				t.Fatalf("issued chain cannot be loaded by Go TLS: %v", err)
			}
			dir := t.TempDir()
			certPath := filepath.Join(dir, "leaf.crt")
			if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
				t.Fatal(err)
			}
			rootPEM, err := builtinPKI.ReadFile(tc.root)
			if err != nil {
				t.Fatal(err)
			}
			rootPath := filepath.Join(dir, "root.crt")
			if err := os.WriteFile(rootPath, rootPEM, 0o600); err != nil {
				t.Fatal(err)
			}
			verifyArgs := []string{"verify", "-CAfile", rootPath}
			if tc.ca == BuiltinPanelCA {
				marker := []byte("-----END CERTIFICATE-----")
				end := bytes.Index(certPEM, marker)
				if end < 0 {
					t.Fatal("invalid certificate chain")
				}
				intermediatePath := filepath.Join(dir, "intermediate.crt")
				if err := os.WriteFile(intermediatePath, certPEM[end+len(marker):], 0o600); err != nil {
					t.Fatal(err)
				}
				verifyArgs = append(verifyArgs, "-untrusted", intermediatePath)
			}
			verifyArgs = append(verifyArgs, "-verify_hostname", "test.example", certPath)
			runOpenSSL(t, verifyArgs...)
		})
	}
}

func TestReplaceSelfSigned(t *testing.T) {
	requireOpenSSL(t)
	dir := t.TempDir()
	oldCert, oldKey := issueTestSelfSigned(t)
	certPath := filepath.Join(dir, "panel.crt")
	keyPath := filepath.Join(dir, "panel.key")
	if err := os.WriteFile(certPath, oldCert, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, oldKey, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := ReplaceSelfSigned(certPath, keyPath)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	backups, err := filepath.Glob(certPath + ".old-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("certificate backups=%v err=%v", backups, err)
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil || !bytes.Equal(backup, oldCert) {
		t.Fatalf("certificate backup mismatch: %v", err)
	}
	keyBackups, err := filepath.Glob(keyPath + ".old-*")
	if err != nil || len(keyBackups) != 1 {
		t.Fatalf("key backups=%v err=%v", keyBackups, err)
	}
	backupKey, err := os.ReadFile(keyBackups[0])
	if err != nil || !bytes.Equal(backupKey, oldKey) {
		t.Fatalf("key backup mismatch: %v", err)
	}
	newCert, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tls.X509KeyPair(newCert, mustReadFile(t, keyPath)); err != nil {
		t.Fatalf("migrated chain cannot be loaded: %v", err)
	}
	text := string(runOpenSSL(t, "x509", "-in", certPath, "-noout", "-text"))
	for _, want := range []string{"IP Address:192.0.2.10", "DNS:old.example", "TLS Web Server Authentication"} {
		if !strings.Contains(text, want) {
			t.Errorf("migrated certificate missing %q", want)
		}
	}
	changed, err = ReplaceSelfSigned(certPath, keyPath)
	if err != nil || changed {
		t.Fatalf("second migration changed=%v err=%v", changed, err)
	}
}

func issueTestSelfSigned(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "old.example"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("192.0.2.10")},
		DNSNames:              []string{"old.example"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type testCA struct {
	cert []byte
	key  []byte
}

func mustTestCA(t *testing.T) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "legacy-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return testCA{
		cert: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		key:  pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	}
}

func TestReplaceSelfSignedLeavesCustomCertificate(t *testing.T) {
	ca := mustTestCA(t)
	dir := t.TempDir()
	certPath := filepath.Join(dir, "panel.crt")
	keyPath := filepath.Join(dir, "panel.key")
	certPEM, keyPEM, err := IssueFromCA(ca.cert, ca.key, nil, []string{"custom.example"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := ReplaceSelfSigned(certPath, keyPath)
	if err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("invalid generated certificate")
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		t.Fatal(err)
	}
}
