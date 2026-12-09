package selfcert

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed pki/mianbanzjg.crt pki/mianbanzjg.key pki/rootcag.crt pki/frp-classic-ca.crt pki/frp-classic-ca.key
var builtinPKI embed.FS

const (
	BuiltinPanelCA = "panel"
	BuiltinFRPCA   = "frp"
)

var dnsLabelRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)

func BuiltinCA(name string) (certPEM, keyPEM []byte, err error) {
	var certName, keyName string
	switch name {
	case BuiltinPanelCA:
		certName, keyName = "mianbanzjg.crt", "mianbanzjg.key"
	case BuiltinFRPCA:
		certName, keyName = "frp-classic-ca.crt", "frp-classic-ca.key"
	default:
		return nil, nil, fmt.Errorf("未知内置 CA: %s", name)
	}
	certPEM, err = builtinPKI.ReadFile("pki/" + certName)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err = builtinPKI.ReadFile("pki/" + keyName)
	if err != nil {
		return nil, nil, err
	}
	return certPEM, keyPEM, nil
}

func BuiltinRootCert() ([]byte, error) {
	return builtinPKI.ReadFile("pki/rootcag.crt")
}

// opensslBin 便于测试注入替身（无 openssl 环境走自签兜底时需要模拟不可用）。
var opensslBin = "openssl"

// IssueFromBuiltinCA 用内置 CA 签发叶子证书，证书链已拼好（叶子 + CA）。
// 叶子私钥统一 RSA-4096（规避 P-256 潜在密码学安全风险）；内置 CA 证书本身不变，
// 换 CA 算法等于重新生成 CA，将作废全部存量证书与信任链。
//   - FRP（frp-classic-ca，ECDSA P-384）：纯 Go 签发，无 openssl 依赖，任何系统可用；
//   - 面板（mianbanzjg，ML-DSA-65）：Go x509 尚不支持 ML-DSA，签发依赖系统 OpenSSL 3.5+。
//     老系统签发失败时由调用方降级本地自签——不回退其它 CA，保证面板/FRP 两条 CA 链不混用。
func IssueFromBuiltinCA(caName, cn string, ips []net.IP, dns []string, usage x509.ExtKeyUsage) (certPEM, keyPEM []byte, err error) {
	if caName != BuiltinPanelCA {
		caCertPEM, caKeyPEM, err := BuiltinCA(caName)
		if err != nil {
			return nil, nil, err
		}
		return issueWithUsage(caCertPEM, caKeyPEM, cn, ips, dns, usage)
	}
	return issuePanelViaOpenSSL(cn, ips, dns, usage)
}

// issuePanelViaOpenSSL 调系统 openssl 用内置面板 ML-DSA CA 签发面板叶子证书。
func issuePanelViaOpenSSL(cn string, ips []net.IP, dns []string, usage x509.ExtKeyUsage) (certPEM, keyPEM []byte, err error) {
	caCertPEM, caKeyPEM, err := BuiltinCA(BuiltinPanelCA)
	if err != nil {
		return nil, nil, err
	}
	ips, dns, err = cleanSANs(ips, dns)
	if err != nil {
		return nil, nil, err
	}
	if cn == "" {
		cn = BuiltinPanelCA
	}
	usageName := ""
	switch usage {
	case x509.ExtKeyUsageServerAuth:
		usageName = "serverAuth"
	case x509.ExtKeyUsageClientAuth:
		usageName = "clientAuth"
	default:
		return nil, nil, errors.New("内置 CA 仅支持 serverAuth/clientAuth")
	}
	block, _ := pem.Decode(caCertPEM)
	if block == nil {
		return nil, nil, errors.New("内置 CA 证书 PEM 无效")
	}
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("内置 CA 证书解析失败: %w", err)
	}
	days := int(time.Until(ca.NotAfter.Add(-24*time.Hour)).Hours() / 24)
	if days < 1 {
		return nil, nil, errors.New("内置 CA 剩余有效期不足 1 天")
	}
	openssl, err := exec.LookPath(opensslBin)
	if err != nil {
		return nil, nil, errors.New("签发证书需要 openssl（ML-DSA CA 需 OpenSSL 3.5+）")
	}
	dir, err := os.MkdirTemp("", "hanyuxin-pki-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	write := func(name string, data []byte, mode os.FileMode) error {
		return os.WriteFile(filepath.Join(dir, name), data, mode)
	}
	if err := write("ca.crt", caCertPEM, 0o600); err != nil {
		return nil, nil, err
	}
	if err := write("ca.key", caKeyPEM, 0o600); err != nil {
		return nil, nil, err
	}
	var ext strings.Builder
	ext.WriteString("basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\n")
	fmt.Fprintf(&ext, "extendedKeyUsage=%s\nsubjectAltName=@alt_names\n[alt_names]\n", usageName)
	for i, ip := range ips {
		fmt.Fprintf(&ext, "IP.%d=%s\n", i+1, ip.String())
	}
	for i, name := range dns {
		fmt.Fprintf(&ext, "DNS.%d=%s\n", i+1, name)
	}
	if err := write("leaf.ext", []byte(ext.String()), 0o600); err != nil {
		return nil, nil, err
	}
	run := func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, openssl, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("openssl 签发失败: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if err := run("genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:4096", "-out", "leaf.key"); err != nil {
		return nil, nil, err
	}
	if err := run("req", "-new", "-key", "leaf.key", "-subj", "/CN="+cn, "-out", "leaf.csr"); err != nil {
		return nil, nil, err
	}
	if err := run("x509", "-req", "-in", "leaf.csr", "-CA", "ca.crt", "-CAkey", "ca.key", "-CAcreateserial", "-days", fmt.Sprint(days), "-extfile", "leaf.ext", "-out", "leaf.crt"); err != nil {
		return nil, nil, err
	}
	leafPEM, err := os.ReadFile(filepath.Join(dir, "leaf.crt"))
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err = os.ReadFile(filepath.Join(dir, "leaf.key"))
	if err != nil {
		return nil, nil, err
	}
	chain := append(append([]byte{}, leafPEM...), caCertPEM...)
	return chain, keyPEM, nil
}

