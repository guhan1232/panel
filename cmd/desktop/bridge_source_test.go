//go:build windows

package main

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

type isolatedWebView struct {
	webview2.WebView
	browser   any
	navigated string
	scripts   []string
}

func (w *isolatedWebView) SetTitle(string)     {}
func (w *isolatedWebView) Navigate(url string) { w.navigated = url }
func (w *isolatedWebView) Init(script string)  { w.scripts = append(w.scripts, script) }
func (w *isolatedWebView) Eval(string)         {}

func TestBridgeSourceAuthorization(t *testing.T) {
	w := &isolatedWebView{}
	b := &bridge{w: w, st: store.Load(t.TempDir()), mgrOrigin: "http://127.0.0.1:23456"}
	b.register()
	b.registerTestLog()
	for _, source := range []string{"https://remote.invalid/", "http://127.0.0.1:23457/", "http://127.0.0.1:23456.evil/", "http://127.0.0.1:23456/fs/dl", "http://x@127.0.0.1:23456/", "about:blank", "", "http://127.0.0.1:23456/%2f"} {
		for _, method := range append(append([]string{}, boundNames...), "__testLog") {
			if method == "appHome" {
				continue
			}
			// Attacker-supplied origin/source fields must never authorize calls.
			message := mustJSON(map[string]any{"id": 1, "method": method, "params": []any{}, "source": b.mgrOrigin, "origin": b.mgrOrigin})
			if _, _, err := b.callFromSource(source, message); err == nil || !strings.Contains(err.Error(), "local management") {
				t.Fatalf("%s authorized %s: %v", source, method, err)
			}
		}
	}
	payload := mustJSON(store.SavePayload{Host: "https://synthetic.invalid", Entrance: "test", BindKey: "synthetic-bind"})
	message := mustJSON(map[string]any{"id": 2, "method": "srvSave", "params": []string{payload}})
	if _, _, err := b.callFromSource("https://remote.invalid", message); err == nil {
		t.Fatal("remote save accepted")
	}
	if len(b.st.ListViews()) != 0 {
		t.Fatal("unauthorized save mutated store")
	}
	if _, result, err := b.callFromSource(b.mgrOrigin+"/", message); err != nil || result.(map[string]interface{})["ok"] != true {
		t.Fatalf("local save: %v %v", result, err)
	}
	if len(b.st.ListViews()) != 1 {
		t.Fatal("local management not functional")
	}
	if _, _, err := b.callFromSource("https://remote.invalid/", `{"method":"appHome","params":[]}`); err != nil || w.navigated != b.mgrOrigin {
		t.Fatal("return home action blocked")
	}
}

func TestOpenChangedHostDoesNotInjectOldSecrets(t *testing.T) {
	st := store.Load(t.TempDir())
	sv, err := st.Upsert(store.SavePayload{Host: "https://old.invalid", Entrance: "entry", BindKey: "synthetic-old-bind", Password: "synthetic-old-password", Username: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Upsert(store.SavePayload{ID: sv.ID, Host: "https://new.invalid", Entrance: "entry", Username: "test"}); err != nil {
		t.Fatal(err)
	}
	w := &isolatedWebView{}
	b := &bridge{w: w, st: st, mgrOrigin: "http://127.0.0.1:23456"}
	b.register()
	message := mustJSON(map[string]any{"method": "srvOpen", "params": []string{sv.ID}})
	if _, result, err := b.callFromSource(b.mgrOrigin+"/", message); err != nil || result != "ok" {
		t.Fatalf("open: %v %v", result, err)
	}
	if len(w.scripts) != 0 || w.navigated != "https://new.invalid/s/entry" {
		t.Fatal("changed host injected old credentials")
	}
}

// A COM event fixture exercises the actual adapter and Source getter without
// launching WebView2 or touching a user profile. Only synthetic strings cross ABI.
type syntheticMessageEvent struct {
	vtable          *[6]uintptr
	source, message string
	failSource      bool
}

func allocCOMString(value string, output **uint16) uintptr {
	units, _ := windows.UTF16FromString(value)
	hr, _, _ := syscall.NewLazyDLL("shlwapi.dll").NewProc("SHStrDupW").Call(
		uintptr(unsafe.Pointer(&units[0])), uintptr(unsafe.Pointer(output)))
	return hr
}

func TestNativeWebMessageSource(t *testing.T) {
	var table [6]uintptr
	table[3] = windows.NewCallback(func(e *syntheticMessageEvent, out **uint16) uintptr {
		if e.failSource {
			return 0x80004005
		}
		return allocCOMString(e.source, out)
	})
	table[5] = windows.NewCallback(func(e *syntheticMessageEvent, out **uint16) uintptr { return allocCOMString(e.message, out) })
	event := &syntheticMessageEvent{vtable: &table, source: "https://remote.invalid/", message: `{"method":"srvList","params":[],"source":"http://127.0.0.1:23456/"}`}
	b := &bridge{mgrOrigin: "http://127.0.0.1:23456"}
	called := 0
	_ = b.bind("srvList", func() string { called++; return "synthetic" })
	w := &isolatedWebView{browser: edge.NewChromium()}
	guard, err := installSourceBridge(w, func(source, message string) { _, _, _ = b.callFromSource(source, message) })
	if err != nil {
		t.Fatal(err)
	}
	defer guard.close()
	invoke := func() {
		syscall.SyscallN(guard.vtable[3], uintptr(guard.handler), 0, uintptr(unsafe.Pointer(event)))
		runtime.KeepAlive(event)
	}
	invoke()
	if called != 0 {
		t.Fatal("spoofed body source bypassed native event Source")
	}
	event.source = b.mgrOrigin + "/"
	invoke()
	if called != 1 {
		t.Fatal("local native source not dispatched")
	}
	event.failSource = true
	invoke()
	if called != 1 {
		t.Fatal("source getter failure did not fail closed")
	}
	if _, err := installSourceBridge(&isolatedWebView{}, func(string, string) {}); err == nil {
		t.Fatal("unsupported browser silently allowed")
	}
}

func TestProbeRejectsUntrustedCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("HTTP reached untrusted server") }))
	defer s.Close()
	if result := probePanel(s.URL, "synthetic", time.Second*3); result.OK {
		t.Fatal("self-signed probe silently trusted")
	}
}
