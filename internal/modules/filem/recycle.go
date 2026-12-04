package filem

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// recycleIDRe 回收站条目 ID 白名单：<纳秒时间戳>-<原文件名>，不含任何路径分隔符。
var recycleIDRe = regexp.MustCompile(`^[0-9]{1,20}-[^/\\]+$`)

// recycleMetaDir 回收站内的元信息目录，与被删条目同级存放，避免与同名文件冲突。
const recycleMetaDir = ".meta"

type recycleMeta struct {
	Path      string    `json:"path"`
	Name      string    `json:"name"`
	IsDir     bool      `json:"is_dir"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`
	User      string    `json:"user"`
}

// RecycleEntry 回收站列表项；restorable 为 false 表示缺少还原信息（早期删除的条目）。
type RecycleEntry struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	IsDir      bool      `json:"is_dir"`
	Size       int64     `json:"size"`
	DeletedAt  time.Time `json:"deleted_at"`
	Restorable bool      `json:"restorable"`
}

func (m *Module) recycleRoot() (*os.Root, error) {
	dir := filepath.Join(m.dataDir, "recycle")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

func writeRecycleMeta(r *os.Root, id string, meta recycleMeta) error {
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if err := r.Mkdir(recycleMetaDir, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	return r.WriteFile(filepath.Join(recycleMetaDir, id+".json"), raw, 0o600)
}

func readRecycleMeta(r *os.Root, id string) (recycleMeta, error) {
	var meta recycleMeta
	name := filepath.Join(recycleMetaDir, id+".json")
	fi, err := r.Lstat(name)
	if err != nil {
		return meta, err
	}
	if !fi.Mode().IsRegular() {
		return meta, fmt.Errorf("还原信息已损坏")
	}
	raw, err := r.ReadFile(name)
	if err != nil {
		return meta, err
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return meta, err
	}
	if meta.Path == "" {
		return meta, fmt.Errorf("还原信息缺少原路径")
	}
	return meta, nil
}

// recycleName 从条目 ID 还原原始文件名（无元信息时的兜底展示）。
func recycleName(id string) string {
	if i := strings.Index(id, "-"); i >= 0 {
		return id[i+1:]
	}
	return id
}

func recycleTime(id string) time.Time {
	i := strings.Index(id, "-")
	if i <= 0 {
		return time.Time{}
	}
	n, err := strconv.ParseInt(id[:i], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(0, n)
}

func (m *Module) recycleList(c *gin.Context) {
	r, err := m.recycleRoot()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer r.Close()
	f, err := r.Open(".")
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	ents, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	items := make([]RecycleEntry, 0, len(ents))
	for _, e := range ents {
		if e.Name() == recycleMetaDir {
			continue
		}
		fi, err := e.Info()
		if err != nil || (!fi.Mode().IsRegular() && !fi.IsDir()) {
			continue
		}
		item := RecycleEntry{
			ID:        e.Name(),
			Name:      recycleName(e.Name()),
			IsDir:     fi.IsDir(),
			Size:      fi.Size(),
			DeletedAt: recycleTime(e.Name()),
		}
		if meta, merr := readRecycleMeta(r, e.Name()); merr == nil {
			item.Path = meta.Path
			item.Name = meta.Name
			item.IsDir = meta.IsDir
			item.Restorable = true
			if !meta.DeletedAt.IsZero() {
				item.DeletedAt = meta.DeletedAt
			}
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].DeletedAt.After(items[j].DeletedAt) })
	core.OK(c, gin.H{"items": items})
}

// restore 还原到删除前的原路径；目标已存在或原路径已不可写时跳过并逐条返回原因。
func (m *Module) restore(c *gin.Context) {
	var req struct {
		IDs []string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	r, err := m.recycleRoot()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer r.Close()
	restored := make([]string, 0, len(req.IDs))
	failed := make([]gin.H, 0)
	for _, id := range req.IDs {
		if err := m.restoreOne(c.Request.Context(), r, id); err != nil {
			failed = append(failed, gin.H{"id": id, "name": recycleName(id), "error": err.Error()})
			continue
		}
		restored = append(restored, id)
	}
	core.OK(c, gin.H{"restored": restored, "failed": failed})
}

func (m *Module) restoreOne(ctx context.Context, r *os.Root, id string) error {
	if !recycleIDRe.MatchString(id) || filepath.Base(id) != id {
		return fmt.Errorf("回收站条目非法")
	}
	fi, err := r.Lstat(id)
	if err != nil {
		return fmt.Errorf("条目不存在")
	}
	if fi.Mode()&os.ModeSymlink != 0 || (!fi.Mode().IsRegular() && !fi.IsDir()) {
		return fmt.Errorf("不支持链接或特殊文件")
	}
	meta, err := readRecycleMeta(r, id)
	if err != nil {
		return fmt.Errorf("缺少还原信息（早期删除的条目无法还原）")
	}
	if err := m.denied(meta.Path); err != nil {
		return err
	}
	if err := m.destructive(meta.Path); err != nil {
		return err
	}
	resolved, err := m.resolve(meta.Path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(resolved); err == nil {
		return fmt.Errorf("目标已存在：%s", meta.Path)
	}
	if err := m.copyFromRoot(ctx, r, id, meta.Path); err != nil {
		return err
	}
	if err := r.RemoveAll(id); err != nil {
		return err
	}
	_ = r.Remove(filepath.Join(recycleMetaDir, id+".json"))
	return nil
}

// recycleClear 彻底删除回收站条目（不可恢复）。
func (m *Module) recycleClear(c *gin.Context) {
	var req struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !req.All && len(req.IDs) == 0 {
		core.Err(c, 400, "未选择回收站条目")
		return
	}
	r, err := m.recycleRoot()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer r.Close()
	ids := req.IDs
	if req.All {
		f, err := r.Open(".")
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		ents, err := f.ReadDir(-1)
		f.Close()
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		ids = ids[:0]
		for _, e := range ents {
			if e.Name() != recycleMetaDir {
				ids = append(ids, e.Name())
			}
		}
	}
	removed := 0
	var msgs []string
	for _, id := range ids {
		if !recycleIDRe.MatchString(id) || filepath.Base(id) != id {
			msgs = append(msgs, fmt.Sprintf("%s: 条目非法", id))
			continue
		}
		if err := r.RemoveAll(id); err != nil {
			msgs = append(msgs, fmt.Sprintf("%s: %v", recycleName(id), err))
			continue
		}
		_ = r.Remove(filepath.Join(recycleMetaDir, id+".json"))
		removed++
	}
	if len(msgs) > 0 {
		core.Err(c, 500, strings.Join(msgs, "; "))
		return
	}
	core.OK(c, gin.H{"removed": removed})
}
