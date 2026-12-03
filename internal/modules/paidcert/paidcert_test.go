package paidcert

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	certm "cnb.cool/hanyuxin/panel/internal/modules/cert"
	"cnb.cool/hanyuxin/panel/internal/xinssl"
)

type pemFixture struct{ leaf, chain, key, extra string }

func newPEMFixture(t *testing.T, format string) pemFixture {
	t.Helper()
	newEC := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	rootKey, intermediateKey := newEC(), newEC()
	var leafKey crypto.Signer = newEC()
	if strings.Contains(format, "RSA") {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		leafKey = k
	}
	template := func(serial int64, ca bool) *x509.Certificate {
		return &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: fmt.Sprintf("offline-%d", serial)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign}
	}
	root, intermediate, leaf := template(1, true), template(2, true), template(3, false)
	leaf.DNSNames = []string{"paid.example.com"}
	encodeCert := func(cert, parent *x509.Certificate, pub any, signer crypto.Signer) string {
		der, err := x509.CreateCertificate(rand.Reader, cert, parent, pub, signer)
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	rootPEM := encodeCert(root, root, rootKey.Public(), rootKey)
	intermediatePEM := encodeCert(intermediate, root, intermediateKey.Public(), rootKey)
	leafPEM := encodeCert(leaf, intermediate, leafKey.Public(), intermediateKey)
	var keyDER []byte
	var err error
	keyType := "PRIVATE KEY"
	switch format {
	case "RSA":
		keyType, keyDER = "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(leafKey.(*rsa.PrivateKey))
	case "EC":
		keyType = "EC PRIVATE KEY"
		keyDER, err = x509.MarshalECPrivateKey(leafKey.(*ecdsa.PrivateKey))
	default:
		keyDER, err = x509.MarshalPKCS8PrivateKey(leafKey)
	}
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(leafKey.Public())
	if err != nil {
		t.Fatal(err)
	}
	return pemFixture{leaf: leafPEM, chain: leafPEM + intermediatePEM + rootPEM, key: string(pem.EncodeToMemory(&pem.Block{Type: keyType, Bytes: keyDER})), extra: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))}
}

func TestSplitPEMBundlePreservesChainAndPrivateKeys(t *testing.T) {
	for _, format := range []string{"RSA", "EC", "PKCS8-RSA", "PKCS8-EC"} {
		t.Run(format, func(t *testing.T) {
			f := newPEMFixture(t, format)
			mixed := "\n" + f.extra + f.key + f.leaf + f.extra + strings.TrimPrefix(f.chain, f.leaf) + "\n"
			for _, text := range []string{mixed, strings.ReplaceAll(mixed, "\n", "\r\n")} {
				cert, key, err := splitPEMBundle(text)
				if err != nil {
					t.Fatal(err)
				}
				if cert != f.chain || key != f.key {
					t.Fatal("certificate chain or private key changed")
				}
				pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
				if err != nil || len(pair.Certificate) != 3 {
					t.Fatalf("offline keypair import: chain=%d err=%v", len(pair.Certificate), err)
				}
			}
			for _, data := range []any{
				map[string]any{"cert": f.leaf, "fullchain": f.chain, "private_key": f.key},
				map[string]any{"certificate": f.leaf, "chain": strings.TrimPrefix(f.chain, f.leaf), "nested": []any{f.key}},
				[]any{f.leaf, strings.TrimPrefix(f.chain, f.leaf), f.extra, f.key},
			} {
				cert, key, err := extractPEMBundle(data)
				if err != nil || cert != f.chain || key != f.key {
					t.Fatalf("nested bundle extraction: %v", err)
				}
			}
		})
	}
}

func TestSplitPEMBundleRejectsCorruption(t *testing.T) {
	f := newPEMFixture(t, "EC")
	cases := map[string]string{
		"truncated":               strings.Replace(f.leaf, "-----END CERTIFICATE-----", "-----", 1),
		"wrong-end":               strings.Replace(f.leaf, "END CERTIFICATE", "END PRIVATE KEY", 1),
		"bad-base64-before-valid": "-----BEGIN CERTIFICATE-----\n!!!!\n-----END CERTIFICATE-----\n" + f.chain,
		"bad-middle-block":        f.leaf + "-----BEGIN CERTIFICATE-----\ntruncated\n" + f.key,
		"invalid-cert-DER":        string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid DER")})),
		"invalid-key-DER":         f.chain + string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("invalid DER")})),
		"trailing-junk":           f.chain + f.key + "garbage",
		"encrypted-key":           f.chain + string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("encrypted")})),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			cert, key, err := splitPEMBundle(data)
			if err == nil || cert != "" || key != "" {
				t.Fatalf("corruption accepted: %v", err)
			}
			_, _, err = extractPEMBundle(map[string]any{"pem": data})
			if err == nil {
				t.Fatal("extraction swallowed error")
			}
		})
	}
}

type paidTransport func(*http.Request) (*http.Response, error)

func (f paidTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type offlineImporter struct {
	calls     int
	cert, key []byte
}

func (i *offlineImporter) ImportCert(cert, key []byte, source string) (*certm.ImportResult, error) {
	i.calls++
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
	if len(pair.Certificate) != 3 || source != "xinssl" {
		return nil, fmt.Errorf("incomplete import")
	}
	i.cert, i.key = bytes.Clone(cert), bytes.Clone(key)
	return &certm.ImportResult{Dir: "offline-import"}, nil
}

func TestPaidImportWithMockHTTP(t *testing.T) {
	for _, format := range []string{"RSA", "EC", "PKCS8-RSA", "PKCS8-EC"} {
		t.Run(format, func(t *testing.T) {
			f := newPEMFixture(t, format)
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = sqlDB.Close() })
			if err := db.AutoMigrate(&PaidOrder{}); err != nil {
				t.Fatal(err)
			}
			row := &PaidOrder{OrderID: "offline-order", Status: "pending"}
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
			importer := &offlineImporter{}
			m := &Module{db: db, cert: importer}
			cl := xinssl.NewClient("offline-token", "https://xinssl.invalid")
			chain := f.chain
			cl.HTTP = &http.Client{Transport: paidTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/offline-order/certificate") {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				body, err := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"fullchain": chain, "private_key": f.key}})
				if err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
			})}
			dir, err := m.doImport(cl, row)
			if err != nil || dir != "offline-import" || importer.calls != 1 {
				t.Fatalf("import: %q %v", dir, err)
			}
			if string(importer.cert) != f.chain || string(importer.key) != f.key {
				t.Fatal("imported bytes changed")
			}
			var saved PaidOrder
			if err := db.First(&saved, row.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.Status != "issued" || saved.CertDir != dir {
				t.Fatalf("saved order: %+v", saved)
			}
			chain = strings.Replace(f.chain, "-----END CERTIFICATE-----", "-----", 1)
			if _, err := m.doImport(cl, row); err == nil || !strings.Contains(err.Error(), "损坏") {
				t.Fatalf("corrupt import error: %v", err)
			}
			if importer.calls != 1 {
				t.Fatal("corrupt bundle reached importer")
			}
			var unchanged PaidOrder
			if err := db.First(&unchanged, row.ID).Error; err != nil {
				t.Fatal(err)
			}
			if unchanged.CertDir != saved.CertDir || unchanged.Status != saved.Status {
				t.Fatal("failed import changed order")
			}
		})
	}
}
