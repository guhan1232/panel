// 站点数据备份/恢复：root 目录 + nginx conf 打包 tar.gz 存于 data/backups/sites/，
// 支持手动备份、下载（导出）、上传导入恢复、删除；恢复前自动留存安全备份。
package website

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/archive"
	"cnb.cool/hanyuxin/panel/internal/core"
)

// siteBackupDir 站点备份存储目录。
func siteBackupDir(dataDir string) string { return filepath.Join(dataDir, "backups", "sites") }

// siteBackup 手动备份：root 目录 + conf 打包 tar.gz。
func (m *Module) siteBackup(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	if s.Root == "" || s.Root == "/" {
		core.Err(c, 400, "反代站点无根目录文件可备（配置请走导出）")
		return
	}
	if _, err := os.Stat(s.Root); err != nil {
		core.Err(c, 400, "根目录不存在: "+s.Root)
		return
	}
	_ = os.MkdirAll(siteBackupDir(m.dataDir), 0o700)
	name := s.Name + "-" + time.Now().Format("20060102-150405") + ".tar.gz"
	out := filepath.Join(siteBackupDir(m.dataDir), name)
	// DATA-17：备份/恢复契约告知——打包保留软链（N5），但网站恢复走严格拒绝链接
	// 策略；站点布局含软链时备份前明确警告「可备份但恢复不支持」，避免误以为
	// 字节可恢复=应用可恢复。
	var warn string
	if hasSymlink(s.Root) {
		warn = "该站点目录包含符号链接（如 current→release）：备份已保存链接条目，但当前恢复功能拒绝链接布局（安全保护），此备份的软链部分无法经恢复功能还原"
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Minute)
	defer cancel()
	paths := []string{s.Root}
	if cp := confPath(s.Name, true); cp != "" {
		if _, e := os.Stat(cp); e == nil {
			paths = append(paths, cp)
		}
	}
	if err := archive.TarGzAt(ctx, "/", paths, out); err != nil {
		_ = os.Remove(out)
		core.Err(c, 500, "打包失败: "+err.Error())
		return
	}
	info, _ := os.Stat(out)
	slog.Info("站点备份完成", "site", s.Name, "file", name, "size", info.Size())
	core.OK(c, gin.H{"file": name, "size": info.Size(), "warning": warn})
}

// hasSymlink 检测目录树是否包含符号链接（DATA-17 契约告知用，出错按无链接处理）。
func hasSymlink(root string) bool {
	found := false
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && info != nil && info.Mode()&os.ModeSymlink != 0 {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// siteBackupList 备份列表（全部站点合并）。
func (m *Module) siteBackupList(c *gin.Context) {
	dir := siteBackupDir(m.dataDir)
	items := []gin.H{}
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
				continue
			}
			info, _ := e.Info()
			base := strings.TrimSuffix(e.Name(), ".tar.gz")
			site := base
			if len(base) > 15 && base[len(base)-15] == '-' {
				site = base[:len(base)-15]
			}
			items = append(items, gin.H{
				"file": e.Name(),
				"size": info.Size(),
				"time": info.ModTime().Format("2006-01-02 15:04:05"),
				"site": site,
			})
		}
	}
	core.OK(c, items)
}

