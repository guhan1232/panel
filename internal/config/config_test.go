package config

import (

	"os"
	"path/filepath"
	"testing"
)

// tls.acme_first_boot 标记解析（install.sh 预检通过时由 sed 写入）与老配置兼容。
func TestLoadAcmeFirstBoot(t *testing.T) {
	dir := t.TempDir()
	// 场景 1：新装带标记（install.sh sed 后的形态，字段在 enabled 之前）
	p1 := filepath.Join(dir, "a.yaml")
	if err := os.WriteFile(p1, []byte("server:\n  listen: :27958\n  entrance: 02b93ca4\n  tls:\n    acme_first_boot: true\n    enabled: true\ndata_dir: data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p1)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Server.TLS.AcmeFirstBoot {
		t.Fatal("带 acme_first_boot: true 的配置解析结果为 false")
	}
	if !cfg.Server.TLS.Enabled {
		t.Fatal("enabled 应为 true")
	}
	// 场景 2：老配置无该字段（向后兼容，解析为 false 不报错）
	p2 := filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(p2, []byte("server:\n  listen: :27958\n  entrance: 02b93ca4\n  tls:\n    enabled: true\ndata_dir: data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg2, err := Load(p2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.Server.TLS.AcmeFirstBoot {
		t.Fatal("无 acme_first_boot 字段的老配置不应解析出 true")
	}
	// 场景 3：Save/Load 往返保留字段（标记清除写回后不漂移）
	cfg.Server.TLS.AcmeFirstBoot = false
	if err := cfg.Save(p1); err != nil {
		t.Fatal(err)
	}
	cfg3, err := Load(p1)
	if err != nil {
		t.Fatal(err)
	}
	if cfg3.Server.TLS.AcmeFirstBoot {
		t.Fatal("Save(false) 后重新 Load 应为 false")
	}
}
// SEC-09：空/截断配置与缺少安全入口的配置必须拒绝静默降级，不以默认值无声启动。
func TestLoadRejectsBlankAndEntranceless(t *testing.T) {
	dir := t.TempDir()
	// 空白文件（WriteFile 中断/磁盘满的典型残留）→ 拒绝启动
	p1 := filepath.Join(dir, "blank.yaml")
	if err := os.WriteFile(p1, []byte("   \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p1); err == nil {
		t.Fatal("空白配置应拒绝启动而非静默降级")
	}
	// 零字节文件 → 拒绝启动
	p2 := filepath.Join(dir, "empty.yaml")
	if err := os.WriteFile(p2, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p2); err == nil {
		t.Fatal("零字节配置应拒绝启动而非静默降级")
	}
	// 解析成功但缺 server.entrance → 拒绝启动（无入口面板不可访问）
	p3 := filepath.Join(dir, "noent.yaml")
	if err := os.WriteFile(p3, []byte("server:\n  listen: :27958\ndata_dir: data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p3); err == nil {
		t.Fatal("缺少 entrance 的配置应拒绝启动")
	}
	// 原文件在拒绝后必须原样保留，便于人工从备份恢复
	data, rerr := os.ReadFile(p1)
	if rerr != nil || string(data) != "   \n" {
		t.Fatal("拒绝启动后原配置文件应保持不变")
	}
}

// SEC-09：Save 采用临时文件+rename 原子替换，成功后不留 .tmp 残留。
func TestSaveAtomicNoTmpResidue(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	cfg := defaultConfig()
	if err := cfg.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("Save 成功后不应残留 .tmp 临时文件")
	}
	cfg2, err := Load(p)
	if err != nil {
		t.Fatalf("原子保存后的配置应可正常读回: %v", err)
	}
	if cfg2.Server.Entrance != cfg.Server.Entrance {
		t.Fatal("Save/Load 往返应保留 entrance")
	}
}