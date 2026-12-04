package setting

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/config"
	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

func TestTLSStatusCASource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name string
		ca   []byte
		want string
	}{
		{name: "builtin default", want: "builtin"},
		{name: "builtin saved", ca: mustSettingCA(t), want: "builtin"},
		{name: "custom saved", ca: []byte("custom CA"), want: "custom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.ca != nil {
				caDir := filepath.Join(dir, "certs", "ca")
				if err := os.MkdirAll(caDir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(caDir, "ca.crt"), tc.ca, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(caDir, "ca.key"), []byte("key"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			m := &Module{cfg: &config.Config{DataDir: dir}}
			rec := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(rec)
			m.tlsStatus(ctx)
			if !strings.Contains(rec.Body.String(), `"ca_source":"`+tc.want+`"`) {
				t.Fatalf("response missing ca_source %s: %s", tc.want, rec.Body.String())
			}
		})
	}
}

func mustSettingCA(t *testing.T) []byte {
	t.Helper()
	cert, _, err := selfcert.BuiltinCA(selfcert.BuiltinPanelCA)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// B11：语义化版本比较——远端旧版本不提示更新（防误降级）。
func TestVersionNewer(t *testing.T) {
	cases := []struct {
		remote, current string
		want            bool
	}{
		{"0.42.19", "0.42.18", true},
		{"v0.43.0", "0.42.18", true},
		{"0.42.17", "0.42.18", false}, // 旧版本：不提示
		{"0.42.18", "0.42.18", false}, // 相同：不提示
		{"1.0.0-rc1", "0.9.9", true},  // 后缀忽略
		{"", "0.42.18", false},
		{"0.42.18.1", "0.42.18", true},
	}
	for _, tc := range cases {
		if got := versionNewer(tc.remote, tc.current); got != tc.want {
			t.Fatalf("versionNewer(%q,%q)=%v，期望 %v", tc.remote, tc.current, got, tc.want)
		}
	}
}