// siteBackupDownload 下载备份包（导出）。
func (m *Module) siteBackupDownload(c *gin.Context) {
	file := c.Query("file")
	if !isSafeBackupName(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	path := filepath.Join(siteBackupDir(m.dataDir), file)
	if _, err := os.Stat(path); err != nil {
		core.Err(c, 404, "备份不存在")
		return
	}
	c.FileAttachment(path, file)
}

// siteBackupRestore 恢复：上传 tar.gz 导入或恢复已存备份；恢复前自动留存安全备份。
func (m *Module) siteBackupRestore(c *gin.Context) {
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	id, _ := strconv.Atoi(c.PostForm("id"))
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	if s.Root == "" || s.Root == "/" {
		core.Err(c, 400, "该站点无根目录，不支持数据恢复")
		return
	}
	var srcPath string
	f, _ := c.FormFile("file")
	if f != nil {
		srcPath = filepath.Join(siteBackupDir(m.dataDir), "upload-"+time.Now().Format("20060102-150405")+".tar.gz")
		if err := c.SaveUploadedFile(f, srcPath); err != nil {
			core.Err(c, 500, "保存上传失败: "+err.Error())
			return
		}
	} else {
		file := c.PostForm("file")
		if !isSafeBackupName(file) {
			core.Err(c, 400, "文件名非法")
			return
		}
		srcPath = filepath.Join(siteBackupDir(m.dataDir), file)
	}
	if _, err := os.Stat(srcPath); err != nil {
		core.Err(c, 404, "备份包不存在")
		return
	}
	// 恢复前自动留存当前数据（防误恢复）。CLOUD-13：备份失败必须中止恢复——
	// 不能在唯一现存副本未验证留存前删除原目录。
	hadRoot := false
	_ = os.MkdirAll(siteBackupDir(m.dataDir), 0o700)
	preBak := filepath.Join(siteBackupDir(m.dataDir), s.Name+"-pre-restore-"+time.Now().Format("20060102-150405")+".tar.gz")
	if _, err := os.Stat(s.Root); err == nil {
		hadRoot = true
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		berr := archive.TarGzAt(ctx, "/", []string{s.Root}, preBak)
		cancel()
		if berr != nil {
			_ = os.Remove(preBak)
			core.Err(c, 500, "恢复前安全备份失败（"+berr.Error()+"），已中止恢复，原站点数据保持不变")
			return
		}
	}
	tmpDir, err := os.MkdirTemp("", "site-restore-*")
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	defer os.RemoveAll(tmpDir)
	if err := archive.UnTarGz(srcPath, tmpDir); err != nil {
		core.Err(c, 400, "备份包解析失败: "+err.Error())
		return
	}
	relRoot := strings.TrimPrefix(s.Root, "/")
	restored := filepath.Join(tmpDir, relRoot)
	if _, err := os.Stat(restored); err != nil {
		core.Err(c, 400, "备份包内未找到站点目录 "+relRoot)
		return
	}
	// CLOUD-13：保留旧目录直到新数据就位——先同卷 rename 移出旧目录（原子），
	// 新数据落位失败时回滚旧目录；绝不先删后建（此前 RemoveAll 后失败即丢数据）。
	if hadRoot {
		oldTmp := s.Root + ".restore-old-" + time.Now().Format("20060102150405")
		if err := os.Rename(s.Root, oldTmp); err != nil {
			core.Err(c, 500, "旧站点目录移出失败（"+err.Error()+"），已中止恢复；原数据保持不变，可用恢复前安全备份 "+filepath.Base(preBak))
			return
		}
		if err := os.MkdirAll(filepath.Dir(s.Root), 0o755); err != nil {
			_ = os.Rename(oldTmp, s.Root) // 回滚
			core.Err(c, 500, err.Error())
			return
		}
		if err := os.Rename(restored, s.Root); err != nil {
			if cerr := copyDir(restored, s.Root); cerr != nil {
				_ = os.RemoveAll(s.Root)       // 清理半成品
				_ = os.Rename(oldTmp, s.Root)  // 回滚旧目录
				core.Err(c, 500, "恢复目录失败（"+cerr.Error()+"），旧数据已回滚保留；恢复前安全备份: "+filepath.Base(preBak))
				return
			}
		}
		// 新数据就位后释放暂存旧目录（preBak 中仍有完整备份）
		_ = os.RemoveAll(oldTmp)
	} else {
		// 原目录不存在：直接放入恢复数据
		if err := os.MkdirAll(filepath.Dir(s.Root), 0o755); err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		if err := os.Rename(restored, s.Root); err != nil {
			if cerr := copyDir(restored, s.Root); cerr != nil {
				core.Err(c, 500, "恢复目录失败: "+cerr.Error())
				return
			}
		}
	}
	confFile := filepath.Join(tmpDir, strings.TrimPrefix(confPath(s.Name, true), "/"))
	if _, err := os.Stat(confFile); err == nil {
		data, err := os.ReadFile(confFile)
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		content := string(data)
		if err := m.applySiteConfig(&s, &content, nil); err != nil {
			core.Err(c, 400, "conf 恢复失败: "+err.Error()+"（站点数据已恢复，原数据留存于 "+filepath.Base(preBak)+"）")
			return
		}
	}
	slog.Info("站点数据已恢复", "site", s.Name, "root", s.Root)
	// CLOUD-13：文案只陈述真正存在且验证过的备份
	if hadRoot {
		core.OK(c, gin.H{"ok": true, "message": "恢复完成（恢复前数据已留存 " + filepath.Base(preBak) + "）"})
		return
	}
	core.OK(c, gin.H{"ok": true, "message": "恢复完成（原站点无数据目录，未创建恢复前备份）"})
}

// siteBackupDelete 删除备份文件。
func (m *Module) siteBackupDelete(c *gin.Context) {
	file := c.Query("file")
	if !isSafeBackupName(file) {
		core.Err(c, 400, "文件名非法")
		return
	}
	_ = os.Remove(filepath.Join(siteBackupDir(m.dataDir), file))
	core.OK(c, nil)
}

// isSafeBackupName 防路径穿越。
func isSafeBackupName(name string) bool {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return false
	}
	return filepath.Base(name) == name
}

// copyDir 递归拷贝目录。
func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
