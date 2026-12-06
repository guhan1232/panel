// pem.go 上游证书响应的 PEM 提取与严格校验（叶子证书 + 中间链 + 私钥配对）。
package paidcert

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"sort"
	"strings"
)

// extractPEMBundle 从上游证书响应的任意结构中提取证书链与私钥 PEM：
// 兼容 map（常见键 cert/certificate/fullchain/private_key/key 等）、纯 PEM 字符串、嵌套结构。
func extractPEMBundle(v any) (certPEM, keyPEM string, err error) {
	var texts []string
	collectTexts(v, &texts, 0)
	seenCerts := map[string]bool{}
	for _, t := range texts {
		c, k, err := splitPEMBundle(t)
		if err != nil {
			return "", "", err
		}
		// 上游可能把叶子、链分开，也可能同时返回 cert 和 fullchain。
		for rest := []byte(c); len(rest) > 0; {
			block, remaining := pem.Decode(rest)
			encoded := string(pem.EncodeToMemory(block))
			if !seenCerts[encoded] {
				certPEM += encoded
				seenCerts[encoded] = true
			}
			rest = remaining
		}
		if k != "" && keyPEM == "" {
			keyPEM = k
		}
	}
	return certPEM, keyPEM, nil
}

func collectTexts(v any, out *[]string, depth int) {
	if depth > 6 || v == nil {
		return
	}
	switch t := v.(type) {
	case string:
		if strings.Contains(t, "-----BEGIN") {
			*out = append(*out, t)
		}
	case map[string]any:
		// 完整链优先，确定性遍历，避免 map 顺序随机及同字段重复收集。
		seen := map[string]bool{}
		for _, k := range []string{"fullchain", "fullchain_pem", "cert", "certificate", "cert_pem", "chain", "ca_bundle", "pem",
			"key", "private_key", "key_pem", "privkey", "privkey_pem"} {
			collectTexts(t[k], out, depth+1)
			seen[k] = true
		}
		var keys []string
		for k := range t {
			if !seen[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			collectTexts(t[k], out, depth+1)
		}
	case []any:
		for _, vv := range t {
			collectTexts(vv, out, depth+1)
		}
	}
}

// splitPEMBundle 把含混合 PEM 块的文本拆分为证书链与私钥（保持原顺序拼接证书）。
func splitPEMBundle(s string) (certPEM, keyPEM string, err error) {
	rest := bytes.TrimSpace([]byte(s))
	begin := []byte("-----BEGIN ")
	for len(rest) > 0 {
		if !bytes.HasPrefix(rest, begin) {
			return "", "", fmt.Errorf("PEM 块外存在无效内容")
		}
		// pem.Decode 会跳过损坏块寻找下一个有效块，因此一次只给它一个候选块。
		end := len(rest)
		if next := bytes.Index(rest[len(begin):], begin); next >= 0 {
			end = len(begin) + next
		}
		block, trailing := pem.Decode(rest[:end])
		if block == nil || len(bytes.TrimSpace(trailing)) != 0 {
			return "", "", fmt.Errorf("PEM 块不完整或编码无效")
		}
		encoded := string(pem.EncodeToMemory(block))
		switch block.Type {
		case "CERTIFICATE":
			if _, err := x509.ParseCertificate(block.Bytes); err != nil {
				return "", "", fmt.Errorf("证书解析失败: %w", err)
			}
			certPEM += encoded
		case "RSA PRIVATE KEY", "EC PRIVATE KEY", "PRIVATE KEY":
			var err error
			switch block.Type {
			case "RSA PRIVATE KEY":
				_, err = x509.ParsePKCS1PrivateKey(block.Bytes)
			case "EC PRIVATE KEY":
				_, err = x509.ParseECPrivateKey(block.Bytes)
			case "PRIVATE KEY":
				_, err = x509.ParsePKCS8PrivateKey(block.Bytes)
			}
			if err != nil {
				return "", "", fmt.Errorf("私钥解析失败 (%s): %w", block.Type, err)
			}
			if keyPEM == "" {
				keyPEM = encoded
			}
		default:
			if strings.Contains(block.Type, "PRIVATE KEY") {
				return "", "", fmt.Errorf("不支持的私钥类型: %s", block.Type)
			}
			// 公钥、CSR 等其它完整 PEM 块不作为证书或私钥导入。
		}
		rest = bytes.TrimSpace(rest[end:])
	}
	return certPEM, keyPEM, nil
}