package website

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cnb.cool/hanyuxin/panel/internal/core"
	"github.com/gin-gonic/gin"
)

// 站点反测绘与蜜罐：一套统一的 Nginx 规则（404 响应长度归一 + 慢速陷阱 +
// canary 令牌 + 扫描器 UA 拦截 + 蜜罐自动封禁），2026-12-11 已在生产实测
//（dy.minecraft.hanyuxin.cn），此处原样内置为面板功能。资产构成：
//
//   - http 层 /etc/nginx/conf.d/aa-antimap-http.conf：map/limit_conn_zone/
//     log_format，全站共享；aa- 前缀保证字典序先于 clupanel_* 站点 conf
//     加载（log_format 在配置解析期查找，晚加载报 unknown log format）
//   - server 片段 /etc/nginx/snippets/antimap-server.conf：站点 conf 内
//     include（面板部署由 genConf 按 Site.Antimap 输出 include 行）
//   - 封禁名单 /etc/nginx/conf.d/antimap-blacklisted.map：条目由 ban 脚本
//     动态追加，末尾必须换行（否则追加条目接在注释行尾被 nginx 当整行
//     注释、封禁静默失效）
//   - 陷阱载荷 /var/www/antimap/tarpit.bin（8MB 零字节，limit_rate 1600
//     下约 87 分钟读完，扫描器线程被挂住）+ canary 诱饵 robots.txt
//   - 封禁链路 /usr/local/sbin/antimap-ban.sh + /etc/cron.d/antimap-ban
//     （每 10 分钟：蜜罐日志 → 名单追加 → nginx -t 通过才 reload）

const (
	// antimapInclude 站点 conf 内的 include 指令（genConf 按 Antimap 输出）。
	antimapInclude = "/etc/nginx/snippets/antimap-server.conf"
	// antimapTarpitSize 慢速陷阱载荷大小（8MB）。
	antimapTarpitSize = 8 << 20
)

//go:embed antimap/http.conf
var antimapHTTP string

//go:embed antimap/server.conf
var antimapServer string

//go:embed antimap/ban.sh
var antimapBanScript string

//go:embed antimap/cron
var antimapCron string

//go:embed antimap/robots.txt
var antimapRobotsTpl string

// antimapBlacklistInit 封禁名单初始内容：仅注释，条目由 ban 脚本追加。
// 末尾换行是硬性要求，原因见文件头注释。
const antimapBlacklistInit = `# 蜜罐命中封禁名单 — 由 /usr/local/sbin/antimap-ban.sh 自动维护
# 格式: "IP地址" 1;
`

// antimapPaths 反测绘运行时资产路径。测试注入 runtime.antimapDir 后全部
// 锚定临时目录；否则使用生产路径（conf.d/snippets 必须是 nginx 真实加载
// 的位置，include 指令按生产绝对路径写死在模板里）。
type antimapPaths struct {
	confFile  string // http 层规则
	blacklist string // 封禁名单（动态条目，不覆盖）
	snippet   string // server 片段
	webDir    string // tarpit.bin + robots.txt
	banScript string // 封禁脚本
	cronFile  string // cron 注册
}

func (m *Module) antimapPaths() antimapPaths {
	p := antimapPaths{
		confFile:  "/etc/nginx/conf.d/aa-antimap-http.conf",
		blacklist: "/etc/nginx/conf.d/antimap-blacklisted.map",
		snippet:   antimapInclude,
		webDir:    "/var/www/antimap",
		banScript: "/usr/local/sbin/antimap-ban.sh",
		cronFile:  "/etc/cron.d/antimap-ban",
	}
	if m.runtime != nil && m.runtime.antimapDir != "" {
		d := m.runtime.antimapDir
		p.confFile = filepath.Join(d, "conf.d", "aa-antimap-http.conf")
		p.blacklist = filepath.Join(d, "conf.d", "antimap-blacklisted.map")
		p.snippet = filepath.Join(d, "snippets", "antimap-server.conf")
		p.webDir = filepath.Join(d, "wwwroot", "antimap")
		p.banScript = filepath.Join(d, "sbin", "antimap-ban.sh")
		p.cronFile = filepath.Join(d, "cron.d", "antimap-ban")
	}
	return p
}

