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
	if err := os.WriteFile(p2, []byte("server:\n  listen: :27958\n  tls:\n    enabled: true\ndata_dir: data\n"), 0o600); err != nil {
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