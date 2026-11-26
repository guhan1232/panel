// Package archive 压缩/解压工具：tar.gz 与 zip（含防路径穿越）。
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// TarGz 将 src 目录或文件打包为 out（.tar.gz）。
func TarGz(ctx context.Context, src, out string) error {
	return TarGzAt(ctx, filepath.Dir(src), []string{src}, out)
}

// TarGzAt 以 base 为公共父目录，将多个绝对路径打包为 out，条目名为相对 base 的路径。
func TarGzAt(ctx context.Context, base string, paths []string, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	for _, p := range paths {
		if err := addTarEntry(ctx, tw, base, p); err != nil {
			return err
		}
	}
	return nil
}

func addTarEntry(ctx context.Context, tw *tar.Writer, base, path string) error {
	return filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(tw, in)
		return err
	})
}

// Zip 将 src 目录或文件打包为 out（.zip）。
func Zip(ctx context.Context, src, out string) error {
	return ZipAt(ctx, filepath.Dir(src), []string{src}, out)
}

// ZipAt 以 base 为公共父目录，将多个绝对路径打包为 out。
func ZipAt(ctx context.Context, base string, paths []string, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()

	for _, p := range paths {
		if err := addZipEntry(ctx, zw, base, p); err != nil {
			return err
		}
	}
	return nil
}

func addZipEntry(ctx context.Context, zw *zip.Writer, base, path string) error {
	return filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
}

// 解压安全边界（B12）：总大小与条目数上限防压缩炸弹；符号链接/硬链接条目
// 一律拒绝（链接可指向目标目录之外，后续写入会跟随链接越界）；每个文件
// 写入前复核解析后的绝对路径仍在目标目录内。
const (
	maxExtractSize  = int64(4) << 30 // 解压总大小上限 4GB
	maxExtractFiles = 100000         // 条目数上限
)

// safeTarget 计算条目落点并复核：解析后的绝对路径必须仍在 dest 目录内。
func safeTarget(dest, name string) (string, error) {
	target := filepath.Join(dest, filepath.Clean("/"+name))
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if absTarget != absDest && !strings.HasPrefix(absTarget, absDest+string(filepath.Separator)) {
		return "", fmt.Errorf("条目 %q 解析后越界，拒绝解压", name)
	}
	return absTarget, nil
}

// UnTarGz 解压 tar.gz 到 dest 目录（拒绝符号链接/硬链接条目；总量与条目数受限）。
func UnTarGz(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	var entries int
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		entries++
		if entries > maxExtractFiles {
			return fmt.Errorf("条目数超过上限 %d，疑似压缩炸弹", maxExtractFiles)
		}
		// 拒绝链接条目：链接目标未校验，可指向 dest 之外形成穿越
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("压缩包含符号链接/硬链接条目 %q，拒绝解压", hdr.Name)
		}
		target, err := safeTarget(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)&0o777|0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			// 累计大小限制：剩余额度由 LimitReader 兜底（hdr.Size 可能被谎报）
			lr := io.LimitReader(tr, maxExtractSize-total+1)
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(out, lr)
			out.Close()
			if copyErr != nil {
				return copyErr
			}
			total += n
			if total > maxExtractSize {
				return fmt.Errorf("解压总大小超过上限（%d GB），疑似压缩炸弹", maxExtractSize>>30)
			}
		}
	}
	return nil
}

// UnZip 解压 zip 到 dest 目录（总量与条目数受限；写前复核路径边界）。
func UnZip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	if len(r.File) > maxExtractFiles {
		return fmt.Errorf("条目数超过上限 %d，疑似压缩炸弹", maxExtractFiles)
	}
	var total int64
	for _, f := range r.File {
		target, err := safeTarget(dest, f.Name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		lr := io.LimitReader(in, maxExtractSize-total+1)
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			in.Close()
			return err
		}
		n, copyErr := io.Copy(out, lr)
		in.Close()
		out.Close()
		if copyErr != nil {
			return copyErr
		}
		total += n
		if total > maxExtractSize {
			return fmt.Errorf("解压总大小超过上限（%d GB），疑似压缩炸弹", maxExtractSize>>30)
		}
	}
	return nil
}
