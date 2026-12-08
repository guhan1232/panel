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
		sfi, sferr := os.Lstat(s)
		if sferr != nil {
			core.Err(c, 400, "源不存在: "+sferr.Error())
			return
		}
		target := uniquePath(dstDir, filepath.Base(s), sfi.IsDir())
		// 词法检查（去重后 target）：复制到自身子目录/自身 → 拒绝并清理预占壳
		if pathWithin(target, s) {
			_ = os.Remove(target)
			core.Err(c, 400, "不能复制到自身子目录")
			return
		}
		// DATA-08：真实目录身份防环——词法路径检查会被别名目标/祖先链接绕过
		//（复制结果自我嵌套无限增长），解析实际预占 target 与源的全部软链后再判；
		// target 恰好是源自身已被上方词法检查拒绝，这里只拦「真实身份在源内部
		// 且不是源本身」的别名/链接嵌套。检查不通过时清理预占壳。
		if realTarget, err := filepath.EvalSymlinks(target); err == nil {
			if realSrc, serr := filepath.EvalSymlinks(s); serr == nil {
				if !samePath(realTarget, realSrc) && pathWithin(realTarget, realSrc) {
					_ = os.Remove(target)
					core.Err(c, 400, "目标路径（含软链解析后）位于源目录内部，不能复制到自身子目录")
					return
				}
			}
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
		child := filepath.Join(src, e.Name())
		// DATA-08：与注释语义一致——子目录中的符号链接显式拒绝复制（此前
		// openChecked 会解析合法链接并复制其目标，把敏感目标带出）。
		if fi, lerr := os.Lstat(child); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("包含符号链接 %s，拒绝复制（可先移出链接后再复制）", e.Name())
		}
		if err := m.copyEntry(ctx, child, filepath.Join(dst, e.Name())); err != nil {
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
// DATA-08：选出后立即排他预占（目录用 Mkdir、文件用 O_EXCL 空文件），防并发
// 任务的「选择-写入」竞态互相覆盖用户文件；目录复制后经 mkdirChecked 使用
// 已存在的空目录，文件复制以临时文件+rename 覆盖自己预占的空壳。
func uniquePath(dir, base string, isDir bool) string {
	target := filepath.Join(dir, base)
	if reserveExclusive(target, isDir) {
		return target
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if base == ext { // 形如 ".bashrc"：整体作为主名
		stem, ext = base, ""
	}
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(dir, stem+" ("+strconv.Itoa(i)+")"+ext)
		if reserveExclusive(candidate, isDir) {
			return candidate
		}
	}
	return filepath.Join(dir, stem+" (copy)"+ext)
}

// reserveExclusive 排他预占路径（目录 Mkdir / 文件 O_EXCL；成功 true，已存在或失败 false）。
func reserveExclusive(path string, isDir bool) bool {
	if isDir {
		return os.Mkdir(path, 0o755) == nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
