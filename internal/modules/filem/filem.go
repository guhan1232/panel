// Package filem 文件管理模块：浏览、上传下载、编辑、压缩解压、回收站删除。
package filem

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/archive"
	"cnb.cool/hanyuxin/panel/internal/core"
)

const maxReadSize = 2 << 20 // 2MB

type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	Owner   string    `json:"owner"`
	IsDir   bool      `json:"is_dir"`
	Link    bool      `json:"link"`
	ModTime time.Time `json:"mtime"`
}

type Module struct {
	dataDir string
	// dataAbs 数据目录绝对路径（denied 前缀之一，mcservers 例外判定基准）。
	dataAbs  string
	dataReal string
	uploadMu sync.Mutex
	// deniedPrefixes 面板自身敏感路径（数据目录、config.yaml 等，绝对路径）。
	// 任何角色（含 admin/operator）都不可经文件接口读写，防止绕过备份权限
	// 直接取走 panel.db（明文令牌）与 config.yaml（安全入口、加密密钥）。
	deniedPrefixes []string
}

// New 创建文件模块。extraDenied 为额外拒止路径（如 config.yaml），内部自动转为绝对路径。
func New(dataDir string, extraDenied ...string) *Module {
	m := &Module{dataDir: dataDir}
	if abs, err := filepath.Abs(dataDir); err == nil {
		m.dataAbs = abs
		m.deniedPrefixes = append(m.deniedPrefixes, abs)
	}
	for _, p := range extraDenied {
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			m.deniedPrefixes = append(m.deniedPrefixes, abs)
		}
	}
	// 同时拒止配置路径的真实位置（如 data 本身是目录链接）。
	for _, p := range append([]string(nil), m.deniedPrefixes...) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			m.deniedPrefixes = append(m.deniedPrefixes, real)
			if p == m.dataAbs {
				m.dataReal = real
			}
		}
	}
	return m
}

// denied 检查用户提供的路径是否落在面板自身敏感路径内（按解析后的绝对路径前缀判断）。
// 例外：数据目录下的 mcservers/ 子树（MC 实例目录）允许管理——查日志、调 server.properties
// 是常规运维需求，且不含面板凭据（数据库/密钥/入口文件都在数据目录其他位置）。
// 注意仅用于用户输入的路径；模块内部路径（chunks、recycle）不受影响。
func (m *Module) denied(p string) error {
	_, err := m.resolve(p)
	return err
}

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/files")
	g.GET("/list", m.list)
	g.GET("/tree", m.tree)
	g.GET("/search", m.search)
	g.GET("/recycle", m.recycleList)
	g.POST("/restore", m.restore)
	g.POST("/recycle-clear", m.recycleClear)
	g.POST("/copy", m.copy)
	g.POST("/mkdir", m.mkdir)
	g.POST("/rename", m.rename)
	g.POST("/move", m.move)
	g.POST("/delete", m.delete)
	g.POST("/save", m.save)
	g.GET("/read", m.read)
	g.GET("/download", m.download)
	g.POST("/upload", m.upload)
	g.POST("/upload-chunk", m.uploadChunk)
	g.POST("/upload-finish", m.uploadFinish)
	g.POST("/chmod", m.chmod)
	g.POST("/compress", m.compress)
	g.POST("/decompress", m.decompress)
}

func clean(p string) string {
	if p == "" {
		return string(filepath.Separator)
	}
	return filepath.Clean(p)
}

// guard 拒绝根目录与空路径的删除/改名类操作。
func guard(p string) error {
	p = clean(p)
	if abs, err := filepath.Abs(p); err != nil || filepath.Dir(abs) == abs {
		return fmt.Errorf("拒绝操作根目录")
	}
	return nil
}

