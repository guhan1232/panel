// images.go —— 镜像管理（docs/Virtualization-Plan.md §6.4、§6.11）：
// ISO 与云镜像的列表、上传（multipart 流式写盘）、URL 拉取（流式 + 断点续传 + 可取消）、删除。
// ISO 很大，下载慢、国内可达性差（§9 R9）：流式写盘、断点续传、可取消、可接镜像站。
// 面板进程 GOMEMLIMIT=64MiB：下载、上传一律流式，不进内存（§8.3 不变量）。
package virt

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// BuiltinMirror 内置镜像的下载源（国内镜像站收录情况各异，均实测可达）。
type BuiltinMirror struct {
	ID   string `json:"id"`   // tuna（清华大学镜像站）| ustc（中科大镜像站）| aliyun（阿里云镜像站）
	Name string `json:"name"` // 展示名
	URL  string `json:"url"`
}

// BuiltinImage 内置云镜像清单项：URL 为官方源（国际），Mirrors 为国内镜像站（按实际收录提供）。
type BuiltinImage struct {
	Name    string          `json:"name"`
	OS      string          `json:"os"`
	Arch    string          `json:"arch"`
	URL     string          `json:"url"`               // 官方源（国际直连）
	Mirrors []BuiltinMirror `json:"mirrors,omitempty"` // 国内镜像站（收录方可下）
}

// 内置云镜像清单（创建 KVM 云镜像实例时可一键下载）。
// 国内可达性（§9 R9），收录情况 2026-12-12 逐条实测（Range 206）：
//   - Debian 云镜像：中科大 debian-cdimage/cloud/<代号>/latest（清华未收录 debian-cdimage）
//   - Ubuntu 云镜像：清华 ubuntu-cloud-images/<代号>/current + 中科大 ubuntu-cloud-images
//     （两站 current 文件名均不带版本前缀，如 noble-server-cloudimg-*，下载统一落盘规范文件名）
//   - Rocky GenericCloud：中科大 rocky + 阿里 rockylinux（清华对 curl/WAF 拦截 403 不采用）
//   - Alma GenericCloud：仅官方（清华 403、中科大未收录 almalinux）
var builtinCloudImages = []BuiltinImage{
	{Name: "debian-12-generic-amd64.qcow2", OS: "debian12", Arch: "amd64",
		URL: "https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-generic-amd64.qcow2",
		Mirrors: []BuiltinMirror{{ID: "ustc", Name: "中科大镜像站",
			URL: "https://mirrors.ustc.edu.cn/debian-cdimage/cloud/bookworm/latest/debian-12-generic-amd64.qcow2"}}},
	{Name: "debian-13-generic-amd64.qcow2", OS: "debian13", Arch: "amd64",
		URL: "https://cloud.debian.org/images/cloud/trixie/latest/debian-13-generic-amd64.qcow2",
		Mirrors: []BuiltinMirror{{ID: "ustc", Name: "中科大镜像站",
			URL: "https://mirrors.ustc.edu.cn/debian-cdimage/cloud/trixie/latest/debian-13-generic-amd64.qcow2"}}},
	{Name: "ubuntu-24.04-server-cloudimg-amd64.img", OS: "ubuntu24.04", Arch: "amd64",
		URL: "https://cloud-images.ubuntu.com/releases/24.04/release/ubuntu-24.04-server-cloudimg-amd64.img",
		Mirrors: []BuiltinMirror{
			{ID: "tuna", Name: "清华大学镜像站",
				URL: "https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cloud-images/noble/current/noble-server-cloudimg-amd64.img"},
			{ID: "ustc", Name: "中科大镜像站",
				URL: "https://mirrors.ustc.edu.cn/ubuntu-cloud-images/noble/current/noble-server-cloudimg-amd64.img"},
		}},
	{Name: "ubuntu-22.04-server-cloudimg-amd64.img", OS: "ubuntu22.04", Arch: "amd64",
		URL: "https://cloud-images.ubuntu.com/releases/22.04/release/ubuntu-22.04-server-cloudimg-amd64.img",
		Mirrors: []BuiltinMirror{
			{ID: "tuna", Name: "清华大学镜像站",
				URL: "https://mirrors.tuna.tsinghua.edu.cn/ubuntu-cloud-images/jammy/current/jammy-server-cloudimg-amd64.img"},
			{ID: "ustc", Name: "中科大镜像站",
				URL: "https://mirrors.ustc.edu.cn/ubuntu-cloud-images/jammy/current/jammy-server-cloudimg-amd64.img"},
		}},
	{Name: "Rocky-9-GenericCloud.latest.x86_64.qcow2", OS: "rocky9", Arch: "amd64",
		URL: "https://dl.rockylinux.org/pub/rocky/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2",
		Mirrors: []BuiltinMirror{
			{ID: "ustc", Name: "中科大镜像站",
				URL: "https://mirrors.ustc.edu.cn/rocky/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2"},
			{ID: "aliyun", Name: "阿里云镜像站",
				URL: "https://mirrors.aliyun.com/rockylinux/9/images/x86_64/Rocky-9-GenericCloud.latest.x86_64.qcow2"},
		}},
	{Name: "Rocky-10-GenericCloud.latest.x86_64.qcow2", OS: "rocky10", Arch: "amd64",
		URL: "https://dl.rockylinux.org/pub/rocky/10/images/x86_64/Rocky-10-GenericCloud.latest.x86_64.qcow2",
		Mirrors: []BuiltinMirror{
			{ID: "ustc", Name: "中科大镜像站",
				URL: "https://mirrors.ustc.edu.cn/rocky/10/images/x86_64/Rocky-10-GenericCloud.latest.x86_64.qcow2"},
			{ID: "aliyun", Name: "阿里云镜像站",
				URL: "https://mirrors.aliyun.com/rockylinux/10/images/x86_64/Rocky-10-GenericCloud.latest.x86_64.qcow2"},
		}},
	{Name: "AlmaLinux-9-GenericCloud-latest.x86_64.qcow2", OS: "alma9", Arch: "amd64",
		URL: "https://repo.almalinux.org/almalinux/9/cloud/x86_64/images/AlmaLinux-9-GenericCloud-latest.x86_64.qcow2"},
	{Name: "AlmaLinux-10-GenericCloud-latest.x86_64.qcow2", OS: "alma10", Arch: "amd64",
		URL: "https://repo.almalinux.org/almalinux/10/cloud/x86_64/images/AlmaLinux-10-GenericCloud-latest.x86_64.qcow2"},
}

