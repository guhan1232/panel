package node

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	sqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

func nodeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&core.Setting{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// core.OK 响应外壳（HTTP 恒 200，业务码在 body）。
func bodyCode(t *testing.T, w *httptest.ResponseRecorder) (int, map[string]any) {
	t.Helper()
	var resp struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v %s", err, w.Body.String())
	}
	return resp.Code, resp.Data
}

// SEC-15：只读 Token（任意 scope）经 GET /api/nodes/token 不得领取 Agent 接入凭据
// 明文——该凭据可换取另一认证通道的写入能力（登记节点/写指标）；
// 真正管理员会话不受影响仍可部署节点。
func TestGetTokenRejectsReadOnlyToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const agentToken = "synthetic-agent-token-0123456789abcdef"
	db := nodeTestDB(t)
	if err := core.SetSetting(db, core.KNodeToken, agentToken); err != nil {
		t.Fatal(err)
	}
	m := New(db)
	r := gin.New()
	r.GET("/api/nodes/token", func(c *gin.Context) {
		// 模拟鉴权中间件注入的 Token 只读标记（真实链路 c.Set("token_readonly", rec.ReadOnly)）
		if c.Query("ro") == "1" {
			c.Set("token_readonly", true)
			c.Set("role", "admin")
			c.Set("user", "api")
		} else {
			c.Set("token_readonly", false)
			c.Set("role", "admin")
			c.Set("user", "root")
		}
		m.getToken(c)
	})
	call := func(ro string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/nodes/token?ro="+ro, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 只读 Token：不返回明文，仅掩码状态（configured=true, token=""）
	w := call("1")
	code, data := bodyCode(t, w)
	if code != 0 {
		t.Fatalf("只读 Token 应 200+掩码而非报错: %d %s", code, w.Body.String())
	}
	if got, _ := data["token"].(string); got != "" {
		t.Fatalf("只读 Token 不得领取接入凭据明文，实际返回: %q", got)
	}
	if conf, _ := data["configured"].(bool); !conf {
		t.Fatal("掩码状态应显示 configured=true")
	}

	if containsStr(w.Body.String(), agentToken) {
		t.Fatal("只读 Token 响应体泄露了 Agent 接入凭据")
	}

	// 真正管理员会话：仍可领取（部署节点能力不受影响）
	w = call("0")
	_, data = bodyCode(t, w)
	if got, _ := data["token"].(string); got != agentToken {
		t.Fatalf("管理员会话应可领取接入凭据, 实际: %q", got)
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && indexOf(s, sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}