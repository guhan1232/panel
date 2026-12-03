package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
)

type mcpTransport func(*http.Request) (*http.Response, error)

func (f mcpTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestJSONRPCAndMCPVersionContract(t *testing.T) {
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
	if err := db.AutoMigrate(&core.Setting{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Server.Secret = strings.Repeat("ab", 32)
	cfg.Server.Listen = ":27958"
	m := New(db, cfg, auth.New(db, cfg))
	calls := 0
	m.hc = &http.Client{Transport: mcpTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer offline-token" {
			t.Fatalf("loopback request: %s %s", r.Method, r.URL)
		}
		if r.URL.Path == "/api/sites" {
			return nil, context.DeadlineExceeded
		}
		if r.URL.Path != "/api/dashboard/summary" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Request: r}, nil
	})}
	router := gin.New()
	router.POST("/mcp", m.handle)
	cases := []struct {
		name, request string
		errorCode     int
		protocol      string
		toolError     bool
	}{
		{"initialize-supported", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`, 0, mcpProtocolVersion, false},
		{"initialize-unsupported", `{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2099-01-01"}}`, 0, mcpProtocolVersion, false},
		{"initialize-default", `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`, 0, mcpProtocolVersion, false},
		{"initialize-invalid-params", `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":123}}`, -32602, "", false},
		{"tools-list", `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, 0, "", false},
		{"tools-call", `{"jsonrpc":"2.0","id":"call","method":"tools/call","params":{"name":"panel_status","arguments":{}}}`, 0, "", false},
		{"tools-call-failure", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"list_sites","arguments":{}}}`, 0, "", true},
		{"unknown-tool", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"not-a-tool"}}`, 0, "", true},
		{"invalid-params", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":123}`, -32602, "", false},
		{"unknown-method", `{"jsonrpc":"2.0","id":9,"method":"unknown"}`, -32601, "", false},
		{"invalid-rpc-version", `{"jsonrpc":"2025-03-26","id":10,"method":"tools/list"}`, -32600, "", false},
		{"invalid-json", `{`, -32600, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(tc.request))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer offline-token")
			router.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatalf("status: %d", w.Code)
			}
			var response struct {
				JSONRPC string                     `json:"jsonrpc"`
				ID      json.RawMessage            `json:"id"`
				Result  map[string]json.RawMessage `json:"result"`
				Error   *rpcErr                    `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.JSONRPC != "2.0" {
				t.Fatalf("jsonrpc: %q", response.JSONRPC)
			}
			var request rpcReq
			if json.Unmarshal([]byte(tc.request), &request) == nil && string(response.ID) != string(request.ID) {
				t.Fatalf("ID changed: %s", response.ID)
			}
			if tc.errorCode != 0 {
				if response.Error == nil || response.Error.Code != tc.errorCode || response.Result != nil {
					t.Fatalf("error response: %s", w.Body.String())
				}
				return
			}
			if response.Error != nil || response.Result == nil {
				t.Fatalf("result: %s", w.Body.String())
			}
			if tc.protocol != "" {
				var version string
				_ = json.Unmarshal(response.Result["protocolVersion"], &version)
				if version != tc.protocol {
					t.Fatalf("negotiated version: %q", version)
				}
			} else if _, ok := response.Result["protocolVersion"]; ok {
				t.Fatal("MCP version leaked into ordinary result")
			}
			if tc.name == "tools-list" && len(response.Result["tools"]) == 0 {
				t.Fatal("missing tool list")
			}
			if tc.toolError && string(response.Result["isError"]) != "true" {
				t.Fatal("missing tool error flag")
			}
			if tc.name == "tools-call" && !strings.Contains(string(response.Result["content"]), "ok") {
				t.Fatal("missing tool output")
			}
		})
	}
	if calls != 2 {
		t.Fatalf("loopback calls: %d", calls)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)))
	if w.Code != 202 || w.Body.Len() != 0 {
		t.Fatalf("notification: %d %s", w.Code, w.Body.String())
	}
}
