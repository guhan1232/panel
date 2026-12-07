// Package selfcert 面板 HTTPS 证书：内置中间 CA 签发与旧自签证书迁移。
package selfcert

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// outboundIP 探测默认路由的出口 IP（UDP 连接不实际发包）。云服务器 NAT 环境下是内网 IP。
func outboundIP() net.IP {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return nil
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP
}

// publicIPv4 经外部服务获取公网出口 IP（NAT/云环境网卡上没有公网地址时补 SAN 用）。
func publicIPv4() net.IP {
	for _, u := range []string{"https://api.ipify.org", "https://ifconfig.me/ip"} {
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Get(u)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if err != nil {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(string(b)))
		if ip != nil && ip.To4() != nil {
			return ip
		}
	}
	return nil
}

// publicIPv6 经外部服务获取公网 IPv6（IPv6 网络下的出口地址）。
func publicIPv6() net.IP {
	for _, u := range []string{"https://ifconfig.me/ip", "https://api64.ipify.org"} {
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Get(u)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if err != nil {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(string(b)))
		if ip != nil && ip.To4() == nil && isPublicIP(ip) {
			return ip
		}
	}
	return nil
}

// isPublicIP 是否公网地址：排除回环、私网（RFC1918/ULA）、链路本地、未指定地址。
func isPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 10/8、172.16/12、192.168/16、169.254/16（云元数据/链路本地）
		if ip4[0] == 10 || ip4[0] == 127 ||
			(ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31) ||
			(ip4[0] == 192 && ip4[1] == 168) ||
			(ip4[0] == 169 && ip4[1] == 254) {
			return false
		}
		return true
	}
	return !ip.IsPrivate() // IPv6 排除 ULA fc00::/7
}

// PublicIPs 汇总服务器公网 IP：出口探测 + 网卡上的公网地址。
// 内网/回环一律排除——证书 SAN 必须是公网 IP（用户要求）。
func PublicIPs() []net.IP {
	var out []net.IP
	seen := map[string]bool{}
	add := func(ip net.IP) {
		if !isPublicIP(ip) || seen[ip.String()] {
			return
		}
		seen[ip.String()] = true
		out = append(out, ip)
	}
	add(outboundIP())
	add(publicIPv4())
	add(publicIPv6())
	if ifaces, err := net.Interfaces(); err == nil {
		for _, f := range ifaces {
			addrs, err := f.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok {
					add(ipn.IP)
				} else {
					if ip, _, err := net.ParseCIDR(a.String()); err == nil {
						add(ip)
					}
				}
			}
		}
	}
	return out
}

func bigSerial() *big.Int {
	s, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return big.NewInt(time.Now().UnixNano())
	}
	return s
}

// Ensure 确保证书存在；旧自签证书自动迁移到内置面板中间 CA。
func Ensure(dir string) (string, string, error) { return ensure(dir, false, nil, nil) }

// EnsureForce 强制使用内置面板中间 CA 重签。
func EnsureForce(dir string) (string, string, error) { return ensure(dir, true, nil, nil) }

func ensure(dir string, force bool, extraDNS []string, extraIPs []net.IP) (string, string, error) {
	certPath := filepath.Join(dir, "panel.crt")
	keyPath := filepath.Join(dir, "panel.key")
	if !force {
		changed, migErr := ReplaceSelfSigned(certPath, keyPath)
		if migErr != nil {
			// 迁移失败（如老系统 OpenSSL<3.5 无法用内置 ML-DSA CA 重签自签证书）不阻断启动：
			// 保留现有证书直接运行，与 serve() 的迁移降级语义一致（迁移失败不落新证书）；
			// 现有证书缺失才继续走下方签发（含自签兜底）。
			if _, err := os.Stat(certPath); err == nil {
				if _, err2 := os.Stat(keyPath); err2 == nil {
					return certPath, keyPath, nil
				}
			}
		} else if !changed {
			if _, err := os.Stat(certPath); err == nil {
				if _, err2 := os.Stat(keyPath); err2 == nil {
					return certPath, keyPath, nil
				}
			}
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	dns := append([]string{"localhost"}, extraDNS...)
	ips := append([]net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}, PublicIPs()...)
	ips = append(ips, extraIPs...)
	certPEM, keyPEM, err := IssueFromBuiltinCA(BuiltinPanelCA, "hanyuxin-panel", ips, dns, x509.ExtKeyUsageServerAuth)
	if err != nil {
		// 系统 OpenSSL<3.5（ML-DSA 签发不可用）或无 openssl 环境（如 Windows 桌面版）：
		// 降级为本地自签证书保证面板可用（自签不属于任何内置 CA，避免 CA 混用）；
		// 待环境支持 ML-DSA 后由 ReplaceSelfSigned 自动迁移到内置面板 CA 链。
		fallbackPEM, fallbackKey, fbErr := selfSignedFallback(ips, dns)
		if fbErr != nil {
			return "", "", fmt.Errorf("内置面板 CA 签发失败: %w；自签兜底也失败: %v", err, fbErr)
		}
		certPEM, keyPEM = fallbackPEM, fallbackKey
	}
	if err := writeCertPair(certPath, keyPath, certPEM, keyPEM); err != nil {
		return "", "", err
	}
	return certPath, keyPath, nil
}

// parseKeyPair 解析 CA 证书与私钥（PKCS1/PKCS8/EC 均支持）。
func parseKeyPair(caCertPEM, caKeyPEM []byte) (*x509.Certificate, crypto.PrivateKey, error) {
	block, _ := pem.Decode(caCertPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, errors.New("CA 证书 PEM 无效")
	}
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("CA 证书解析失败: %w", err)
	}
	if !ca.IsCA {
		return nil, nil, errors.New("所给证书不是 CA（BasicConstraints CA!=TRUE）")
	}
	kb, _ := pem.Decode(caKeyPEM)
	if kb == nil {
		return nil, nil, errors.New("CA 私钥 PEM 无效")
	}
	var key crypto.PrivateKey
	if k, err := x509.ParsePKCS8PrivateKey(kb.Bytes); err == nil {
		key = k
	} else if k, err := x509.ParsePKCS1PrivateKey(kb.Bytes); err == nil {
		key = k
	} else if k, err := x509.ParseECPrivateKey(kb.Bytes); err == nil {
		key = k
	} else {
		return nil, nil, errors.New("CA 私钥格式不支持（PKCS1/PKCS8/EC）")
	}
	return ca, key, nil
}