func ReplaceSelfSigned(certPath, keyPath string) (bool, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if _, err := os.Stat(keyPath); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return false, errors.New("现有证书 PEM 无效")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false, fmt.Errorf("现有证书解析失败: %w", err)
	}
	if !bytes.Equal(cert.RawIssuer, cert.RawSubject) {
		return false, nil
	}
	if cert.PublicKeyAlgorithm != x509.UnknownPublicKeyAlgorithm && cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
		return false, nil
	}
	newCert, newKey, err := IssueFromBuiltinCA(BuiltinPanelCA, "hanyuxin-panel", cert.IPAddresses, cert.DNSNames, x509.ExtKeyUsageServerAuth)
	if err != nil {
		return false, err
	}
	stamp := time.Now().Format("20060102-150405")
	if err := os.WriteFile(certPath+".old-"+stamp, certPEM, 0o600); err != nil {
		return false, err
	}
	oldKey, err := os.ReadFile(keyPath)
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(keyPath+".old-"+stamp, oldKey, 0o600); err != nil {
		return false, err
	}
	if err := writeCertPair(certPath, keyPath, newCert, newKey); err != nil {
		return false, err
	}
	return true, nil
}

// WriteCertPair 证书/私钥成对发布（SEC-10）：
//  1. 先在内存验证新证书对可配对解析，拒绝发布不匹配的一对；
//  2. 先发布证书、再发布私钥（热加载按 cert mtime 触发，中途窗口 LoadX509KeyPair
//     失败会沿用已加载证书，握手不中断）；
//  3. 私钥发布失败时把证书回滚为旧内容，保证最终留在磁盘上的是配对一致的一组，
//     重启后不会出现"新 cert + 旧 key"或"旧 cert + 新 key"的失配。
func WriteCertPair(certPath, keyPath string, certPEM, keyPEM []byte) error {
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return fmt.Errorf("新证书对配对校验失败: %w", err)
	}
	oldCert, certErr := os.ReadFile(certPath)
	if err := os.WriteFile(certPath+".tmp", certPEM, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath+".tmp", keyPEM, 0o600); err != nil {
		_ = os.Remove(certPath + ".tmp")
		return err
	}
	if err := os.Rename(certPath+".tmp", certPath); err != nil {
		_ = os.Remove(keyPath + ".tmp")
		return err
	}
	if err := os.Rename(keyPath+".tmp", keyPath); err != nil {
		// 回滚证书到旧内容：磁盘上保留 旧cert + 旧key 的有效配对
		if certErr == nil {
			_ = os.WriteFile(certPath, oldCert, 0o644)
		} else {
			_ = os.Remove(certPath)
		}
		_ = os.Remove(keyPath + ".tmp")
		return err
	}
	return nil
}

// writeCertPair 内部调用统一走导出的成对发布实现。
func writeCertPair(certPath, keyPath string, certPEM, keyPEM []byte) error {
	return WriteCertPair(certPath, keyPath, certPEM, keyPEM)
}

func cleanSANs(ips []net.IP, dns []string) ([]net.IP, []string, error) {
	cleanIPs := make([]net.IP, 0, len(ips))
	seenIP := map[string]bool{}
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		ip = ip.To16()
		if ip == nil || seenIP[ip.String()] {
			continue
		}
		seenIP[ip.String()] = true
		cleanIPs = append(cleanIPs, ip)
	}
	cleanDNS := make([]string, 0, len(dns))
	seenDNS := map[string]bool{}
	for _, name := range dns {
		name = strings.TrimSuffix(strings.TrimSpace(name), ".")
		if name == "" || seenDNS[strings.ToLower(name)] {
			continue
		}
		if !validDNSName(name) {
			return nil, nil, fmt.Errorf("证书域名非法: %q", name)
		}
		seenDNS[strings.ToLower(name)] = true
		cleanDNS = append(cleanDNS, name)
	}
	return cleanIPs, cleanDNS, nil
}

func validDNSName(name string) bool {
	if len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	for i, label := range labels {
		if i == 0 && label == "*" {
			continue
		}
		if len(label) == 0 || len(label) > 63 || !dnsLabelRe.MatchString(label) {
			return false
		}
	}
	return true
}
