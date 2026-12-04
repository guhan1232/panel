package filem

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// copy 复制文件/目录到目标目录；重名时自动追加「 (n)」，不覆盖已有内容。
func (m *Module) copy(c *gin.Context) {
	var req struct {
		Paths []string `binding:"required"`
		Dst   string   `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if len(req.Paths) == 0 {
		core.Err(c, 400, "未选择文件")
		return
	}
	dstDir := clean(req.Dst)
	if err := m.denied(dstDir); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	df, err := m.openChecked(dstDir)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	info, err := df.Stat()
	df.Close()
	if err != nil || !info.IsDir() {
		core.Err(c, 400, "目标不是目录")
		return
	}
	type copied struct {
		Src string `json:"src"`
		Dst string `json:"dst"`
	}
	items := make([]copied, 0, len(req.Paths))
	for _, src := range req.Paths {
		if err := guard(src); err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		if err := m.denied(src); err != nil {
			core.Err(c, 403, err.Error())
			return
		}
		if err := m.destructive(src); err != nil {
			core.Err(c, 403, err.Error())
			return
		}
		s := clean(src)
		target := uniquePath(dstDir, filepath.Base(s))
		if pathWithin(target, s) {
			core.Err(c, 400, "不能复制到自身子目录")
			return
		}
		if err := m.copyEntry(c.Request.Context(), s, target); err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		items = append(items, copied{Src: s, Dst: target})
	}
	core.OK(c, gin.H{"items": items})
}

// copyEntry 逐层校验后复制；链接与特殊文件一律拒绝，避免把敏感目标带出。
func (m *Module) copyEntry(ctx context.Context, src, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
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
	if !fi.IsDir() {
		return m.atomicWrite(dst, fi.Mode().Perm(), func(out *os.File) error { return copyRegular(out, f) })
	}
	if err := m.mkdirChecked(dst); err != nil {
		return err
	}
	ents, err := f.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if err := m.copyEntry(ctx, filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// copyFromRoot 从模块自有的固定根句柄复制到已校验的目标路径（回收站还原用）。
func (m *Module) copyFromRoot(ctx context.Context, r *os.Root, name, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := r.Lstat(name)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || (!fi.Mode().IsRegular() && !fi.IsDir()) {
		return fmt.Errorf("不支持链接或特殊文件")
	}
	if !fi.IsDir() {
		f, err := r.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		return m.atomicWrite(dst, fi.Mode().Perm(), func(out *os.File) error { return copyRegular(out, f) })
	}
	if err := m.mkdirChecked(dst); err != nil {
		return err
	}
	sub, err := r.OpenRoot(name)
	if err != nil {
		return err
	}
	defer sub.Close()
	dir, err := sub.Open(".")
	if err != nil {
		return err
	}
	ents, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return err
	}
	for _, e := range ents {
		if err := m.copyFromRoot(ctx, sub, e.Name(), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// uniquePath 目标已存在时在扩展名前追加「 (n)」，避免覆盖。
func uniquePath(dir, base string) string {
	target := filepath.Join(dir, base)
	if _, err := os.Lstat(target); err != nil {
		return target
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if base == ext { // 形如 ".bashrc"：整体作为主名
		stem, ext = base, ""
	}
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(dir, stem+" ("+strconv.Itoa(i)+")"+ext)
		if _, err := os.Lstat(candidate); err != nil {
			return candidate
		}
	}
	return filepath.Join(dir, stem+" (copy)"+ext)
}