// antimapCanaryRobots 生成带随机 canary 令牌的 robots.txt（8 条 12 位十六
// 进制令牌）。令牌不落库：http 层 map 以 [a-z0-9]{12} 通配捕获，robots.txt
// 里的具体令牌仅是爬虫诱饵声明（合规爬虫避让、恶意爬虫照踩陷阱）。
func antimapCanaryRobots() (string, error) {
	content := antimapRobotsTpl
	for i := 1; i <= 8; i++ {
		b := make([]byte, 6)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		content = strings.ReplaceAll(content, fmt.Sprintf("{T%d}", i), hex.EncodeToString(b))
	}
	return content, nil
}

// antimapWrite 先临时文件再 rename 的覆盖写（防半截文件被 nginx 加载；
// 临时名不带 .conf 后缀，失败残留不会被 nginx include）。
func antimapWrite(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".antimap-tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// antimapInstallGlobal 幂等安装全局规则资产（站点无关，一次安装全站共享）。
// 面板为权威来源：
//   - http 层 conf / server 片段 / ban 脚本 / cron：内容不一致时覆盖校准
//     （生效由后续 saveSite 的 -t+reload 统一带上）；
//   - 封禁名单：仅保证存在，绝不覆盖（动态条目由 ban 脚本维护）；
//   - tarpit.bin：不存在才生成；
//   - robots.txt：不存在才生成随机 canary 令牌（已有令牌保留，不做轮换）。
func (m *Module) antimapInstallGlobal() error {
	p := m.antimapPaths()
	if err := antimapWrite(p.confFile, []byte(antimapHTTP), 0o644); err != nil {
		return fmt.Errorf("写入 http 层规则失败: %w", err)
	}
	if _, err := os.Stat(p.blacklist); os.IsNotExist(err) {
		if err := antimapWrite(p.blacklist, []byte(antimapBlacklistInit), 0o644); err != nil {
			return fmt.Errorf("初始化封禁名单失败: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("检查封禁名单失败: %w", err)
	}
	if err := antimapWrite(p.snippet, []byte(antimapServer), 0o644); err != nil {
		return fmt.Errorf("写入 server 片段失败: %w", err)
	}
	tarpit := filepath.Join(p.webDir, "tarpit.bin")
	if _, err := os.Stat(tarpit); err != nil {
		if err := antimapWrite(tarpit, make([]byte, antimapTarpitSize), 0o644); err != nil {
			return fmt.Errorf("生成陷阱载荷失败: %w", err)
		}
	}
	robots := filepath.Join(p.webDir, "robots.txt")
	if _, err := os.Stat(robots); os.IsNotExist(err) {
		content, err := antimapCanaryRobots()
		if err != nil {
			return fmt.Errorf("生成 canary 令牌失败: %w", err)
		}
		if err := antimapWrite(robots, []byte(content), 0o644); err != nil {
			return fmt.Errorf("写入 robots.txt 失败: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("检查 robots.txt 失败: %w", err)
	}
	if err := antimapWrite(p.banScript, []byte(antimapBanScript), 0o755); err != nil {
		return fmt.Errorf("写入封禁脚本失败: %w", err)
	}
	if err := antimapWrite(p.cronFile, []byte(antimapCron), 0o644); err != nil {
		return fmt.Errorf("写入 cron 注册失败: %w", err)
	}
	return nil
}

// antimapInstalled 全局规则资产是否齐备（status 展示口径）。
func (m *Module) antimapInstalled() bool {
	p := m.antimapPaths()
	for _, f := range []string{
		p.confFile, p.blacklist, p.snippet,
		filepath.Join(p.webDir, "tarpit.bin"),
		filepath.Join(p.webDir, "robots.txt"),
		p.banScript, p.cronFile,
	} {
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}

// antimapStatus GET /sites/antimap/status：全局安装状态 + 各站点部署状态。
func (m *Module) antimapStatus(c *gin.Context) {
	var sites []Site
	if err := m.db.Where("system = ?", false).Order("id").Find(&sites).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	items := make([]gin.H, 0, len(sites))
	for _, s := range sites {
		items = append(items, gin.H{
			"id": s.ID, "name": s.Name, "type": s.Type, "antimap": s.Antimap,
		})
	}
	core.OK(c, gin.H{"installed": m.antimapInstalled(), "sites": items})
}

// antimapDeploy POST /sites/:id/antimap/deploy：安装全局规则 + 站点 conf 注入
// include + reload（复用 saveSite 全链路：快照→-t→reload→DB 提交→失败回滚）。
// 幂等：重复部署按同一内容重写 conf，手工编辑误删 include 行时借再次部署自愈。
func (m *Module) antimapDeploy(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	if s.Type != "static" && s.Type != "php" {
		core.Err(c, 400, "反测绘规则仅支持静态/PHP 站点：反代站点的 404 由上游产生，长度归一语义不成立")
		return
	}
	if err := m.antimapInstallGlobal(); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 404 归一目标页：根目录缺 404.html 时用默认页模板补齐（已有文件绝不
	// 覆盖）。缺文件时归一的内部重定向会循环（404→/404.html→=404→…），
	// nginx 以 500 兜底，必须先补齐。
	if s.Root != "" {
		_ = os.MkdirAll(s.Root, 0o755) // 与 create 同口径：目录在，占位页才写得进
		writePlaceholder(filepath.Join(s.Root, "404.html"), m.tplFor(core.KSiteTpl404HTML, placeholder404))
	}
	s.Antimap = true
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("站点反测绘与蜜罐规则已部署", "site", s.Name, "by", c.GetString("user"))
	core.OK(c, gin.H{"antimap": true})
}

// antimapRemove POST /sites/:id/antimap/remove：站点 conf 摘除 include。
// 全局规则保留（其他站点可能仍在使用），蜜罐日志与封禁名单不受影响。
func (m *Module) antimapRemove(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	s.Antimap = false
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("站点反测绘与蜜罐规则已移除", "site", s.Name, "by", c.GetString("user"))
	core.OK(c, gin.H{"antimap": false})
}

// antimapUninstall POST /sites/antimap/uninstall：摘除全部站点 include 后删除
// 全局资产。顺序敏感：先逐站点摘除（每次走完整 -t+reload 链路，此刻全局规则
// 仍在、-t 必过），全部摘完才删文件；任一站点摘除失败立即中止保留全局规则
//（重试幂等）。
func (m *Module) antimapUninstall(c *gin.Context) {
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	var sites []Site
	if err := m.db.Where("antimap = ?", true).Order("id").Find(&sites).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	for i := range sites {
		sites[i].Antimap = false
		if err := m.saveSite(&sites[i], false); err != nil {
			core.Err(c, 500, "摘除站点 "+sites[i].Name+" 失败: "+err.Error())
			return
		}
	}
	p := m.antimapPaths()
	for _, f := range []string{p.confFile, p.blacklist, p.snippet, p.banScript, p.cronFile} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			slog.Warn("反测绘全局资产删除失败（不影响已摘除站点）", "file", f, "err", err)
		}
	}
	if err := os.RemoveAll(p.webDir); err != nil {
		slog.Warn("反测绘陷阱载荷目录删除失败", "dir", p.webDir, "err", err)
	}
	slog.Info("站点反测绘与蜜罐规则已全局卸载", "sites", len(sites), "by", c.GetString("user"))
	core.OK(c, gin.H{"removed": len(sites)})
}