func (m *Module) list(c *gin.Context) {
	dir := clean(c.Query("path"))
	// 相对路径按面板工作目录解析为绝对路径（MC 实例页深链传 data/mcservers/<name>），
	// 响应统一回绝对路径，前端面包屑与后续操作不再二次解析
	if abs, aerr := filepath.Abs(dir); aerr == nil {
		dir = abs
	}
	if err := m.denied(dir); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	df, err := m.openChecked(dir)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer df.Close()
	info, err := df.Stat()
	if err != nil {
		core.Err(c, 404, "路径不存在: "+err.Error())
		return
	}
	if !info.IsDir() {
		core.Err(c, 400, "不是目录")
		return
	}
	ents, err := df.ReadDir(-1)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	items := make([]Entry, 0, len(ents))
	for _, e := range ents {
		if m.denied(filepath.Join(dir, e.Name())) != nil {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, Entry{
			Name:    e.Name(),
			Path:    filepath.Join(dir, e.Name()),
			Size:    fi.Size(),
			Mode:    fi.Mode().String(),
			Owner:   ownerOf(fi),
			IsDir:   e.IsDir(),
			Link:    fi.Mode()&os.ModeSymlink != 0,
			ModTime: fi.ModTime(),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	core.OK(c, gin.H{"path": dir, "items": items})
}

// TreeNode 目录树节点；has_children 供前端决定是否显示展开箭头。
type TreeNode struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	HasChildren bool   `json:"has_children"`
}

// tree 只返回子目录，用于左侧目录树懒加载（不统计文件，避免大目录卡顿）。
func (m *Module) tree(c *gin.Context) {
	dir := clean(c.Query("path"))
	if abs, aerr := filepath.Abs(dir); aerr == nil {
		dir = abs
	}
	if err := m.denied(dir); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	df, err := m.openChecked(dir)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer df.Close()
	info, err := df.Stat()
	if err != nil {
		core.Err(c, 404, "路径不存在: "+err.Error())
		return
	}
	if !info.IsDir() {
		core.Err(c, 400, "不是目录")
		return
	}
	ents, err := df.ReadDir(-1)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	nodes := make([]TreeNode, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		child := filepath.Join(dir, e.Name())
		if m.denied(child) != nil {
			continue
		}
		nodes = append(nodes, TreeNode{Name: e.Name(), Path: child, HasChildren: m.hasSubDir(child)})
	}
	sort.Slice(nodes, func(i, j int) bool {
		return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name)
	})
	core.OK(c, gin.H{"path": dir, "dirs": nodes})
}

// hasSubDir 尽力判断目录下是否还有子目录；读不到时按无子目录处理。
func (m *Module) hasSubDir(dir string) bool {
	df, err := m.openChecked(dir)
	if err != nil {
		return false
	}
	defer df.Close()
	ents, err := df.ReadDir(-1)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.IsDir() && m.denied(filepath.Join(dir, e.Name())) == nil {
			return true
		}
	}
	return false
}