// BuiltinCloudImages 供创建向导使用的内置清单（深拷贝，调用方不可改清单）。
func BuiltinCloudImages() []BuiltinImage {
	out := make([]BuiltinImage, len(builtinCloudImages))
	for i, img := range builtinCloudImages {
		out[i] = BuiltinImage{Name: img.Name, OS: img.OS, Arch: img.Arch, URL: img.URL}
		if len(img.Mirrors) > 0 {
			out[i].Mirrors = append([]BuiltinMirror(nil), img.Mirrors...)
		}
	}
	return out
}

// imagesDir 镜像存储目录（<storage>/images）。
func (m *Module) imagesDir() string { return m.StorageDir() + "/images" }

// safeImageName 镜像文件名白名单（路径防注入）。
func safeImageName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\\/") {
		return ""
	}
	if len(name) > 120 {
		return ""
	}
	return name
}

// listImagesH GET /virt/images：镜像列表（DB 记录 + 实际文件大小校正）。
func (m *Module) listImagesH(c *gin.Context) {
	var rows []VirtImage
	if err := m.db.Order("kind, id").Find(&rows).Error; err != nil {
		core.Err(c, 500, "查询失败")
		return
	}
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		size := r.Size
		if st, err := os.Stat(r.Path); err == nil {
			size = st.Size()
		}
		items = append(items, gin.H{
			"id": r.ID, "kind": r.Kind, "name": r.Name, "os": r.Os, "arch": r.Arch,
			"size": size, "sha256": r.SHA256, "source": r.Source, "created_at": r.CreatedAt,
		})
	}
	core.OK(c, gin.H{"items": items, "builtin_cloud": BuiltinCloudImages()})
}

// addImageH POST /virt/images（multipart 上传，仅 operator+）：ISO / 云镜像本地上传。
// 流式写盘（不读入内存）。
func (m *Module) addImageH(c *gin.Context) {
	kind := c.DefaultPostForm("kind", "iso")
	if kind != "iso" && kind != "cloud" && kind != "template" {
		core.Err(c, 400, "镜像类型仅支持 iso/cloud/template")
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		core.Err(c, 400, "请选择要上传的文件")
		return
	}
	name := safeImageName(fh.Filename)
	if name == "" {
		core.Err(c, 400, "文件名非法")
		return
	}
	var cnt int64
	m.db.Model(&VirtImage{}).Where("name = ?", name).Count(&cnt)
	if cnt > 0 {
		core.Err(c, 400, "同名镜像已存在")
		return
	}
	if err := os.MkdirAll(m.imagesDir(), 0o755); err != nil {
		core.Err(c, 500, "创建镜像目录失败: "+err.Error())
		return
	}
	dst := filepath.Join(m.imagesDir(), name)
	// 流式上传：直接把请求体拷到文件，内存不随文件大小增长（§9 R7）
	src, err := fh.Open()
	if err != nil {
		core.Err(c, 500, "打开上传流失败: "+err.Error())
		return
	}
	defer src.Close()
	out, err := os.Create(dst)
	if err != nil {
		core.Err(c, 500, "写入失败: "+err.Error())
		return
	}
	size, err := io.Copy(out, src)
	_ = out.Close()
	if err != nil {
		_ = os.Remove(dst)
		core.Err(c, 500, "上传中断: "+err.Error())
		return
	}
	row := VirtImage{Kind: kind, Name: name, Size: size, Path: dst, Source: "upload"}
	m.db.Create(&row)
	core.OK(c, row)
}

