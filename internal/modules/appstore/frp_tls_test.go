package appstore

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFRPTLS(t *testing.T) {
	dir := t.TempDir()
	if err := prepareFRPTLS(dir, "frps", []net.IP{net.ParseIP("127.0.0.1")}, []string{"frp.example"}, x509.ExtKeyUsageServerAuth); err != nil {
		t.Fatal(err)
	}
	assertFRPCertificate(t, dir, "frps", x509.ExtKeyUsageServerAuth, "frp.example")
	before, err := os.ReadFile(filepath.Join(dir, "tls", "frps.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareFRPTLS(dir, "frps", []net.IP{net.ParseIP("127.0.0.1")}, []string{"frp.example"}, x509.ExtKeyUsageServerAuth); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(dir, "tls", "frps.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("valid certificate was unexpectedly replaced")
	}
}

func TestFRPCClientCertificate(t *testing.T) {
	dir := t.TempDir()
	if err := prepareFRPCFiles(dir, map[string]string{"server_addr": "frp.example", "server_port": "7000"}); err != nil {
		t.Fatal(err)
	}
	assertFRPCertificate(t, dir, "frpc", x509.ExtKeyUsageClientAuth, "frp.example")
	if err := prepareFRPCFiles(t.TempDir(), map[string]string{"server_addr": "bad host"}); err == nil {
		t.Fatal("invalid server address accepted")
	}
}

func assertFRPCertificate(t *testing.T, dir, name string, usage x509.ExtKeyUsage, dnsName string) {
	t.Helper()
	tlsDir := filepath.Join(dir, "tls")
	certPEM, err := os.ReadFile(filepath.Join(tlsDir, name+".crt"))
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(tlsDir, name+".key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("invalid certificate PEM")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	caPEM, err := os.ReadFile(filepath.Join(tlsDir, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("invalid CA certificate")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: dnsName, KeyUsages: []x509.ExtKeyUsage{usage}}); err != nil {
		t.Fatal(err)
	}
}

func TestFRPTemplateTLSConfiguration(t *testing.T) {
	for _, key := range []string{"frps", "frpc"} {
		var spec *NativeSpec
		for i := range templates {
			if templates[i].Key == key {
				spec = templates[i].Native
			}
		}
		if spec == nil || spec.AfterFiles == nil {
			t.Fatalf("%s missing TLS preparation hook", key)
		}
		config := spec.Files("test", map[string]string{"port": "7000", "server_port": "7000", "server_addr": "frp.example", "domain": "frp.example", "token": "test"})
		if len(config) != 1 {
			t.Fatalf("%s generated %d config files", key, len(config))
		}
		for _, content := range config {
			for _, want := range []string{"transport.tls.enable = true", "transport.tls.certFile =", "transport.tls.keyFile =", "transport.tls.trustedCaFile ="} {
				if !strings.Contains(content, want) {
					t.Errorf("%s config missing %q", key, want)
				}
			}
		}
	}
}
