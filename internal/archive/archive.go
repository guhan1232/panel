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

// tarStats 打包流式统计（DATA-17）：与通用解包器限制对齐——备份创建时即拒绝
// 产出恢复入口无法接纳的规模（4GiB/100000 条目），而非备份成功后恢复才失败。
type tarStats struct {
	files int64
	bytes int64
}

func (s *tarStats) overLimit() error {
	if s.files > maxExtractFiles {
		return fmt.Errorf("归档条目数 %d 超过恢复上限 %d，备份拒绝产出不可恢复的包", s.files, maxExtractFiles)
	}
	if s.bytes > maxExtractSize {
		return fmt.Errorf("归档总大小超过上限（%d GB），与解压安全边界不一致，备份拒绝产出", maxExtractSize>>30)
	}
	return nil
}

// TarGzAt 以 base 为公共父目录，将多个绝对路径打包为 out，条目名为相对 base 的路径。
func TarGzAt(ctx context.Context, base string, paths []string, out string) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	// DATA-16：写侧 Close 错误必须传播——gzip trailer（CRC/大小）与 tar 结束块
	// 都在 Close 时写出，磁盘满/写失败不报错会产出无法校验的损坏包。
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	stats := &tarStats{}
	for _, p := range paths {
		if err := addTarEntry(ctx, tw, base, p, stats); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return fmt.Errorf("关闭 tar 写入器失败: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("关闭 gzip 写入器失败: %w", err)
	}
	return f.Sync()
}

func addTarEntry(ctx context.Context, tw *tar.Writer, base, path string, stats *tarStats) error {
	return filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// DATA-17：打包预检——条目/字节累计，超恢复边界立即中止
		//（备份创建即拒绝，而非恢复时才发现不可接纳）。
		stats.files++
		if info.Mode().IsRegular() {
			stats.bytes += info.Size()
		}
		if err := stats.overLimit(); err != nil {
			return err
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
		// N5：符号链接记录真实目标，保证含软链的目录（如实例数据）可完整回包并安全还原
		if info.Mode()&os.ModeSymlink != 0 {
			link, lerr := os.Readlink(p)
			if lerr != nil {
				return lerr
			}
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = filepath.ToSlash(link)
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
	// DATA-16：写侧 Close 错误必须传播（zip 中央目录在 Close 时写出）。
	zw := zip.NewWriter(f)
	for _, p := range paths {
		if err := addZipEntry(ctx, zw, base, p); err != nil {
			_ = zw.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("关闭 zip 写入器失败: %w", err)
	}
	return f.Sync()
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

// noFollowParent 验证路径父目录链不含符号链接（SEC-07 问题一：词法前缀检查后
// OpenFile/MkdirAll 仍会跟随 dest 内预置的软链写穿根外；逐段 Lstat 校验真实路径）。
func noFollowParent(dest, target string) error {
	rel, err := filepath.Rel(dest, target)
	if err != nil {
		return err
	}
	cur := dest
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "" || part == "." || part == ".." {
			continue
		}
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil // 剩余部分尚不存在，MkdirAll/OpenFile 将新建真实目录
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("路径 %s 是符号链接，拒绝写入（SEC-07）", cur)
		}
	}
	return nil
}

// UnTarGz 解压 tar.gz 到 dest 目录（拒绝符号链接/硬链接条目；总量与条目数受限）。
func UnTarGz(src, dest string) error {
	return extractTarGz(src, dest, linkPolicyReject)
}

// UnTarGzSafeLinks 解压 tar.gz 到 dest：与 UnTarGz 相同的边界校验（总量/条目数/路径复核），
// 但对链接条目做安全还原（N5）——符号链接仅当目标为相对路径且解析后仍落在 dest 内时重建，
// 否则跳过；硬链接仅当指向包内已解出的普通文件时按复制还原，否则跳过。
// 用于备份恢复：含软链的实例目录不再必然解包失败。
func UnTarGzSafeLinks(src, dest string) error {
	return extractTarGz(src, dest, linkPolicySafe)
}

type linkPolicy int

const (
	linkPolicyReject linkPolicy = iota
	linkPolicySafe
)

func extractTarGz(src, dest string, policy linkPolicy) error {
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
		target, err := safeTarget(dest, hdr.Name)
		if err != nil {
			return err
		}
		// SEC-07 问题一：父目录链 no-follow 校验——OpenFile/MkdirAll 仍会跟随
		// dest 内预置的软链写穿根外，词法前缀检查不等于真实解析在根内。
		if err := noFollowParent(dest, target); err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			if policy == linkPolicyReject {
				return fmt.Errorf("压缩包含符号链接/硬链接条目 %q，拒绝解压", hdr.Name)
			}
			if err := restoreLinkEntry(dest, target, hdr, &total); err != nil {
				return err
			}
			continue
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
	// DATA-16：tar 结束块不代表 gzip 流结束——继续读 gzip 直至其 EOF，触发
	// Reader 内部的 CRC/大小校验；截断/损坏包（尾部缺失）不再静默成功。
	if _, cerr := io.Copy(io.Discard, gz); cerr != nil {
		return fmt.Errorf("gzip 流校验失败（包可能被截断或损坏）: %w", cerr)
	}
	return nil
}

// restoreLinkEntry 安全还原单个链接条目（仅 linkPolicySafe 路径调用）。
// SEC-07 问题二：硬链接按复制还原的字节也计入总量预算（total 共享累计）。
func restoreLinkEntry(dest, target string, hdr *tar.Header, total *int64) error {
	if hdr.Typeflag == tar.TypeSymlink {
		link := hdr.Linkname
		if link == "" || filepath.IsAbs(link) || strings.HasPrefix(link, "\\") || filepath.VolumeName(link) != "" {
			return nil // 绝对/空目标：跳过，不跟随
		}
		resolved := filepath.Clean(filepath.Join(filepath.Dir(target), link))
		absDest, err := filepath.Abs(dest)
		if err != nil {
			return err
		}
		absResolved, err := filepath.Abs(resolved)
		if err != nil {
			return err
		}
		if absResolved != absDest && !strings.HasPrefix(absResolved, absDest+string(filepath.Separator)) {
			return nil // 解析后越界：跳过
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		_ = os.Remove(target)
		_ = os.Symlink(filepath.ToSlash(link), target) // 平台不支持或权限不足时跳过
		return nil
	}
	// 硬链接：目标必须在包内且已解出为普通文件，按复制还原
	linkTarget, err := safeTarget(dest, hdr.Linkname)
	if err != nil {
		return nil // 目标名越界：跳过
	}
	fi, err := os.Lstat(linkTarget)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	in, err := os.Open(linkTarget)
	if err != nil {
		return nil
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, fi.Mode().Perm()|0o600)
	if err != nil {
		return nil
	}
	defer out.Close()
	n, err := io.Copy(out, in)
	*total += n // SEC-07 问题二：硬链接复制字节共享总量预算
	if *total > maxExtractSize {
		return fmt.Errorf("解压总大小超过上限（%d GB），疑似压缩炸弹", maxExtractSize>>30)
	}
	return err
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