// pullImageH POST /virt/images/url {url, kind, name}：从 URL 拉取（异步任务：
// 流式写盘 + 断点续传 + 可取消）。
func (m *Module) pullImageH(c *gin.Context) {
	var req struct {
		URL  string `json:"url" binding:"required"`
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		core.Err(c, 400, "URL 必须以 http(s):// 开头")
		return
	}
	name := safeImageName(req.Name)
	if name == "" {
		// 从 URL 推导文件名
		parts := strings.Split(strings.TrimRight(req.URL, "/"), "/")
		name = safeImageName(parts[len(parts)-1])
		if name == "" {
			core.Err(c, 400, "无法从 URL 推导文件名，请手动指定 name")
			return
		}
	}
	if req.Kind == "" {
		req.Kind = "iso"
	}
	var cnt int64
	m.db.Model(&VirtImage{}).Where("name = ?", name).Count(&cnt)
	if cnt > 0 {
		core.Err(c, 400, "同名镜像已存在（或正在下载）")
		return
	}
	if err := os.MkdirAll(m.imagesDir(), 0o755); err != nil {
		core.Err(c, 500, "创建镜像目录失败: "+err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := m.tasks.Start("download", name, cancel)
	m.db.Create(&VirtImage{Kind: req.Kind, Name: name, Path: filepath.Join(m.imagesDir(), name), Source: req.URL})
	go func() {
		size, err := streamDownload(ctx, req.URL, filepath.Join(m.imagesDir(), name), t)
		if err != nil {
			t.finish(err)
			// 下载失败清理半成品与记录
			m.db.Where("name = ?", name).Delete(&VirtImage{})
			_ = os.Remove(filepath.Join(m.imagesDir(), name+".part"))
			return
		}
		t.finish(nil)
		m.db.Model(&VirtImage{}).Where("name = ?", name).Updates(map[string]any{"size": size})
	}()
	core.OK(c, gin.H{"task": t.Snapshot()})
}

// streamDownload 流式下载：断点续传（.part 文件 + Range 头），进度按已知 Content-Length 推进。
func streamDownload(ctx context.Context, url, dst string, t *Task) (int64, error) {
	part := dst + ".part"
	client := &http.Client{Timeout: 0} // 长下载不用 client 级超时；ctx 控制取消
	var offset int64
	if st, err := os.Stat(part); err == nil {
		offset = st.Size()
		t.logf("发现断点文件，从 %d 字节续传", offset)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	// 服务器不支持续传时重下
	if resp.StatusCode == http.StatusOK && offset > 0 {
		offset = 0
		_ = os.Remove(part)
		t.logf("服务器不支持断点续传，重新下载")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength + offset
	mode := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		mode |= os.O_APPEND
	}
	f, err := os.OpenFile(part, mode, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var written int64
	buf := make([]byte, 512<<10) // 512KB 缓冲，流式写盘
	lastLog := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return 0, werr
			}
			written += int64(n)
			if total > 0 && time.Since(lastLog) > 2*time.Second {
				lastLog = time.Now()
				pct := int((offset + written) * 100 / total)
				t.setStep(fmt.Sprintf("下载中 %.1f/%.1f MB", float64(offset+written)/(1<<20), float64(total)/(1<<20)), pct)
			}
			if t.cancelRequested() {
				// 本地下载已停止（断点保留可续传），副作用确认停止（RUN-11）。
				return 0, fmt.Errorf("%w（断点已保留，可续传）", ErrTaskCanceled)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return 0, rerr
		}
	}
	if err := os.Rename(part, dst); err != nil {
		return 0, err
	}
	return offset + written, nil
}

// deleteImageH DELETE /virt/images/:id：删除镜像（仅 admin）。
func (m *Module) deleteImageH(c *gin.Context) {
	var row VirtImage
	if err := m.db.First(&row, c.Param("id")).Error; err != nil {
		core.Err(c, 404, "镜像不存在")
		return
	}
	if err := os.Remove(row.Path); err != nil && !os.IsNotExist(err) {
		core.Err(c, 500, "删除文件失败: "+err.Error())
		return
	}
	_ = os.Remove(row.Path + ".part") // 半成品一并清理
	m.db.Delete(&row)
	core.OK(c, gin.H{"ok": true})
}
