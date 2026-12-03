package term

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"cnb.cool/hanyuxin/panel/internal/auth"
	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/core"
)

func TestTerminalHandshakePermissionMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := core.OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	cfg := &config.Config{DataDir: dir}
	cfg.Server.Secret = strings.Repeat("ab", 32)
	svc := auth.New(db, cfg)
	r := gin.New()
	g := r.Group("/api", svc.Middleware(), svc.RequireRole(auth.RoleAdmin, auth.RoleOperator))
	Register(g, db)
	RegisterSSH(g, db, cfg)
	RegisterDockerExec(g, db)
	for _, role := range []string{"viewer", "operator", "admin"} {
		u := core.User{Username: "user_" + role, Role: role}
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		s := core.Session{Token: "session_" + role, UserID: u.ID, Client: auth.SessionClientApp, CreatedAt: time.Now(), LastActiveAt: time.Now(), ExpiresAt: time.Now().Add(30 * 24 * time.Hour)}
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name, bearer, mode string
		scopes             []string
		readonly, denied   bool
	}{
		{"readonly-term", "api-test", "custom", []string{"term"}, true, true},
		{"readwrite-term", "api-test", "custom", []string{"term"}, false, false},
		{"wrong-scope", "api-test", "custom", []string{"files"}, false, true},
		{"readonly-full-record", "api-test", "full", nil, true, true},
		{"full", "api-test", "full", nil, false, false},
		{"viewer", "session_viewer", "", nil, false, true},
		{"operator", "session_operator", "", nil, false, false},
		{"admin", "session_admin", "", nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mode != "" {
				if err := auth.SaveTokenRecord(db, &auth.APITokenRec{Token: "api-test", Mode: tc.mode, Scopes: tc.scopes, ReadOnly: tc.readonly}); err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range []string{"/api/ws/terminal", "/api/ws/ssh"} {
				// 缺少握手 key，授权请求进入 Upgrader 后得到 400；不启动真实 shell/SSH。
				req := httptest.NewRequest("GET", path, nil)
				req.Header.Set("Authorization", "Bearer "+tc.bearer)
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", "websocket")
				req.Header.Set("Sec-WebSocket-Version", "13")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				want := 400
				if tc.denied {
					want = 403
				}
				if w.Code != want {
					t.Fatalf("%s: status=%d want=%d %s", path, w.Code, want, w.Body.String())
				}
			}
		})
	}
	// 真正的 SSH WebSocket 握手：在发送凭据/拨号之前关闭，不执行系统操作。
	server := httptest.NewServer(r)
	defer server.Close()
	for _, readonly := range []bool{true, false} {
		if err := auth.SaveTokenRecord(db, &auth.APITokenRec{Token: "api-test", Mode: "custom", Scopes: []string{"term"}, ReadOnly: readonly}); err != nil {
			t.Fatal(err)
		}
		h := http.Header{"Authorization": []string{"Bearer api-test"}}
		ws, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/ws/ssh?quick=1", h)
		if readonly {
			if err == nil || resp == nil || resp.StatusCode != 403 {
				t.Fatalf("只读握手未拒绝: %v %v", resp, err)
			}
			resp.Body.Close()
		} else {
			if err != nil {
				t.Fatal(err)
			}
			ws.Close()
		}
	}
}
