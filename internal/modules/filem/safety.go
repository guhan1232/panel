package filem

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func pathWithin(p, base string) bool {
	if runtime.GOOS == "windows" {
		p, base = strings.ToLower(p), strings.ToLower(base)
	}
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (m *Module) deniedLexical(p string) error {
	for _, pre := range m.deniedPrefixes {
		if pathWithin(p, pre) {
			if (pre == m.dataAbs || pre == m.dataReal) && pathWithin(p, filepath.Join(pre, "mcservers")) {
				continue
			}
			return fmt.Errorf("该路径属于面板自身数据（配置/数据库/证书），文件管理接口禁止访问")
		}
	}
	return nil
}

// resolve 校验词法路径及每次链接展开后的完整目标；不存在的尾部用于新建文件。
// 不能仅 EvalSymlinks 最终落点：链接链可能先穿过禁止访问的目录再指回外部。
func (m *Module) resolve(p string) (string, error) {
	abs, err := filepath.Abs(clean(p))
	if err != nil {
		return "", err
	}
	for links := 0; links < 40; links++ {
		if err := m.deniedLexical(abs); err != nil {
			return "", err
		}
		volume := filepath.VolumeName(abs)
		cur := volume + string(filepath.Separator)
		parts := strings.Split(strings.TrimPrefix(abs[len(volume):], string(filepath.Separator)), string(filepath.Separator))
		restart := false
		for i, part := range parts {
			cur = filepath.Join(cur, part)
			fi, err := os.Lstat(cur)
			if os.IsNotExist(err) {
				return abs, nil
			}
			if err != nil {
				return "", err
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				continue
			}
			if err := m.deniedLexical(cur); err != nil {
				return "", err
			}
			link, err := os.Readlink(cur)
			if err != nil {
				return "", err
			}
			if !filepath.IsAbs(link) {
				link = filepath.Join(filepath.Dir(cur), link)
			}
			abs = filepath.Join(append([]string{link}, parts[i+1:]...)...)
			restart = true
			break
		}
		if !restart {
			return abs, nil
		}
	}
	return "", fmt.Errorf("符号链接层数过多")
}

// parent 固定已校验的父目录句柄，后续访问相对此句柄，避免父目录被替换成链接。
func (m *Module) parent(p string) (*os.Root, string, error) {
	if err := m.denied(p); err != nil {
		return nil, "", err
	}
	abs, err := filepath.Abs(clean(p))
	if err != nil {
		return nil, "", err
	}
	dir, err := m.resolve(filepath.Dir(abs))
	if err != nil {
		// MC 根目录的父目录本身不可读，但可固定它以操作已授权的 mcservers。
		if filepath.Base(abs) != "mcservers" || (!pathWithin(abs, m.dataAbs) && !pathWithin(abs, m.dataReal)) {
			return nil, "", err
		}
		dir, err = filepath.EvalSymlinks(filepath.Dir(abs))
		if err != nil {
			return nil, "", err
		}
	}
	before, err := os.Stat(dir)
	if err != nil {
		return nil, "", err
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	after, err := r.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		r.Close()
		return nil, "", fmt.Errorf("路径在访问期间发生变化")
	}
	// 重新检查实际父路径，拒绝打开前的链接替换。
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !samePath(resolved, dir) {
		r.Close()
		return nil, "", fmt.Errorf("路径在访问期间发生变化")
	}
	// os.Root 只接受相对路径，根目录需用 . 访问。
	if filepath.Dir(abs) == abs {
		return r, ".", nil
	}
	return r, filepath.Base(abs), nil
}

func samePath(a, b string) bool { return pathWithin(a, b) && pathWithin(b, a) }

// openChecked 在读取任何字节之前将打开的对象与校验对象比对，不按路径二次打开。
func (m *Module) openChecked(p string) (*os.File, error) {
	resolved, err := m.resolve(p)
	if err != nil {
		return nil, err
	}
	r, name, err := m.parent(resolved)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	before, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || (!before.Mode().IsRegular() && !before.IsDir()) {
		return nil, fmt.Errorf("不支持链接替换或特殊文件")
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, fmt.Errorf("路径在访问期间发生变化")
	}
	return f, nil
}

// atomicWrite 所有校验和关闭成功后才原子替换，不跟随目标文件链接。
func (m *Module) atomicWrite(p string, mode os.FileMode, write func(*os.File) error) error {
	r, name, err := m.parent(p)
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := ".upload-" + rand.Text()
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer r.Remove(tmp)
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := m.denied(p); err != nil {
		return err
	}
	return r.Rename(tmp, name)
}

// destructive 拒绝移动/删除保护路径的祖先，否则可把 data 整体移出拒止区。
func (m *Module) destructive(p string) error {
	if err := guard(p); err != nil {
		return err
	}
	resolved, err := m.resolve(p)
	if err != nil {
		return err
	}
	for _, pre := range m.deniedPrefixes {
		if pathWithin(pre, resolved) {
			return fmt.Errorf("拒绝操作面板敏感路径的上级目录")
		}
	}
	return nil
}

func (m *Module) renameChecked(src, dst string) error {
	if err := m.destructive(src); err != nil {
		return err
	}
	if err := m.destructive(dst); err != nil {
		return err
	}
	// os.Root.Rename 的两端相对同一固定目录；跨目录使用共同祖先作为根。
	a, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	b, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	base := filepath.Dir(a)
	for !pathWithin(b, base) {
		next := filepath.Dir(base)
		if next == base {
			return fmt.Errorf("不支持跨卷移动")
		}
		base = next
	}
	// 禁止 rename 过程中跟随任何父链接：先将父目录规范化并要求与输入一致。
	for _, p := range []string{a, b} {
		dir, err := filepath.EvalSymlinks(filepath.Dir(p))
		if err != nil || !samePath(dir, filepath.Dir(p)) {
			return fmt.Errorf("移动路径不能包含父目录链接")
		}
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer r.Close()
	ar, _ := filepath.Rel(base, a)
	br, _ := filepath.Rel(base, b)
	// 以各自父句柄重新校验；共同根约束链接不能逃逸。
	for _, p := range []string{a, b} {
		if err := m.denied(p); err != nil {
			return err
		}
	}
	return r.Rename(ar, br)
}

func copyRegular(dst io.Writer, src *os.File) error {
	fi, err := src.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("只支持普通文件")
	}
	_, err = io.Copy(dst, src)
	return err
}
