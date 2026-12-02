// 与面板既有模块的联动层：Java 环境（运行时管理）、防火墙放行、
// 计划任务定时备份、网站反向代理状态页。
package mcserver

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	rtm "cnb.cool/hanyuxin/panel/internal/modules/runtime"
	"cnb.cool/hanyuxin/panel/internal/modules/website"
)

// ---- Java 环境（联动运行时管理） ----

type javaInfo struct {
	Major   int    `json:"major"`
	Version string `json:"version"`
	Path    string `json:"path"`
	Origin  string `json:"origin"` // runtime(运行时管理) | store(软件商店脚本) | system(系统 PATH)
}

// ResolveJava 查找指定大版本的 java 可执行文件（运行时管理实例优先，其次系统 PATH）。
// 返回空串表示未找到（调用方回退 "java" 或触发 EnsureJava 自动安装）。
func ResolveJava(db *gorm.DB, dataDir string, major int) string {
	if major > 0 {
		var inst struct {
			Dir string
		}
		err := db.Table("runtime_insts").
			Where("lang = ? AND version LIKE ?", "openjdk", strconv.Itoa(major)+".%").
			Order("is_default DESC, created_at DESC").First(&inst).Error
		if err == nil && inst.Dir != "" {
			if p := javaBinaryIn(inst.Dir); p != "" {
				return p
			}
		}
		// 软件商店「Java 运行环境」脚本安装的目录布局（/opt/java/jdk-<major>，不入运行时库）
		if p := javaBinaryIn(rtm.StoreJavaDir(major)); p != "" {
			return p
		}
		return ""
	}
	// 未指定大版本：优先 PATH，其次任一 openjdk 实例
	if _, _, err := execx.Run("mcserver", 10*time.Second, "java", "-version"); err == nil {
		return "java"
	}
	var dirs []string
	db.Table("runtime_insts").Where("lang = ?", "openjdk").Order("is_default DESC").Pluck("dir", &dirs)
	for _, d := range dirs {
		if p := javaBinaryIn(d); p != "" {
			return p
		}
	}
	return ""
}

