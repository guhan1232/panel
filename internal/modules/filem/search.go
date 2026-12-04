package filem

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

const (
	searchDefaultLimit = 200
	searchMaxLimit     = 1000
	searchTimeout      = 20 * time.Second
	searchMaxScan      = 2_000_000
	searchWorkers      = 16
)

// searchRoots 全盘搜索的起点：Windows 取所有存在的盘符，其他系统取根目录。
func searchRoots() []string {
	if runtime.GOOS != "windows" {
		return []string{string(filepath.Separator)}
	}
	roots := make([]string, 0, 4)
	for c := 'A'; c <= 'Z'; c++ {
		root := string(c) + `:\`
		if fi, err := os.Stat(root); err == nil && fi.IsDir() {
			roots = append(roots, root)
		}
	}
	return roots
}

// skipTree 虚拟/设备目录：遍历无意义且可能阻塞（/proc 下全是伪文件）。
func skipTree(p string) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	switch filepath.Clean(p) {
	case "/proc", "/sys", "/dev", "/run":
		return true
	}
	return false
}

func matchName(name, q string, glob bool) bool {
	n := strings.ToLower(name)
	if glob {
		ok, err := filepath.Match(q, n)
		return err == nil && ok
	}
	return strings.Contains(n, q)
}

// allowedExceptions 数据目录下放行的 mcservers 子树（与 deniedLexical 的例外保持一致）。
func (m *Module) allowedExceptions() []string {
	var out []string
	for _, pre := range m.deniedPrefixes {
		if pre != m.dataAbs && pre != m.dataReal {
			continue
		}
		out = append(out, filepath.Join(pre, "mcservers"))
	}
	return out
}

// reachable 从 from 遍历能否到达 target：中间目录（不含 target）不能有被拒止的。
func (m *Module) reachable(from, target string) bool {
	if !pathWithin(target, from) {
		return false
	}
	rel, err := filepath.Rel(from, target)
	if err != nil {
		return false
	}
	cur := from
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		if cur == target {
			break
		}
		if m.deniedLexical(cur) != nil {
			return false
		}
	}
	return true
}

// search 按文件名搜索，不读取文件内容。root 缺省时遍历所有磁盘/卷。
// 面板自身敏感目录（数据目录、config.yaml）在遍历时整棵跳过，不返回其中任何条目。
func (m *Module) search(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if q == "" {
		core.Err(c, 400, "请输入搜索关键字")
		return
	}
	limit := searchDefaultLimit
	if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 {
		limit = min(v, searchMaxLimit)
	}
	kind := c.Query("type")
	if kind == "" {
		kind = "file"
	}
	if kind != "file" && kind != "dir" && kind != "all" {
		core.Err(c, 400, "type 仅支持 file / dir / all")
		return
	}

	roots := searchRoots()
	if root := strings.TrimSpace(c.Query("root")); root != "" {
		abs, err := filepath.Abs(clean(root))
		if err != nil {
			core.Err(c, 400, err.Error())
			return
		}
		if err := m.denied(abs); err != nil {
			core.Err(c, 403, err.Error())
			return
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			core.Err(c, 400, "搜索根目录不存在或不是目录")
			return
		}
		roots = []string{abs}
	}
	if len(roots) == 0 {
		core.Err(c, 500, "未找到可搜索的磁盘")
		return
	}
	// 数据目录整棵拒止、mcservers 子树放行：单独补扫放行子树，避免它被父目录连带跳过。
	for _, mc := range m.allowedExceptions() {
		if fi, err := os.Stat(mc); err != nil || !fi.IsDir() {
			continue
		}
		covered := false
		for _, r := range roots {
			if m.reachable(r, mc) {
				covered = true
				break
			}
		}
		if !covered {
			roots = append(roots, mc)
		}
	}

	glob := strings.ContainsAny(q, "*?")
	lq := strings.ToLower(q)
	started := time.Now()
	deadline := started.Add(searchTimeout)
	ctx := c.Request.Context()
	st := &scanState{limit: limit}

	for _, root := range roots {
		if st.stopped(deadline, ctx) {
			break
		}
		m.scanTree(root, lq, glob, kind, deadline, ctx, st)
	}
	sort.Slice(st.items, func(i, j int) bool { return st.items[i].Path < st.items[j].Path })
	core.OK(c, gin.H{
		"query":      q,
		"roots":      roots,
		"items":      st.items,
		"truncated":  st.truncated,
		"scanned":    st.scanned,
		"elapsed_ms": time.Since(started).Milliseconds(),
	})
}

// scanState 跨层共享的扫描状态；命中数、扫描量与截断标记都在锁内更新。
type scanState struct {
	mu        sync.Mutex
	items     []Entry
	scanned   int
	limit     int
	truncated bool
}

// stopped 达到命中上限、扫描上限、超时或请求取消时置位截断标记。
func (st *scanState) stopped(deadline time.Time, ctx context.Context) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.truncated && (len(st.items) >= st.limit || st.scanned >= searchMaxScan ||
		time.Now().After(deadline) || ctx.Err() != nil) {
		st.truncated = true
	}
	return st.truncated
}

func (st *scanState) add(e fs.DirEntry, p string) {
	fi, err := e.Info()
	if err != nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.items) >= st.limit {
		st.truncated = true
		return
	}
	st.items = append(st.items, Entry{
		Name:    e.Name(),
		Path:    p,
		Size:    fi.Size(),
		Mode:    fi.Mode().String(),
		Owner:   ownerOf(fi),
		IsDir:   e.IsDir(),
		Link:    fi.Mode()&os.ModeSymlink != 0,
		ModTime: fi.ModTime(),
	})
}

// scanTree 逐层并行遍历目录（每层固定并发数），不跟随符号链接。
func (m *Module) scanTree(root, lq string, glob bool, kind string, deadline time.Time, ctx context.Context, st *scanState) {
	level := []string{root}
	for len(level) > 0 && !st.stopped(deadline, ctx) {
		var next []string
		var mu sync.Mutex
		var wg sync.WaitGroup
		var idx int64
		for w := 0; w < min(len(level), searchWorkers); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var local []string
				for {
					i := int(atomic.AddInt64(&idx, 1)) - 1
					if i >= len(level) {
						break
					}
					local = m.scanDir(level[i], lq, glob, kind, deadline, ctx, st, local)
				}
				if len(local) > 0 {
					mu.Lock()
					next = append(next, local...)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		level = next
	}
}

// scanDir 扫描单个目录：子目录入队（跳过虚拟目录与面板敏感目录），命中项写入结果。
func (m *Module) scanDir(dir, lq string, glob bool, kind string, deadline time.Time, ctx context.Context, st *scanState, subdirs []string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return subdirs // 无权限或已消失：跳过该目录，不中断整盘搜索
	}
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		st.mu.Lock()
		st.scanned++
		st.mu.Unlock()
		if st.stopped(deadline, ctx) {
			return subdirs
		}
		if e.IsDir() {
			if skipTree(p) || m.deniedLexical(p) != nil {
				continue
			}
			if kind != "file" && matchName(e.Name(), lq, glob) {
				st.add(e, p)
			}
			subdirs = append(subdirs, p)
			continue
		}
		if kind == "dir" || m.deniedLexical(p) != nil || !matchName(e.Name(), lq, glob) {
			continue
		}
		st.add(e, p)
	}
	return subdirs
}
