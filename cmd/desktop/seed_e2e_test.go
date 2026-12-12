//go:build windows

// seed_e2e_test.go —— E2E 种子工具（环境变量驱动，缺省 skip）：
// CLU_SEED_KEY / CLU_SEED_FILE / CLU_SEED_HOST / CLU_SEED_ENTRANCE
// 生成 DPAPI 密文并写入 servers.json（配合 --autotest --autotest-open 复现全链路）。
package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"cnb.cool/hanyuxin/panel/internal/desktop/store"
)

func TestSeedE2E(t *testing.T) {
	key := os.Getenv("CLU_SEED_KEY")
	file := os.Getenv("CLU_SEED_FILE")
	host := os.Getenv("CLU_SEED_HOST")
	ent := os.Getenv("CLU_SEED_ENTRANCE")
	if key == "" || file == "" {
		t.Skip("missing env")
	}
	enc, err := store.ProtectSecret(key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"servers": []*store.Server{{
		ID: "test1", Name: "本地面板", Host: host, Entrance: ent,
		BindKey: enc, CreatedAt: time.Now(),
	}}})
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("seeded %s (bind_key prefix %q)", file, enc[:20])
}
