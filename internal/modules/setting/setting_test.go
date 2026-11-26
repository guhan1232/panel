package setting

import "testing"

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
