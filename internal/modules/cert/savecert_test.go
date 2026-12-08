package cert

import (
	"crypto/tls"
	"os"
	"path/filepath"
	"sync"
	"testing"

	sqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/selfcert"
)

// saveCertContract CLOUD-07 证书发布一致性：成对发布（SEC-10 复用）+
// 元数据原子写 + 按域串行。返回已发布一整代的模块与证书目录。
func saveCertContract(t *testing.T, db *gorm.DB, root, domain string) (*Module, string, []byte, []byte) {
	t.Helper()
	m := New(db, root)
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{domain})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := m.saveCert(domain, certPEM, keyPEM, certMeta{Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return m, dir, certPEM, keyPEM
}

// assertPairOnDisk 磁盘上的证书对必须能配对解析（失配的一代是事故）。
func assertPairOnDisk(t *testing.T, dir string) {
	t.Helper()
	certPEM, err := os.ReadFile(filepath.Join(dir, "fullchain.pem"))
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, "privkey.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatalf("磁盘证书对失配: %v", err)
	}
}

// TestSaveCertPairAtomic CLOUD-07：发布失败不留失配一代。
// 第二文件（私钥）写失败时证书回滚为旧内容；配对校验失败直接拒绝发布。
func TestSaveCertPairAtomic(t *testing.T) {
	root := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}

	domain := "pair.example.com"
	_, dir, certPEM, keyPEM := saveCertContract(t, db, root, domain)
	assertPairOnDisk(t, dir)

	// 发布不配对的一对：内存校验直接拒绝，磁盘保持完整旧一代。

	ca2PEM, ca2KeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	otherCert, _, err := selfcert.IssueFromCA(ca2PEM, ca2KeyPEM, nil, []string{"other.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	m := New(db, root)
	if _, err := m.saveCert(domain, otherCert, keyPEM, certMeta{Source: "test"}); err == nil {
		t.Fatal("不配对的证书对被接受了")
	}
	// 旧代原样保留
	got, err := os.ReadFile(filepath.Join(dir, "fullchain.pem"))
	if err != nil || string(got) != string(certPEM) {
		t.Fatalf("拒绝发布后旧证书被改动: %v", err)
	}
	assertPairOnDisk(t, dir)
}

// TestSaveCertMetaFailureKeepsOldGeneration CLOUD-07：元数据写失败
// （meta.json 被同名目录占位，rename 必然失败）时中止发布，磁盘保留
// 完整旧代（cert/key/meta 三个文件全部原样）。
func TestSaveCertMetaFailureKeepsOldGeneration(t *testing.T) {
	root := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}

	domain := "meta.example.com"
	_, dir, certPEM, keyPEM := saveCertContract(t, db, root, domain)

	// meta.json 占位为目录：发布侧 tmp 写入成功但 rename（文件→目录）
	// 在 Windows/Linux 均必然失败。
	if err := os.Remove(filepath.Join(dir, "meta.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "meta.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	newCert, newKey, err := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{domain})
	if err != nil {
		t.Fatal(err)
	}
	m := New(db, root)
	if _, err := m.saveCert(domain, newCert, newKey, certMeta{Source: "test2"}); err == nil {
		t.Fatal("meta 写失败未被报告")
	}
	got, err := os.ReadFile(filepath.Join(dir, "fullchain.pem"))
	if err != nil || string(got) != string(certPEM) {
		t.Fatalf("旧代证书被覆盖（应为完整旧代）: err=%v", err)
	}
	gotKey, err := os.ReadFile(filepath.Join(dir, "privkey.pem"))
	if err != nil || string(gotKey) != string(keyPEM) {
		t.Fatalf("旧代私钥被覆盖: err=%v", err)
	}
	// tmp 已清理（下次发布不留半截元数据）
	if _, err := os.Stat(filepath.Join(dir, "meta.json.tmp")); !os.IsNotExist(err) {
		t.Fatalf("meta tmp 残留: %v", err)
	}
}

// TestSaveCertConcurrentSameDomain CLOUD-07：同域并发发布（并发签发/
// 续期/导入交错）最终收敛为一整代——配对可解析、无残留 tmp。
func TestSaveCertConcurrentSameDomain(t *testing.T) {
	root := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	domain := "concurrent.example.com"
	m, dir, _, _ := saveCertContract(t, db, root, domain)

	caPEM, caKeyPEM, err := selfcert.BuiltinCA(selfcert.BuiltinFRPCA)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			certPEM, keyPEM, ierr := selfcert.IssueFromCA(caPEM, caKeyPEM, nil, []string{domain})
			if ierr != nil {
				t.Error(ierr)
				return
			}
			if _, serr := m.saveCert(domain, certPEM, keyPEM, certMeta{Source: "test", Domains: []string{domain}}); serr != nil {
				t.Error(serr)
			}
		}(i)
	}
	wg.Wait()

	assertPairOnDisk(t, dir)
	for _, leftover := range []string{"fullchain.pem.tmp", "privkey.pem.tmp", "meta.json.tmp"} {
		if _, serr := os.Stat(filepath.Join(dir, leftover)); !os.IsNotExist(serr) {
			t.Fatalf("并发发布残留临时文件: %s", leftover)
		}
	}
}