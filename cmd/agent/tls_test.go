package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func testAgentTLS(t *testing.T, handler http.Handler) (*httptest.Server, *x509.Certificate, string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(handler)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	s.StartTLS()
	t.Cleanup(s.Close)
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return s, cert, hex.EncodeToString(sum[:])
}

func TestAgentPinHandshakeBeforeHello(t *testing.T) {
	var requests atomic.Int32
	hellos := make(chan msgOut, 4)
	upgrader := websocket.Upgrader{}
	s, cert, pin := testAgentTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		var hello msgOut
		if ws.ReadJSON(&hello) == nil {
			hellos <- hello
		}
	}))
	quit := make(chan os.Signal)
	wrong := strings.Repeat("00", 32)
	for _, bad := range []string{wrong, "", "malformed-pin"} {
		if err := run(s.URL, "synthetic-token", "test", "test", bad, quit); err == nil {
			t.Fatal("untrusted certificate unexpectedly accepted")
		}
	}
	if requests.Load() != 0 {
		t.Fatal("HTTP/credentials reached an untrusted TLS peer")
	}
	for _, good := range []string{pin, base64.StdEncoding.EncodeToString(mustHex(t, pin))} {
		_ = run(s.URL, "synthetic-token", "test", "test", good, quit)
		select {
		case hello := <-hellos:
			if hello.Type != "hello" || hello.Token != "synthetic-token" {
				t.Fatal("missing hello")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("self-signed correct pin did not reach hello")
		}
	}
	if err := verifyCAPin([][]byte{cert.Raw}, pin); err != nil {
		t.Fatal(err)
	}
	if verifyCAPin(nil, pin) == nil || verifyCAPin([][]byte{[]byte("invalid")}, pin) == nil {
		t.Fatal("invalid certificate accepted")
	}
	// A new key at the same logical panel cannot inherit the old trust pin.
	changed, _, _ := testAgentTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	before := requests.Load()
	if err := run(changed.URL, "synthetic-token", "test", "test", pin, quit); err == nil {
		t.Fatal("changed certificate accepted")
	}
	if requests.Load() != before {
		t.Fatal("request reached changed certificate")
	}
}

func mustHex(t *testing.T, pin string) []byte {
	t.Helper()
	b, err := hex.DecodeString(pin)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAgentPinRejectsPlaintext(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer s.Close()
	pin := strings.Repeat("01", 32)
	for _, address := range []string{s.URL, strings.Replace(s.URL, "http://", "ws://", 1), strings.TrimPrefix(s.URL, "http://")} {
		if err := run(address, "synthetic-token", "test", "test", pin, make(chan os.Signal)); err == nil || !strings.Contains(err.Error(), "禁止明文") {
			t.Fatalf("plaintext not rejected: %v", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("plaintext server contacted")
	}
}

func TestAgentCAMode(t *testing.T) {
	s, cert, _ := testAgentTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	cfg, err := agentTLSConfig(strings.Replace(s.URL, "https://", "wss://", 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InsecureSkipVerify || cfg.VerifyConnection != nil {
		t.Fatal("CA mode bypasses standard validation")
	}
	// An isolated root pool models a normally trusted CA; no system trust changes.
	cfg.RootCAs = x509.NewCertPool()
	cfg.RootCAs.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: cfg}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	response, err := client.Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	wrongName := cfg.Clone()
	wrongName.ServerName = "different.invalid"
	conn, err := tls.Dial("tcp", s.Listener.Addr().String(), wrongName)
	if err == nil {
		conn.Close()
		t.Fatal("CA mode ignored hostname")
	}
}