// IssueFromCA 用经典中间 CA 给指定 IP/域名签发叶子证书，有效期跟随 CA。
// 返回值 certPEM 已拼好证书链（叶子 + CA）。
func IssueFromCA(caCertPEM, caKeyPEM []byte, ips []net.IP, dns []string) (certPEM, keyPEM []byte, err error) {
	return issueWithUsage(caCertPEM, caKeyPEM, "", ips, dns, x509.ExtKeyUsageServerAuth)
}

// issueWithUsage IssueFromCA 的 EKU/CN 参数化版本（frp 客户端证书需要 clientAuth）。
// cn 为空时按"首个 IP → 首个域名 → hanyuxin-panel"推导。
func issueWithUsage(caCertPEM, caKeyPEM []byte, cn string, ips []net.IP, dns []string, usage x509.ExtKeyUsage) (certPEM, keyPEM []byte, err error) {
	// SAN 合法性校验（非法 DNS 名如含空格一律拒绝，与 ML-DSA openssl 路径行为一致）
	ips, dns, err = cleanSANs(ips, dns)
	if err != nil {
		return nil, nil, err
	}
	ca, caKey, err := parseKeyPair(caCertPEM, caKeyPEM)
	if err != nil {
		return nil, nil, err
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	if cn == "" {
		if len(ips) > 0 {
			// 面板以 IP 访问为主，CN 优先取第一个 IP
			cn = ips[0].String()
		} else if len(dns) > 0 {
			cn = dns[0]
		} else {
			cn = "hanyuxin-panel"
		}
	}
	// 正常 CA 签发：有效期跟随 CA（不设固定上限），留 24h 余量避免链校验边界问题
	notAfter := ca.NotAfter.Add(-24 * time.Hour)
	tmpl := x509.Certificate{
		SerialNumber:          bigSerial(),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"mianban"}},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{usage},
		BasicConstraintsValid: true,
		IPAddresses:           ips,
		DNSNames:              dns,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, fmt.Errorf("CA 签发失败: %w", err)
	}
	leaf := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	chain := append(append([]byte{}, leaf...), caCertPEM...)
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return nil, nil, err
	}
	return chain, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

// selfSignedFallback 纯 Go 生成 10 年期 ECDSA P-256 本地自签证书。
// 仅作为内置 ML-DSA CA 签发不可用时的兜底（OpenSSL<3.5 或无 openssl 环境）：
// 不经过任何内置 CA，保证面板/FRP 两条 CA 链不混用；环境支持后由迁移逻辑自动换成内置 CA 链。
func selfSignedFallback(ips []net.IP, dns []string) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	cn := "hanyuxin-panel"
	if len(ips) > 0 {
		cn = ips[0].String()
	} else if len(dns) > 0 {
		cn = dns[0]
	}
	tmpl := x509.Certificate{
		SerialNumber:          bigSerial(),
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"mianban"}},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           ips,
		DNSNames:              dns,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("本地自签失败: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

// Inspect 读取证书 PEM 的主题与有效期（用于状态展示）。
func Inspect(certPEM []byte) (subject string, notAfter time.Time, err error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return "", time.Time{}, errors.New("证书 PEM 无效")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", time.Time{}, err
	}
	return c.Subject.String(), c.NotAfter, nil
}
