package traffic

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func collectorDB(t *testing.T) *Module {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "traffic.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	m := New(db)
	if err := m.migrate(); err != nil {
		t.Fatal(err)
	}
	return m
}

func accessLine(ip, day string, n int) string {
	return fmt.Sprintf("%s - - [%s/Dec/2026:12:00:00 +0800] \"GET / HTTP/1.1\" 200 %d \"-\" \"curl\"\n", ip, day, n)
}

func putLog(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func collectLog(t *testing.T, m *Module, path string, want int) {
	t.Helper()
	got, err := m.collectPath("site", path)
	if err != nil || got != want {
		t.Fatalf("collect = %d, %v; want %d", got, err, want)
	}
}

func assertDay(t *testing.T, m *Module, day string, pv, uv, size int64) {
	t.Helper()
	var row SiteTrafficDaily
	if err := m.db.First(&row, "site = ? AND day = ?", "site", day).Error; err != nil {
		t.Fatal(err)
	}
	if row.PV != pv || row.UV != uv || row.BytesSent != size {
		t.Fatalf("day %s: %+v; want pv=%d uv=%d bytes=%d", day, row, pv, uv, size)
	}
}

func assertOffset(t *testing.T, m *Module, path string, want int64) {
	t.Helper()
	var off TrafficOffset
	if err := m.db.First(&off, "path = ?", path).Error; err != nil {
		t.Fatal(err)
	}
	if off.Offset != want {
		t.Fatalf("offset=%d want=%d", off.Offset, want)
	}
}

func TestCollectorMultilineCrossDayAndLateLogs(t *testing.T) {
	m := collectorDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	data := accessLine("1.1.1.1", "01", 100) + accessLine("1.1.1.1", "02", 200) + accessLine("8.8.8.8", "02", 300)
	putLog(t, path, data)
	collectLog(t, m, path, 3)
	assertDay(t, m, "2026-12-01", 1, 1, 100)
	assertDay(t, m, "2026-12-02", 2, 2, 500)
	// 重启后同一 IP 的迟到日志，不能减少前一天 UV 或重复计入 UV。
	m = New(m.db)
	data += accessLine("1.1.1.1", "01", 400) + accessLine("1.1.1.1", "02", 500)
	putLog(t, path, data)
	collectLog(t, m, path, 2)
	collectLog(t, m, path, 0)
	assertDay(t, m, "2026-12-01", 2, 1, 500)
	assertDay(t, m, "2026-12-02", 3, 2, 1000)
	assertOffset(t, m, path, int64(len(data)))
	var ip SiteTrafficIP
	if err := m.db.First(&ip, "ip = ?", "1.1.1.1").Error; err != nil {
		t.Fatal(err)
	}
	if ip.Hits != 4 || ip.BytesSent != 1200 || ip.FirstAt.Day() != 1 || ip.LastAt.Day() != 2 || ip.LastDay != "2026-12-02" {
		t.Fatalf("ip: %+v", ip)
	}
}

func TestCollectorHalfLineChunksAndRestart(t *testing.T) {
	m := collectorDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	line := accessLine("1.1.1.1", "01", 10)
	// 超过 64KB 的单行 + 跨多个提交批次；保留可解析但没有换行的尾行。
	long := strings.TrimSuffix(line, "\n") + strings.Repeat("x", collectBatch+11) + "\r\n"
	data := strings.Repeat(line, 1500) + long + "invalid\n\n"
	putLog(t, path, data+strings.TrimSuffix(line, "\n"))
	collectLog(t, m, path, 1501)
	assertOffset(t, m, path, int64(len(data)))
	collectLog(t, m, path, 0)
	m = New(m.db)
	putLog(t, path, data+line)
	collectLog(t, m, path, 1)
	assertDay(t, m, "2026-12-01", 1502, 1, 15020)
	assertOffset(t, m, path, int64(len(data+line)))
}

func TestCollectorRotation(t *testing.T) {
	for _, kind := range []string{"rename", "truncate", "regrow"} {
		t.Run(kind, func(t *testing.T) {
			m := collectorDB(t)
			path := filepath.Join(t.TempDir(), "access.log")
			old := strings.Repeat(accessLine("1.1.1.1", "01", 100), 3)
			putLog(t, path, old+"half line without newline")
			collectLog(t, m, path, 3)
			if kind == "rename" {
				if err := os.Rename(path, path+".1"); err != nil {
					t.Fatal(err)
				}
			}
			count := 1
			if kind != "truncate" {
				count = 5
			} // 新文件比旧 offset 大也要识别
			fresh := strings.Repeat(accessLine("8.8.8.8", "02", 200), count)
			putLog(t, path, fresh)
			m = New(m.db) // 包含 Windows 无 inode 时的持久指纹检测
			collectLog(t, m, path, count)
			collectLog(t, m, path, 0)
			assertDay(t, m, "2026-12-01", 3, 1, 300)
			assertDay(t, m, "2026-12-02", int64(count), 1, int64(count*200))
			assertOffset(t, m, path, int64(len(fresh)))
		})
	}
}

func TestCollectorFailureRetainsAtomicBatch(t *testing.T) {
	for _, table := range []string{"site_traffic_ips", "site_traffic_visitors", "site_traffic_dailies", "traffic_offsets", "commit"} {
		t.Run(table, func(t *testing.T) {
			m := collectorDB(t)
			path := filepath.Join(t.TempDir(), "access.log")
			old := accessLine("1.1.1.1", "01", 100)
			putLog(t, path, old)
			collectLog(t, m, path, 1)
			if table == "commit" {
				for _, sql := range []string{
					"PRAGMA foreign_keys = ON",
					"CREATE TABLE parent (id INTEGER PRIMARY KEY)",
					"CREATE TABLE child (id INTEGER REFERENCES parent(id) DEFERRABLE INITIALLY DEFERRED)",
					"CREATE TRIGGER fail BEFORE INSERT ON traffic_offsets BEGIN INSERT INTO child VALUES (99); END",
				} {
					if err := m.db.Exec(sql).Error; err != nil {
						t.Fatal(err)
					}
				}
			} else {
				if err := m.db.Exec("CREATE TRIGGER fail BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(ABORT, 'injected'); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			data := old + accessLine("1.1.1.1", "01", 200) + accessLine("8.8.8.8", "02", 300)
			putLog(t, path, data)
			if _, err := m.collectPath("site", path); err == nil {
				t.Fatal("expected DB failure")
			}
			assertOffset(t, m, path, int64(len(old)))
			assertDay(t, m, "2026-12-01", 1, 1, 100)
			var n int64
			if err := m.db.Model(&SiteTrafficVisitor{}).Count(&n).Error; err != nil || n != 1 {
				t.Fatalf("visitor count=%d err=%v", n, err)
			}
			if len(m.buf) != 2 || len(m.offsets) != 1 {
				t.Fatal("failed buffer discarded")
			}
			if _, err := m.collectPath("site", path); err == nil {
				t.Fatal("retry must still fail")
			}
			if err := m.db.Exec("DROP TRIGGER fail").Error; err != nil {
				t.Fatal(err)
			}
			// 失败期间日志已轮转；保留的旧批次仍须提交，再处理新文件。
			if err := os.Rename(path, path+".1"); err != nil {
				t.Fatal(err)
			}
			putLog(t, path, accessLine("8.8.8.8", "02", 400))
			collectLog(t, m, path, 1)
			collectLog(t, m, path, 0)
			assertDay(t, m, "2026-12-01", 2, 1, 300)
			assertDay(t, m, "2026-12-02", 2, 1, 700)
			if len(m.buf) != 0 || len(m.offsets) != 0 {
				t.Fatal("committed buffer retained")
			}
		})
	}
}

func TestCollectorFailureRestartReplaysUncommitted(t *testing.T) {
	m := collectorDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	putLog(t, path, accessLine("1.1.1.1", "01", 100))
	if err := m.db.Exec("CREATE TRIGGER fail BEFORE INSERT ON traffic_offsets BEGIN SELECT RAISE(ABORT, 'injected'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := m.collectPath("site", path); err == nil {
		t.Fatal("expected error")
	}
	if err := m.db.Exec("DROP TRIGGER fail").Error; err != nil {
		t.Fatal(err)
	}
	m = New(m.db)
	collectLog(t, m, path, 1)
	collectLog(t, m, path, 0)
	assertDay(t, m, "2026-12-01", 1, 1, 100)
}

func TestCollectorOffsetLookupFailure(t *testing.T) {
	m := collectorDB(t)
	path := filepath.Join(t.TempDir(), "access.log")
	putLog(t, path, accessLine("1.1.1.1", "01", 100))
	if err := m.db.Migrator().DropTable(&TrafficOffset{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.collectPath("site", path); err == nil {
		t.Fatal("lookup failure treated as first scan")
	}
	if len(m.buf) != 0 {
		t.Fatal("ingested despite offset lookup error")
	}
}

func TestCollectorBackfillBoundary(t *testing.T) {
	for _, boundary := range []bool{false, true} {
		t.Run(fmt.Sprint(boundary), func(t *testing.T) {
			m := collectorDB(t)
			path := filepath.Join(t.TempDir(), "access.log")
			line := accessLine("1.1.1.1", "01", 100)
			// 恰好从完整行开头起读，或从可解析的行中部起读。
			prefix := "x"
			if boundary {
				prefix = "\n"
			}
			data := prefix + line + strings.Repeat("x", maxBackfill-len(line)-len(line)-1) + "\n" + line
			putLog(t, path, data)
			want := 1
			if boundary {
				want = 2
			}
			collectLog(t, m, path, want)
			assertDay(t, m, "2026-12-01", int64(want), 1, int64(want*100))
		})
	}
}
