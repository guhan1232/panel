package filem

import (
	"path/filepath"
	"testing"
)

func TestDeniedMcserversException(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	m := New(data)

	// MC 实例子树放行（含根目录本身、嵌套日志目录）
	for _, p := range []string{
		filepath.Join(data, "mcservers"),
		filepath.Join(data, "mcservers", "ccccc"),
		filepath.Join(data, "mcservers", "ccccc", "logs", "latest.log"),
	} {
		if err := m.denied(p); err != nil {
			t.Fatalf("mcservers 子树应放行 %s: %v", p, err)
		}
	}

	// 数据目录其余位置仍拒止（数据库、证书、目录根等）
	for _, p := range []string{
		data,
		filepath.Join(data, "panel.db"),
		filepath.Join(data, "panel.db-wal"),
		filepath.Join(data, "certs"),
		filepath.Join(data, "certs", "panel.crt"),
		filepath.Join(data, "appstore", "scripts", "java-env"),
		filepath.Join(data, "recycle"),
	} {
		if err := m.denied(p); err == nil {
			t.Fatalf("应拒绝 %s", p)
		}
	}

	// extraDenied 独立生效，不受 mcservers 例外影响
	cfg := filepath.Join(base, "config.yaml")
	m2 := New(data, cfg)
	if err := m2.denied(cfg); err == nil {
		t.Fatal("config.yaml 应拒绝")
	}
	if err := m2.denied(filepath.Join(data, "mcservers", "ccccc")); err != nil {
		t.Fatalf("extraDenied 不应影响 mcservers 放行: %v", err)
	}
}