// javaBinaryIn 在安装目录中定位 bin/java（兼容 tar 顶层目录与平铺两种布局）。
func javaBinaryIn(dir string) string {
	direct := filepath.Join(dir, "bin", "java")
	if _, err := os.Stat(direct); err == nil {
		return direct
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			p := filepath.Join(dir, e.Name(), "bin", "java")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// javas Java 环境列表（联动「运行时管理」的 OpenJDK 实例 + 软件商店脚本安装 + 系统 PATH 探测）。
func (m *Module) javas(c *gin.Context) {
	out := []javaInfo{}
	var rows []struct {
		Version string
		Dir     string
	}
	m.db.Table("runtime_insts").Where("lang = ?", "openjdk").
		Order("version DESC").Find(&rows)
	for _, r := range rows {
		if p := javaBinaryIn(r.Dir); p != "" {
			out = append(out, javaInfo{
				Major:   atoi(strings.Split(r.Version, ".")[0]),
				Version: r.Version,
				Path:    p,
				Origin:  "运行时管理",
			})
		}
	}
	// 软件商店「Java 运行环境」脚本安装（/opt/java/jdk-<major> 目录布局，不入运行时库）
	if entries, err := os.ReadDir(rtm.StoreJavaRoot); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			mj := storeJdkDirRe.FindStringSubmatch(e.Name())
			if mj == nil {
				continue
			}
			major, _ := strconv.Atoi(mj[1])
			dup := false
			for _, j := range out {
				if j.Major == major {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			p := javaBinaryIn(filepath.Join(rtm.StoreJavaRoot, e.Name()))
			if p == "" {
				continue
			}
			if ver, code, err := execx.Run("mcserver", 15*time.Second, p, "-version"); err == nil && code == 0 {
				line := strings.SplitN(strings.TrimSpace(ver), "\n", 2)[0]
				out = append(out, javaInfo{Major: major, Version: strings.TrimSpace(line), Path: p, Origin: "软件商店"})
			}
		}
	}
	// 系统 PATH 探测（java -version 输出走 stderr，execx 已合并）
	if outp, code, err := execx.Run("mcserver", 15*time.Second, "java", "-version"); err == nil && code == 0 {
		major := parseJavaMajor(outp)
		dup := false
		for _, j := range out {
			if j.Major == major {
				dup = true
				break
			}
		}
		if !dup {
			line := strings.SplitN(strings.TrimSpace(outp), "\n", 2)[0]
			out = append(out, javaInfo{Major: major, Version: strings.TrimSpace(line), Path: "java", Origin: "系统 PATH"})
		}
	}
	core.OK(c, gin.H{"javas": out})
}

// parseJavaMajor 从 java -version 输出解析大版本（`version "21.0.5"` 形态）。
func parseJavaMajor(s string) int {
	m := javaVerRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

var javaVerRe = regexp.MustCompile(`version "(\d+)`)

// storeJdkDirRe 软件商店脚本安装的 JDK 目录名（/opt/java/jdk-<major>）。
var storeJdkDirRe = regexp.MustCompile(`^jdk-(\d+)$`)

// ---- 防火墙联动 ----

// openFirewallPorts ufw 优先、firewalld 兜底放行 TCP 端口（与软件商店同策略）。
// 返回实际执行放行的工具名（"" = 本机无可用防火墙）。
func openFirewallPorts(ports []string) string {
	if len(ports) == 0 {
		return ""
	}
	if _, _, err := execx.Run("mcserver", 30*time.Second, "ufw", "allow", ports[0]+"/tcp"); err == nil {
		for _, p := range ports[1:] {
			_, _, _ = execx.Run("mcserver", 30*time.Second, "ufw", "allow", p+"/tcp")
		}
		return "ufw"
	}
	if _, _, err := execx.Run("mcserver", 5*time.Second, "firewall-cmd", "--version"); err == nil {
		args := make([]string, 0, len(ports)*2+2)
		args = append(args, "--permanent")
		for _, p := range ports {
			args = append(args, "--add-port="+p+"/tcp")
		}
		_, _, _ = execx.Run("mcserver", 30*time.Second, "firewall-cmd", args...)
		_, _, _ = execx.RunShell("mcserver", 30*time.Second, "firewall-cmd --reload")
		return "firewalld"
	}
	return ""
}

// firewallH 手动放行实例端口（含 UDP：基岩版走 UDP，Java 版 TCP/UDP 均放）。
func (m *Module) firewallH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	ports := []string{strconv.Itoa(s.Port)}
	if s.Kind == "bedrock" {
		ports = append(ports, strconv.Itoa(s.Port+1))
	}
	tool := openFirewallPorts(ports)
	if tool == "" {
		core.Err(c, 400, "本机未检测到可用防火墙（ufw/firewalld），无需放行；云服务器请在控制台安全组放行")
		return
	}
	m.db.Model(s).Update("open_firewall", true)
	core.OK(c, gin.H{"tool": tool, "ports": ports})
}

// ---- 计划任务联动（一键定时备份） ----

type backupTaskReq struct {
	Spec  string `json:"spec"`  // cron 表达式，默认每日 04:00
	Keep  int    `json:"keep"`  // 保留份数，默认 7
	Remote bool  `json:"remote"`
}

// backupTaskH 在「计划任务」模块创建实例目录的定时备份任务（backup_dir 类型）。
func (m *Module) backupTaskH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if m.cronMod == nil {
		core.Err(c, 500, "计划任务模块未就绪")
		return
	}
	var req backupTaskReq
	_ = c.ShouldBindJSON(&req)
	if req.Spec == "" {
		req.Spec = "0 4 * * *"
	}
	if req.Keep <= 0 {
		req.Keep = 7
	}
	name := "MC备份-" + s.Name
	// 幂等：同名任务已存在则更新参数
	var existing int64
	m.cronMod.TaskCountByName(name, &existing)
	if existing > 0 {
		core.Err(c, 400, "同名备份任务已存在，可在「任务告警」页管理")
		return
	}
	task, err := m.cronMod.CreateTask(name, "backup_dir", req.Spec,
		fmt.Sprintf(`{"source":%q,"keep":%d,"remote":%v}`, s.Dir, req.Keep, req.Remote))
	if err != nil {
		core.Err(c, 500, "创建备份任务失败: "+err.Error())
		return
	}
	core.OK(c, task)
}

// ---- 网站联动（动态地图 / 状态页反代） ----

type proxySiteReq struct {
	Domain    string `json:"domain"`     // 空格分隔域名
	HTTPPort  int    `json:"http_port"`  // HTTP 目标端口（如 Dynmap 8123）
	SiteName  string `json:"site_name"`  // 站点标识（可选，默认 mc-<实例名>）
}

// proxySiteH 调用「网站」模块创建反向代理站点（供 Dynmap/BlueMap 等状态页对外访问）。
func (m *Module) proxySiteH(c *gin.Context) {
	s, err := m.loadServer(c.Param("id"))
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	var req proxySiteReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Domain == "" {
		core.Err(c, 400, "请填写域名")
		return
	}
	if req.HTTPPort <= 0 || req.HTTPPort > 65535 {
		core.Err(c, 400, "请填写 HTTP 目标端口（如 Dynmap 的 8123）")
		return
	}
	name := req.SiteName
	if name == "" {
		name = "mc-" + s.Name
	}
	upstream := "http://127.0.0.1:" + strconv.Itoa(req.HTTPPort)
	if err := website.CreateProxySite(m.db, m.dataDir, name, req.Domain, upstream); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	core.OK(c, gin.H{"site": name, "upstream": upstream})
}
