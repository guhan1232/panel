// fix.go —— 漏洞组件一键升级（修复动作）：
// 对最新扫描中 kind=system_pkg 的发现（或指定组件）逐包执行 apt/dnf 非交互升级。
// 异步任务 + 互斥（同一时间仅一个修复任务）；仅 admin 可触发；升级不自动重启服务
//（内核升级后需手动重启，summary 中提示）。升级目标是 dpkg/rpm 输出的包名（白名单字符集校验）。
package vulnscan

import (
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

// fixJob 修复任务快照（内存态；面板重启即失，apt 操作本身原子可重入）。
type fixJob struct {
	Running   bool      `json:"running"`
	Step      string    `json:"step"`
	Lines     []string  `json:"lines"`
	StartedAt time.Time `json:"started_at"`
	Finished  time.Time `json:"finished_at"`
	Summary   string    `json:"summary"`
	Total     int       `json:"total"`
	Success   int       `json:"success"` // 含已是最新版
	Failed    int       `json:"failed"`
}

var pkgNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]*$`)

// startFix 启动修复任务；运行中返回 false。
func (m *Module) startFix() bool {
	m.fixMu.Lock()
	defer m.fixMu.Unlock()
	if m.fix.Running {
		return false
	}
	m.fix = fixJob{Running: true, StartedAt: time.Now()}
	return true
}

func (m *Module) fixStep(step string) {
	m.fixMu.Lock()
	m.fix.Step = step
	m.fixMu.Unlock()
}

func (m *Module) fixLog(line string) {
	m.fixMu.Lock()
	m.fix.Lines = append(m.fix.Lines, time.Now().Format("15:04:05")+"  "+line)
	m.fixMu.Unlock()
}

func (m *Module) finishFix(summary string, total, success, failed int) {
	m.fixMu.Lock()
	m.fix.Running = false
	m.fix.Step = ""
	m.fix.Finished = time.Now()
	m.fix.Summary = summary
	m.fix.Total, m.fix.Success, m.fix.Failed = total, success, failed
	m.fixMu.Unlock()
	slog.Info("漏洞组件修复任务完成", "total", total, "success", success, "failed", failed)
}

// fixTargets 解析待升级组件：body.components 非空用之（校验包名字符集），
// 否则取最新完成扫描中 system_pkg 未忽略发现的组件集合。
func (m *Module) fixTargets(req []string) ([]string, error) {
	if len(req) > 0 {
		for _, p := range req {
			if !pkgNameRe.MatchString(p) {
				return nil, fmt.Errorf("非法包名: %s", p)
			}
		}
		return dedupeStrings(req), nil
	}
	scanID := m.latestScanID()
	if scanID == 0 {
		return nil, fmt.Errorf("尚无扫描结果，请先执行扫描")
	}
	rows := []VulnFinding{}
	m.db.Where("scan_id = ? AND kind = ? AND ignored = ?", scanID, "system_pkg", false).Find(&rows)
	seen := map[string]bool{}
	targets := []string{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Component)
		if name == "" || !pkgNameRe.MatchString(name) || seen[name] {
			continue
		}
		seen[name] = true
		targets = append(targets, name)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("当前扫描结果中没有可升级的系统包发现")
	}
	return targets, nil
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// runFix 修复引擎：探测包管理器 → （apt 先刷索引）→ 逐包非交互升级。
func (m *Module) runFix(targets []string) {
	const caller = "vulnscan-fix"
	apt := fileExists("/usr/bin/apt-get")
	dnf := fileExists("/usr/bin/dnf")
	yum := !dnf && fileExists("/usr/bin/yum")
	if !apt && !dnf && !yum {
		m.finishFix("未找到 apt-get/dnf/yum，无法自动升级（请使用系统自带包管理器处理）", 0, 0, 0)
		return
	}

	// apt 先刷索引；失败不阻断（索引可能部分可用），但记录 E: 行帮助定位源问题
	if apt {
		m.fixStep("刷新软件源索引（apt-get update）")
		m.fixLog("apt-get update …")
		out, code, err := execx.Run(caller, 5*time.Minute, "apt-get", "update")
		if err != nil || code != 0 {
			m.fixLog("[警告] apt-get update 未完全成功：" + truncate(aptErrLines(out), 300))
			m.fixLog("（继续尝试逐包升级；若全部失败请检查软件源：/etc/apt/sources.list.d/）")
		} else {
			m.fixLog("apt-get update 完成")
		}
	}

	total, success, failed := 0, 0, 0
	var failedNames []string
	for i, pkg := range targets {
		total++
		m.fixStep(fmt.Sprintf("升级组件（%d/%d）：%s", i+1, len(targets), pkg))
		var out string
		var code int
		var err error
		switch {
		case apt:
			// env 包装注入 DEBIAN_FRONTEND；conf 冲突取默认值防交互挂起
			out, code, err = execx.Run(caller, 10*time.Minute, "env", "DEBIAN_FRONTEND=noninteractive",
				"apt-get", "install", "-y", "--only-upgrade",
				"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", pkg)
		case dnf:
			out, code, err = execx.Run(caller, 10*time.Minute, "dnf", "-y", "update", pkg)
		default:
			out, code, err = execx.Run(caller, 10*time.Minute, "yum", "-y", "update", pkg)
		}
		joined := strings.ToLower(firstNonEmpty(lastLine(out), errStr(err)))
		switch {
		case err == nil && code == 0 && strings.Contains(joined, "already the newest version"):
			success++
			m.fixLog(fmt.Sprintf("[已是最新] %s（当前版本已无可升级项）", pkg))
		case err == nil && code == 0:
			success++
			m.fixLog(fmt.Sprintf("[已升级] %s", pkg))
		default:
			failed++
			failedNames = append(failedNames, pkg)
			m.fixLog(fmt.Sprintf("[失败] %s：%s", pkg, truncate(lastLine(out), 160)))
		}
	}

	summary := fmt.Sprintf("升级完成：%d 个组件，成功 %d（含已是最新），失败 %d。", total, success, failed)
	if failed > 0 {
		summary += " 失败组件：" + truncate(strings.Join(failedNames, "、"), 200)
	}
	summary += " 内核（linux-image*/kernel*）若被升级需重启后生效；建议重新扫描验证修复结果。"
	m.finishFix(summary, total, success, failed)
}

func (m *Module) runFixHandler(c *gin.Context) {
	var body struct {
		Components []string `json:"components"`
	}
	_ = c.ShouldBindJSON(&body) // 空体 = 全部
	targets, err := m.fixTargets(body.Components)
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if !m.startFix() {
		core.Err(c, 409, "已有修复任务进行中，请稍候")
		return
	}
	n := len(targets)
	go m.runFix(targets)
	core.OK(c, gin.H{"total": n})
}

func (m *Module) fixStatus(c *gin.Context) {
	m.fixMu.Lock()
	snap := m.fix
	m.fixMu.Unlock()
	core.OK(c, snap)
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\n\r ")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// aptErrLines 摘取 apt 输出中的 E: 错误行（比只取最后一行更能定位根因，如 Conflicting values）。
func aptErrLines(out string) string {
	lines := []string{}
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "E: ") || strings.HasPrefix(t, "W: ") {
			lines = append(lines, t)
		}
	}
	if len(lines) == 0 {
		return lastLine(out)
	}
	return strings.Join(lines, " / ")
}