func (m *Module) mkdir(c *gin.Context) {
	var req struct {
		Path string `binding:"required"`
		Name string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	target := filepath.Join(clean(req.Path), req.Name)
	if err := m.denied(target); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	if err := m.mkdirChecked(target); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) rename(c *gin.Context) {
	var req struct {
		Path string `binding:"required"`
		Name string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if err := guard(req.Path); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	target := filepath.Join(filepath.Dir(clean(req.Path)), req.Name)
	if err := m.denied(target); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	if req.Name != filepath.Base(req.Name) || req.Name == "." || req.Name == ".." || strings.ContainsAny(req.Name, `/\\`) {
		core.Err(c, 400, "名称不能包含路径")
		return
	}
	if err := m.destructive(req.Path); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	if err := m.renameChecked(clean(req.Path), target); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) move(c *gin.Context) {
	var req struct {
		Src string `binding:"required"`
		Dst string `binding:"required"` // 目标目录
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if err := guard(req.Src); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	dst := filepath.Join(clean(req.Dst), filepath.Base(clean(req.Src)))
	if err := m.denied(req.Src); err != nil || m.denied(dst) != nil {
		core.Err(c, 403, "源或目标属于面板自身数据，文件管理接口禁止访问")
		return
	}
	if err := m.renameChecked(clean(req.Src), dst); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

// delete 移入面板回收站；跨磁盘无法移动时直接删除并提示。
func (m *Module) delete(c *gin.Context) {
	var req struct {
		Paths []string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	root, err := m.recycleRoot()
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer root.Close()
	recycle := filepath.Join(m.dataDir, "recycle")
	var msgs []string
	for i, p := range req.Paths {
		if err := guard(p); err != nil {
			msgs = append(msgs, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		if err := m.destructive(p); err != nil {
			msgs = append(msgs, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		p = clean(p)
		var size int64
		var isDir bool
		if fi, serr := os.Lstat(p); serr == nil {
			size, isDir = fi.Size(), fi.IsDir()
		}
		name := fmt.Sprintf("%d-%s", time.Now().UnixNano()+int64(i), filepath.Base(p))
		if err := os.Rename(p, filepath.Join(recycle, name)); err != nil {
			// DATA-03：回收失败绝不退化为永久删除——无论跨盘还是其他错误，一律保留
			// 原文件并明确提示；跨盘回收需要复制暂存+完整性验证后再删源，未实现前
			// 保留源数据是唯一安全行为，用户可改为「移动到同盘路径」或手动处理。
			msgs = append(msgs, fmt.Sprintf("%s: 无法移入回收站（%v），原文件已保留", p, err))
			continue
		}
		_ = writeRecycleMeta(root, name, recycleMeta{
			Path:      p,
			Name:      filepath.Base(p),
			IsDir:     isDir,
			Size:      size,
			DeletedAt: time.Now(),
			User:      c.GetString("user"),
		})
	}
	if len(msgs) > 0 {
		core.Err(c, 500, strings.Join(msgs, "; "))
		return
	}
	core.OK(c, nil)
}

func (m *Module) read(c *gin.Context) {
	p := clean(c.Query("path"))
	if err := m.denied(p); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	f, err := m.openChecked(p)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	if fi.IsDir() {
		core.Err(c, 400, "不能读取目录")
		return
	}
	if fi.Size() > maxReadSize {
		core.Err(c, 400, "文件超过 2MB，请在终端中编辑")
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxReadSize+1))
	if len(data) > maxReadSize {
		core.Err(c, 400, "文件超过 2MB，请在终端中编辑")
		return
	}
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"content": string(data)})
}

func (m *Module) save(c *gin.Context) {
	var req struct {
		Path    string `binding:"required"`
		Content string
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if err := guard(req.Path); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.denied(req.Path); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	if err := m.atomicWrite(req.Path, 0o644, func(f *os.File) error {
		_, err := io.WriteString(f, req.Content)
		return err
	}); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) download(c *gin.Context) {
	p := clean(c.Query("path"))
	if err := m.denied(p); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	f, err := m.openChecked(p)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	if fi.IsDir() {
		core.Err(c, 400, "请先压缩目录后再下载")
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(p)}))
	http.ServeContent(c.Writer, c.Request, filepath.Base(p), fi.ModTime(), f)
}

func (m *Module) upload(c *gin.Context) {
	dir := clean(c.PostForm("path"))
	fh, err := c.FormFile("file")
	if err != nil {
		core.BindErr(c, err)
		return
	}
	target := filepath.Join(dir, filepath.Base(fh.Filename))
	if err := m.denied(target); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	in, err := fh.Open()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	defer in.Close()
	if err := m.atomicWrite(target, 0o644, func(f *os.File) error {
		n, err := io.Copy(f, in)
		if err == nil && n != fh.Size {
			return fmt.Errorf("上传长度不符")
		}
		return err
	}); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"path": target})
}

func (m *Module) chmod(c *gin.Context) {
	var req struct {
		Path string `binding:"required"`
		Mode string `binding:"required"` // 八进制，如 0644
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	mode, err := strconv.ParseUint(strings.TrimPrefix(req.Mode, "0"), 8, 32)
	if err != nil {
		core.Err(c, 400, "权限格式错误（应为八进制，如 0644）")
		return
	}
	if err := m.denied(req.Path); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	f, err := m.openChecked(req.Path)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer f.Close()
	if err := f.Chmod(os.FileMode(mode)); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) compress(c *gin.Context) {
	var req struct {
		Paths  []string `binding:"required"`
		Format string   `binding:"required,oneof=zip targz"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if len(req.Paths) == 0 {
		core.Err(c, 400, "未选择文件")
		return
	}
	for _, src := range req.Paths {
		if err := m.denied(src); err != nil {
			core.Err(c, 403, err.Error())
			return
		}
	}
	first := clean(req.Paths[0])
	base := filepath.Dir(first)
	name := strings.TrimSuffix(filepath.Base(first), filepath.Ext(first))
	if name == "" || name == "." {
		name = "archive"
	}
	ext := ".tar.gz"
	if req.Format == "zip" {
		ext = ".zip"
	}
	out := filepath.Join(base, name+ext)
	if err := m.denied(out); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	// 逐项校验并复制到私有快照；归档器不会再次打开可被替换的用户路径。
	stage, err := m.snapshot(c.Request.Context(), base, req.Paths)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer os.RemoveAll(stage)
	packed := filepath.Join(stage, "result"+ext)
	payload := filepath.Join(stage, "payload")
	var paths []string
	for _, p := range req.Paths {
		rel, _ := filepath.Rel(base, clean(p))
		paths = append(paths, filepath.Join(payload, rel))
	}
	if req.Format == "zip" {
		err = archive.ZipAt(c.Request.Context(), payload, paths, packed)
	} else {
		err = archive.TarGzAt(c.Request.Context(), payload, paths, packed)
	}
	if err == nil {
		var f *os.File
		f, err = os.Open(packed)
		if err == nil {
			err = m.atomicWrite(out, 0o600, func(dst *os.File) error { return copyRegular(dst, f) })
			f.Close()
		}
	}
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"path": out})
}

func (m *Module) decompress(c *gin.Context) {
	var req struct {
		Path string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	p := clean(req.Path)
	if err := m.denied(p); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	lower := strings.ToLower(p)
	var dest string
	unpack := archive.UnTarGz
	switch {
	case strings.HasSuffix(lower, ".zip"):
		dest = p[:len(p)-4]
		unpack = archive.UnZip
	case strings.HasSuffix(lower, ".tar.gz"):
		dest = p[:len(p)-7]
	case strings.HasSuffix(lower, ".tgz"):
		dest = p[:len(p)-4]
	default:
		core.Err(c, 400, "仅支持 .zip / .tar.gz / .tgz")
		return
	}
	if err := m.denied(dest); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	// 先在私有目录解包，再逐项检查实际输出对象，不允许现有目录链接越界。
	f, err := m.openChecked(p)
	if err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	defer f.Close()
	if err := os.MkdirAll(m.dataDir, 0o700); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	stage, err := os.MkdirTemp(m.dataDir, ".extract-*")
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer os.RemoveAll(stage)
	input := filepath.Join(stage, "input")
	out, err := os.Create(input)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	err = copyRegular(out, f)
	closeErr := out.Close()
	if err == nil {
		err = closeErr
	}
	payload := filepath.Join(stage, "payload")
	if err == nil {
		err = os.Mkdir(payload, 0o700)
	}
	if err == nil {
		err = unpack(input, payload)
	}
	var entries []string
	if err == nil {
		err = filepath.Walk(payload, func(src string, fi os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(payload, src)
			if err != nil {
				return err
			}
			if err := m.denied(filepath.Join(dest, rel)); err != nil {
				return err
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("拒绝解压链接")
			}
			entries = append(entries, src)
			return nil
		})
	}
	if err == nil {
		for _, src := range entries {
			rel, _ := filepath.Rel(payload, src)
			target := filepath.Join(dest, rel)
			fi, statErr := os.Stat(src)
			if statErr != nil {
				err = statErr
				break
			}
			if fi.IsDir() {
				err = m.mkdirChecked(target)
			} else {
				var in *os.File
				in, err = os.Open(src)
				if err == nil {
					err = m.atomicWrite(target, 0o600, func(dst *os.File) error { return copyRegular(dst, in) })
					in.Close()
				}
			}
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"path": dest})
}

// chunksDir 分片临时目录。
func (m *Module) chunksDir() string {
	dir := filepath.Join(m.dataDir, "chunks")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

type chunkMeta struct {
	Path   string `json:"path"`
	User   string `json:"user"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// 分片长度必须可验证；可选 sha256 查询参数用于与客户端摘要核对。
// 服务端始终保存长度/摘要清单，合并时再次逐片核对，兼容旧客户端。
// DATA-07：分片接收不再占全局锁——每会话独立目录（chunks/<uploadID>）且分片
// 文件互不冲突，慢上传与正常上传可并行；全局锁仅用于目录枚举快照与会话互斥。
func (m *Module) uploadChunk(c *gin.Context) {
	uploadID := c.Query("upload_id")
	idx, idxErr := strconv.Atoi(c.Query("index"))
	if !uploadIDRe.MatchString(uploadID) || idxErr != nil || idx < 0 || idx >= 4096 || c.Query("path") == "" {
		core.Err(c, 400, "分片参数非法")
		return
	}
	target, err := filepath.Abs(clean(c.Query("path")))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.denied(target); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	expected := c.Request.ContentLength
	if v := c.Query("size"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || (expected >= 0 && expected != n) {
			core.Err(c, 400, "分片长度参数不符")
			return
		}
		expected = n
	}
	if expected < 0 || expected > 64<<20 {
		core.Err(c, 400, "须提供分片长度且不得超过 64MB")
		return
	}
	wantHash := strings.ToLower(c.Query("sha256"))
	if wantHash != "" && !validDigest(wantHash) {
		core.Err(c, 400, "sha256 参数非法")
		return
	}
	cdir := filepath.Join(m.chunksDir(), uploadID)
	if err := os.MkdirAll(cdir, 0o700); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	out, err := os.CreateTemp(cdir, ".part-*")
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer func() { out.Close(); os.Remove(out.Name()) }()
	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(c.Request.Body, expected+1))
	if err != nil || written != expected {
		core.Err(c, 400, "分片长度不符或读取失败，未接收该分片")
		return
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if wantHash != "" && wantHash != digest {
		core.Err(c, 400, "分片摘要不符")
		return
	}
	if err := out.Close(); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	part := filepath.Join(cdir, fmt.Sprintf("%06d.part", idx))
	meta, _ := json.Marshal(chunkMeta{Path: target, User: c.GetString("user"), Size: written, SHA256: digest})
	if err := os.WriteFile(part+".json", meta, 0o600); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := os.Rename(out.Name(), part); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"index": idx, "bytes": written, "sha256": digest})
}

func validDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size
}

// uploadFinish 合并分片到目标文件（按 index 数字序），并清理临时目录。
// 先校验全部分片齐全，再合并到同目录临时文件，成功后 rename 覆盖目标——
// 分片缺失时不触碰目标文件（旧实现先 os.Create 会把目标截断为 0）。
func (m *Module) uploadFinish(c *gin.Context) {
	var req struct {
		Path     string `json:"path" binding:"required"`
		UploadID string `json:"upload_id" binding:"required"`
		Total    int    `json:"total" binding:"required"`
		Size     *int64 `json:"size"`
		SHA256   string `json:"sha256"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	// DATA-07：会话级互斥——同 uploadID 的合并/清理互斥，不同会话互不阻塞；
	// 合并是慢操作（大文件逐片校验拷贝），不再占用全局锁阻塞其他上传。
	sessLock, _ := uploadSessions.LoadOrStore(req.UploadID, &sync.Mutex{})
	sess := sessLock.(*sync.Mutex)
	sess.Lock()
	defer sess.Unlock()
	if req.Total < 1 || req.Total > 4096 {
		core.Err(c, 400, "分片数量非法")
		return
	}
	if !uploadIDRe.MatchString(req.UploadID) {
		core.Err(c, 400, "分片参数非法")
		return
	}
	cdir := filepath.Join(m.chunksDir(), req.UploadID)
	target, err := filepath.Abs(clean(req.Path))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	req.SHA256 = strings.ToLower(req.SHA256)
	if (req.Size != nil && *req.Size < 0) || (req.SHA256 != "" && !validDigest(req.SHA256)) {
		core.Err(c, 400, "文件长度或摘要参数非法")
		return
	}
	if err := m.denied(target); err != nil {
		core.Err(c, 403, err.Error())
		return
	}
	var size int64
	whole := sha256.New()
	err = m.atomicWrite(target, 0o600, func(tmp *os.File) error {
		for i := 0; i < req.Total; i++ {
			name := filepath.Join(cdir, fmt.Sprintf("%06d.part", i))
			raw, err := os.ReadFile(name + ".json")
			if err != nil {
				return fmt.Errorf("分片 %d 清单缺失", i)
			}
			var meta chunkMeta
			if json.Unmarshal(raw, &meta) != nil || !samePath(meta.Path, target) || meta.User != c.GetString("user") || meta.Size < 0 || meta.Size > 64<<20 || !validDigest(meta.SHA256) {
				return fmt.Errorf("分片 %d 清单不符", i)
			}
			part, err := os.Open(name)
			if err != nil {
				return fmt.Errorf("分片 %d 缺失", i)
			}
			h := sha256.New()
			n, copyErr := io.Copy(io.MultiWriter(tmp, whole, h), io.LimitReader(part, meta.Size+1))
			closeErr := part.Close()
			if copyErr != nil || closeErr != nil || n != meta.Size || hex.EncodeToString(h.Sum(nil)) != meta.SHA256 {
				return fmt.Errorf("分片 %d 长度/摘要不符", i)
			}
			size += n
		}
		if req.Size != nil && size != *req.Size {
			return fmt.Errorf("文件总长度不符")
		}
		if req.SHA256 != "" && hex.EncodeToString(whole.Sum(nil)) != req.SHA256 {
			return fmt.Errorf("文件总摘要不符")
		}
		return nil
	})
	if err != nil {
		core.Err(c, 400, "合并失败，目标文件未改动: "+err.Error())
		return
	}
	_ = os.RemoveAll(cdir)
	core.OK(c, gin.H{"path": target, "size": size, "sha256": hex.EncodeToString(whole.Sum(nil))})
}

// CleanExpiredChunks 清理超过 24 小时未完成的分片目录（启动与每日定时调用）。
// DATA-07：目录枚举加锁取快照，删除在锁外按 ModTime 逐目录执行（24h 窗口 +
// ModTime 保护活跃会话），不再全程占用全局锁阻塞上传。
func (m *Module) CleanExpiredChunks() {
	m.uploadMu.Lock()
	dir := filepath.Join(m.dataDir, "chunks")
	entries, err := os.ReadDir(dir)
	m.uploadMu.Unlock()
	if err != nil {
		return
	}
	cut := time.Now().Add(-24 * time.Hour)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(cut) {
			_ = os.RemoveAll(p)
		}
	}
}

// uploadIDRe 分片上传会话 ID 白名单。
var uploadIDRe = regexp.MustCompile(`^[a-f0-9]{32}$`)
// uploadSessions 会话级互斥（DATA-07）：finish/清理按 uploadID 协调，
// 全局锁只保护目录枚举快照，慢上传与合并不再互相阻塞。
var uploadSessions sync.Map
