// testutil_test.go —— 单测辅助：fake 设置读取器与 JSON 编码。
package virt

import (
	"encoding/json"
	"testing"
)

// fakeReader LoadConfig 依赖的 GetSetting 接口的内存实现。
type fakeReader map[string]string

func (f fakeReader) GetSetting(key string) string { return f[key] }

// mustJSON 编码失败直接终止测试。
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("JSON 编码失败: %v", err)
	}
	return string(raw)
}