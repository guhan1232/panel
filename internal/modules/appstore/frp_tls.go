package appstore

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

func prepareFRPSFiles(dir string, p map[string]string) error {
	ips := selfcert.PublicIPs()
	ips = append(ips, net.ParseIP("127.0.0.1"), net.ParseIP("::1"))
	dns := []string{"localhost"}
	if domain := strings.TrimSpace(p["domain"]); domain != "" {
		dns = append(dns, domain)
	}
	return prepareFRPTLS(dir, "frps", ips, dns, x509.ExtKeyUsageServerAuth)
}

func prepareFRPCFiles(dir string, p map[string]string) error {
	addr := strings.TrimSpace(p["server_addr"])
	port := strings.TrimSpace(p["server_port"])
	if port == "" {
		port = "7000"
	}
	host, _, err := net.SplitHostPort(net.JoinHostPort(strings.Trim(addr, "[]"), port))
	if err != nil {
		return fmt.Errorf("FRP 服务端地址非法: %w", err)
	}
	var ips []net.IP
	var dns []string
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	} else {
		dns = append(dns, host)
	}
	return prepareFRPTLS(dir, "frpc", ips, dns, x509.ExtKeyUsageClientAuth)
}

func prepareFRPTLS(dir, name string, ips []net.IP, dns []string, usage x509.ExtKeyUsage) error {
	tlsDir := filepath.Join(dir, "tls")
	if err := os.MkdirAll(tlsDir, 0o700); err != nil {
		return err
	}
	certPath := filepath.Join(tlsDir, name+".crt")
	keyPath := filepath.Join(tlsDir, name+".key")
	if frpCertValid(certPath, keyPath) {
		return writeFRPCA(tlsDir)
	}
	certPEM, keyPEM, err := selfcert.IssueFromBuiltinCA(selfcert.BuiltinFRPCA, name, ips, dns, usage)
	if err != nil {
		return err
	}
	if err := os.WriteFile(certPath+".tmp", certPEM, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath+".tmp", keyPEM, 0o600); err != nil {
		_ = os.Remove(certPath + ".tmp")
		return err
	}
	if err := os.Rename(keyPath+".tmp", keyPath); err != nil {
		_ = os.Remove(certPath + ".tmp")
		return err
	}
	if err := os.Rename(certPath+".tmp", certPath); err != nil {
		return err
	}
	return writeFRPCA(tlsDir)
}

func writeFRPCA(dir string) error {
	caPEM, _, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "ca.crt"), caPEM, 0o644)
}

func frpCertValid(certPath, keyPath string) bool {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return false
	}
	if _, err := os.Stat(keyPath); err != nil {
		return false
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	return time.Until(cert.NotAfter) > 24*time.Hour
}
