package filem

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// 私有快照不保留链接；跨敏感边界的链接拒绝，普通文件链接解析后复制。
// 每个条目在读取前检查，任何失败都不发布部分归档。
func (m *Module) snapshot(ctx context.Context, base string, paths []string) (string, error) {
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(m.dataDir, ".archive-*")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(stage)
		}
	}()
	payload := filepath.Join(stage, "payload")
	seen := map[string]bool{}
	var copyEntry func(string, string) error
	copyEntry = func(src, dst string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		resolved, err := m.resolve(src)
		if err != nil {
			return err
		}
		if seen[resolved] {
			return fmt.Errorf("归档含循环目录链接")
		}
		f, err := m.openChecked(src)
		if err != nil {
			return err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		if fi.IsDir() {
			seen[resolved] = true
			defer delete(seen, resolved)
			if err := os.MkdirAll(dst, 0o700); err != nil {
				return err
			}
			entries, err := f.ReadDir(-1)
			if err != nil {
				return err
			}
			for _, e := range entries {
				if err := copyEntry(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
					return err
				}
			}
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		err = copyRegular(out, f)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	for _, p := range paths {
		rel, err := filepath.Rel(base, clean(p))
		if err != nil || !filepath.IsLocal(rel) {
			return "", fmt.Errorf("归档条目必须位于同一父目录内")
		}
		if err := copyEntry(p, filepath.Join(payload, rel)); err != nil {
			return "", err
		}
	}
	ok = true
	return stage, nil
}

// mkdirChecked 只从最近的已存在目录句柄逐级创建；每一级都拒绝链接替换。
func (m *Module) mkdirChecked(p string) error {
	resolved, err := m.resolve(p)
	if err != nil {
		return err
	}
	base := resolved
	var parts []string
	for {
		fi, err := os.Lstat(base)
		if err == nil {
			if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("目标不是普通目录")
			}
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		parts = append(parts, filepath.Base(base))
		base = filepath.Dir(base)
	}
	before, err := os.Stat(base)
	if err != nil {
		return err
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer func() { r.Close() }()
	after, err := r.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		return fmt.Errorf("目录在访问期间发生变化")
	}
	for i := len(parts) - 1; i >= 0; i-- {
		name := parts[i]
		if err := r.Mkdir(name, 0o755); err != nil && !os.IsExist(err) {
			return err
		}
		fi, err := r.Lstat(name)
		if err != nil {
			return err
		}
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("目录在访问期间发生变化")
		}
		next, err := r.OpenRoot(name)
		if err != nil {
			return err
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(fi, opened) {
			next.Close()
			return fmt.Errorf("目录在访问期间发生变化")
		}
		r.Close()
		r = next
	}
	return nil
}
