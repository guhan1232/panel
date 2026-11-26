package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B12：含符号链接的 tar 包必须被拒绝；越界条目不得写入。
func TestUnTarGzRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	tgz := filepath.Join(dir, "evil.tar.gz")
	// 构造包含指向 /etc 的符号链接条目的 tar.gz
	f, err := os.Create(tgz)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	tw.Close()
	gz.Close()
	f.Close()

	dest := filepath.Join(dir, "out")
	_ = os.MkdirAll(dest, 0o755)
	err = UnTarGz(tgz, dest)
	if err == nil {
		t.Fatal("符号链接条目应被拒绝")
	}
	if !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("错误信息应说明拒绝原因，实际 %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "link")); err == nil {
		t.Fatal("不应创建链接条目")
	}
}

// 越界条目（穿越路径）拒绝。
func TestUnZipRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "evil.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../../../tmp/evil.txt")
	_, _ = w.Write([]byte("boom"))
	zw.Close()
	f.Close()

	dest := filepath.Join(dir, "out")
	_ = os.MkdirAll(dest, 0o755)
	err = UnZip(zp, dest)
	if err != nil {
		// filepath.Clean("/"+name) 已锚定，多数穿越会被锚定到 dest 下；核心断言是 dest 外无文件
		t.Logf("UnZip 返回错误（可接受）: %v", err)
	}
	if _, err := os.Stat("/tmp/evil.txt"); err == nil {
		t.Fatal("越界文件不应存在（测试环境 /tmp/evil.txt 被写出）")
		_ = os.Remove("/tmp/evil.txt")
	}
}

// 正常解压仍可用（回归保护）。
func TestUnTarGzNormal(t *testing.T) {
	dir := t.TempDir()
	tgz := filepath.Join(dir, "ok.tar.gz")
	f, _ := os.Create(tgz)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "hello.txt", Typeflag: tar.TypeReg, Mode: 0o644, Size: 5})
	_, _ = tw.Write([]byte("world"))
	tw.Close()
	gz.Close()
	f.Close()

	dest := filepath.Join(dir, "out")
	_ = os.MkdirAll(dest, 0o755)
	if err := UnTarGz(tgz, dest); err != nil {
		t.Fatalf("正常包不应失败: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
	if err != nil || string(b) != "world" {
		t.Fatalf("解压内容不符: %v %q", err, b)
	}
}
