// Package vulnscan 安全中心：设备组件漏洞扫描（OSV 联网确定性匹配 + AI 分析补全）。
// 全量盘点本机组件（系统包/Docker/面板应用/运行时/内核等），OSV 覆盖不到或无法确定性
// 匹配的部分（内核/OpenSSH/glibc/Docker 镜像等）由 AI 大模型（OpenAI 兼容协议）分析补全。
// 扫描在后台 goroutine 执行，前端轮询 status；结果按组件聚合落库，支持忽略与历史回看。
package vulnscan

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/ai"
	"cnb.cool/hanyuxin/panel/internal/core"
)

// VulnScan 一次扫描任务。
type VulnScan struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Status     string     `gorm:"size:16" json:"status"` // running | done | failed
	Step       string     `gorm:"size:128" json:"step"`  // 运行中显示的当前步骤
	ComponentCount int    `json:"component_count"`
	HighCount      int    `json:"high_count"`
	MedCount       int    `json:"med_count"`
	LowCount       int    `json:"low_count"`
	OSVOK          bool   `gorm:"column:osv_ok" json:"osv_ok"`         // 本轮 OSV 数据源是否可用
	OSVAttempted   bool   `gorm:"column:osv_attempted" json:"osv_attempted"` // 本轮是否执行过 OSV 匹配（无系统包时跳过）
	Summary        string `gorm:"type:text" json:"summary"` // AI 风险报告（或确定性摘要）
	Error          string `gorm:"type:text" json:"error"`
}

// VulnFinding 单条发现（按组件聚合：一个组件一行，CVEIDs 逗号分隔取最严重的定级）。
type VulnFinding struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	ScanID    uint    `gorm:"index" json:"scan_id"`
	Component string  `gorm:"size:128" json:"component"`
	Kind      string  `gorm:"size:16" json:"kind"` // system_pkg|docker_image|runtime|app|kernel|service|library|panel
	Version   string  `gorm:"size:128" json:"version"`
	Ecosystem string  `gorm:"size:32" json:"ecosystem"`
	CVEIDs    string  `gorm:"size:512" json:"cve_ids"` // 逗号分隔
	Severity  string  `gorm:"size:8" json:"severity"`  // high | medium | low
	CVSS      float64 `json:"cvss"`
	Title     string  `gorm:"size:256" json:"title"`
	Source    string  `gorm:"size:8" json:"source"` // osv | ai
	Note      string  `gorm:"type:text" json:"note"`
	Fix       string  `gorm:"type:text" json:"fix"`
	Ignored   bool    `json:"ignored"`
	CreatedAt time.Time `json:"created_at"`
}

// ScanCfg 自动扫描配置。
type ScanCfg struct {
	Enabled  bool   `json:"enabled"`
	Freq     string `json:"freq"`    // daily | weekly
	Weekday  int    `json:"weekday"` // 0=周日 .. 6=周六（weekly 生效）
	Hour     int    `json:"hour"`    // 0-23
	LastAuto string `json:"last_auto"` // 上次自动扫描时间（RFC3339）
}

type Module struct {
	db       *gorm.DB
	dataDir  string
	mu       sync.Mutex
	scanning bool

	fixMu sync.Mutex
	fix   fixJob // 漏洞组件升级任务（内存态）
}

func New(db *gorm.DB, dataDir string) *Module { return &Module{db: db, dataDir: dataDir} }

func (m *Module) Start() error {
	if err := m.db.AutoMigrate(&VulnScan{}, &VulnFinding{}); err != nil {
		return err
	}
	go m.autoLoop()
	return nil
}

func (m *Module) Register(protected, protectedRW, protectedAdmin gin.IRouter) {
	// 只读（viewer 可见扫描结果）
	g := protected.Group("/vulnscan")
	g.GET("/summary", m.summary)
	g.GET("/status", m.status)
	g.GET("/findings", m.findings)
	g.GET("/history", m.history)
	// 操作（operator/admin）
	og := protectedRW.Group("/vulnscan")
	og.POST("/run", m.run)
	og.POST("/findings/:id/ignore", m.ignoreFinding)
	// 配置（含 AI 密钥，仅 admin）
	ag := protectedAdmin.Group("/vulnscan")
	ag.GET("/config", m.getConfig)
	ag.PUT("/config", m.putConfig)
	ag.POST("/ai/test", m.aiTest)
	ag.POST("/osv/test", m.osvTest)
	// 修复动作（动系统包，仅 admin）
	ag.POST("/fix", m.runFixHandler)
	ag.GET("/fix/status", m.fixStatus)
}

// ---- 扫描编排 ----

func (m *Module) tryStart() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.scanning {
		return false
	}
	m.scanning = true
	return true
}

func (m *Module) finishLock() {
	m.mu.Lock()
	m.scanning = false
	m.mu.Unlock()
}

func (m *Module) setStep(scan *VulnScan, step string) {
	m.db.Model(&VulnScan{}).Where("id = ?", scan.ID).Update("step", step)
}

// execute 后台扫描主体：盘点 → OSV 匹配 → AI 分析 → 落库。
func (m *Module) execute(scan *VulnScan) {
	defer m.finishLock()
	defer func() {
		if r := recover(); r != nil {
			slog.Error("漏洞扫描异常", "scan", scan.ID, "panic", r)
			m.failScan(scan, fmt.Sprintf("扫描内部异常: %v", r))
		}
	}()

	m.setStep(scan, "盘点设备组件")
	comps, info := m.collect()
	if len(comps) == 0 {
		m.failScan(scan, "未盘点到任何组件（请在面板所在 Linux 服务器上运行）")
		return
	}

	findings := []VulnFinding{}
	extraNotes := []string{}
	osvOK := false
	osvAttempted := false

	// OSV 确定性匹配（仅 OSV 覆盖生态内的系统包）
	sysPkgs := []component{}
	for _, c := range comps {
		if c.Kind == "system_pkg" && c.Ecosystem != "" {
			sysPkgs = append(sysPkgs, c)
		}
	}
	if len(sysPkgs) > 0 {
		osvAttempted = true
		m.setStep(scan, fmt.Sprintf("OSV 数据库联网匹配（%d 个系统包）", len(sysPkgs)))
		if rows, err := m.matchOSV(sysPkgs); err != nil {
			extraNotes = append(extraNotes, "OSV 数据源不可达，本轮系统包确定性匹配未完成："+err.Error())
		} else {
			findings = append(findings, rows...)
			osvOK = true
		}
	} else if info != nil && info.Ecosystem == "" {
		extraNotes = append(extraNotes, "当前发行版不在 OSV 覆盖范围，本轮依赖 AI 分析")
	}

	// AI 分析补全（未配置/失败时扫描仍完成，报告降级为确定性摘要）
	aiSummary := ""
	if cfg := ai.Load(m.db); cfg.Ready() {
		m.setStep(scan, "AI 分析组件风险（分批并行，约 1-2 分钟）")
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		summary, aiRows, batchNotes, err := m.aiAnalyze(ctx, info, comps, findings)
		cancel()
		if err != nil {
			extraNotes = append(extraNotes, "AI 分析失败："+err.Error())
		} else {
			aiSummary = summary
			findings = append(findings, aiRows...)
			extraNotes = append(extraNotes, batchNotes...)
		}
	} else {
		extraNotes = append(extraNotes, "未配置 AI，跳过深度风险分析（可在本页「扫描设置」接入 AI 后重新扫描）")
	}

	// 统计 + 落库
	high, med, low := 0, 0, 0
	for _, f := range findings {
		switch f.Severity {
		case "high":
			high++
		case "medium":
			med++
		default:
			low++
		}
	}
	if aiSummary == "" {
		aiSummary = m.basicSummary(info, len(comps), osvOK, osvAttempted, findings, extraNotes)
	} else if len(extraNotes) > 0 {
		aiSummary += "\n\n" + strings.Join(extraNotes, "\n")
	}
	// OBS-08：发现与完成状态/计数同事务提交，任何一步失败不得把扫描标为 done
	//（分步写+忽略错误会让"done 但无发现"或"部分提交"伪装成成功）。
	now := time.Now()
	err := m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("scan_id = ?", scan.ID).Delete(&VulnFinding{}).Error; err != nil {
			return err
		}
		if len(findings) > 0 {
			for i := range findings {
				findings[i].ScanID = scan.ID
				findings[i].CreatedAt = time.Now()
			}
			if err := tx.CreateInBatches(findings, 100).Error; err != nil {
				return err
			}
		}
		return tx.Model(&VulnScan{}).Where("id = ?", scan.ID).Updates(map[string]any{
			"finished_at": now, "status": "done", "step": "",
			"component_count": len(comps), "high_count": high, "med_count": med, "low_count": low,
			"osv_ok": osvOK, "osv_attempted": osvAttempted, "summary": aiSummary, "error": "",
		}).Error
	})
	if err != nil {
		slog.Error("扫描结果落库失败，扫描不标 done（可重试）", "scan", scan.ID, "err", err)
		return
	}
	slog.Info("漏洞扫描完成", "scan", scan.ID, "components", len(comps), "findings", len(findings))
	m.pruneHistory(20)
}

func (m *Module) failScan(scan *VulnScan, msg string) {
	now := time.Now()
	m.db.Model(&VulnScan{}).Where("id = ?", scan.ID).Updates(map[string]any{
		"finished_at": now, "status": "failed", "step": "", "error": msg})
}

// pruneHistory 仅保留最近 N 次扫描（连带删除对应发现）。
func (m *Module) pruneHistory(keep int) {
	var ids []uint
	m.db.Model(&VulnScan{}).Order("id DESC").Offset(keep).Limit(200).Pluck("id", &ids)
	if len(ids) == 0 {
		return
	}
	// OBS-08：发现表按 scan_id 关联删除（原误用发现自身主键 id，会误删其他扫描的
	// 发现并留下孤儿）；两表删除同事务，任一失败整体回滚不产生半清状态。
	_ = m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("scan_id IN ?", ids).Delete(&VulnFinding{}).Error; err != nil {
			return err
		}
		return tx.Where("id IN ?", ids).Delete(&VulnScan{}).Error
	})
}

// matchOSV 对系统包批量做 OSV 单包查询，按组件聚合为发现行。
func (m *Module) matchOSV(pkgs []component) ([]VulnFinding, error) {
	queries := make([]osvQuery, len(pkgs))
	for i, p := range pkgs {
		queries[i] = osvQuery{Package: osvPkg{Name: p.Name, Ecosystem: p.Ecosystem}, Version: p.Version}
	}
	results, err := osvScan(queries)
	if err != nil {
		return nil, err
	}
	findings := []VulnFinding{}
	for i, vulns := range results {
		if len(vulns) == 0 {
			continue
		}
		if f := aggregatePackage(pkgs[i], vulns); f != nil {
			findings = append(findings, *f)
		}
	}
	return findings, nil
}

// cveHit 单个 CVE 命中（聚合排序用）。
type cveHit struct {
	cve   string
	sev   string
	score float64
	title string
}

// aggregatePackage 把一个包的全部 OSV 漏洞聚合成一条发现（按最高严重度定级，编号截断保存）。
func aggregatePackage(comp component, vulns []osvVuln) *VulnFinding {
	seen := map[string]bool{}
	hits := []cveHit{}
	for _, v := range vulns {
		cve := vulnCVE(v)
		if cve == "" || seen[cve] {
			continue // 纯 USN/RHSA 无 CVE 编号的记录并入同包统计无意义，跳过
		}
		seen[cve] = true
		sev, score := vulnSev(v)
		title := strings.TrimSpace(v.Summary)
		if title == "" {
			title = v.ID
		}
		hits = append(hits, cveHit{cve: cve, sev: sev, score: score, title: title})
	}
	if len(hits) == 0 {
		return nil
	}
	sort.Slice(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].cve > hits[b].cve // 同分取较新年份
	})
	worst := hits[0]
	ids := make([]string, 0, len(hits))
	var highC, medC, lowC int
	for _, h := range hits {
		ids = append(ids, h.cve)
		switch h.sev {
		case "high":
			highC++
		case "medium":
			medC++
		default:
			lowC++
		}
	}
	if len(ids) > osvMaxCVEs {
		ids = ids[:osvMaxCVEs]
	}
	return &VulnFinding{
		Component: comp.Name, Kind: comp.Kind, Version: comp.Version, Ecosystem: comp.Ecosystem,
		CVEIDs: strings.Join(ids, ","), Severity: worst.sev, CVSS: worst.score,
		Title: truncate(worst.title, 240), Source: "osv",
		Note: fmt.Sprintf("共命中 %d 个 CVE（高危 %d / 中危 %d / 低危 %d）", len(hits), highC, medC, lowC),
	}
}

// ---- AI 分析 ----

// aiAnalyze 调用配置的 AI：补全 OSV 覆盖不到的组件风险 + 生成中文报告。
// 组件分批并行调用（单次大 prompt 会触发思维链模型海量推理 token，实测 300s 都生成不完；
// 每批独立小调用 30-90s 内可完成），最后单独一次调用生成总结报告。
// 返回（报告文本，新增发现列表，附加说明，错误）。AI 发现要求必须带 CVE 编号（防幻觉守门）。
func (m *Module) aiAnalyze(ctx context.Context, info *osInfo, comps []component, osvFindings []VulnFinding) (string, []VulnFinding, []string, error) {
	cfg := ai.Load(m.db)
	notes := []string{}

	os := "未知发行版（无法读取 /etc/os-release）"
	if info != nil && info.Pretty != "" {
		os = info.Pretty
		if info.Ecosystem == "" {
			os += "（OSV 数据库未覆盖该发行版）"
		}
	}

	osvBrief := make([]string, 0, len(osvFindings))
	osvCVEs := map[string]bool{}
	for _, f := range osvFindings {
		for _, cve := range strings.Split(f.CVEIDs, ",") {
			osvCVEs[cve] = true
		}
		osvBrief = append(osvBrief, fmt.Sprintf("- %s %s | 严重度 %s | %s",
			f.Component, f.Version, f.Severity, f.Note))
	}
	if len(osvBrief) == 0 {
		osvBrief = []string{"（本轮 OSV 无匹配结果或数据源不可用）"}
	}
	if len(osvBrief) > 20 {
		osvBrief = osvBrief[:20]
	}

	// 分批并行：每批 8 个组件（思维链模型对真实组件的逐项推理很重，批越大越容易撞超时；
	// 小批并行让最慢批的生成时间可控，单批失败仅跳过不拖垮整体）
	const batchSize = 8
	notable := notableForAI(comps, 60)
	batches := [][]component{}
	for i := 0; i < len(notable); i += batchSize {
		end := i + batchSize
		if end > len(notable) {
			end = len(notable)
		}
		batches = append(batches, notable[i:end])
	}
	if len(batches) == 0 {
		batches = [][]component{{}}
	}

	type batchRes struct {
		idx      int
		comps    []component
		findings []VulnFinding
		err      error
	}
	resCh := make(chan batchRes, len(batches))
	// 并发上限：Token Plan 等免费通道并发/频率限制低，全量并行会触发 429 限流
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for bi, batch := range batches {
		wg.Add(1)
		go func(bi int, batch []component) {
			defer wg.Done()
			// OBS-09：获取并发槽监听扫描总 ctx——总超时/取消后不再排队执行
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				resCh <- batchRes{idx: bi, comps: batch, err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			call := func() ([]VulnFinding, error) {
				// 批级超时：独立于扫描整体 ctx 的时长（单批失败不拖垮其他批），
				// 但派生自总 ctx——整体取消时进行中的批次同步终止。
				bctx, cancel := context.WithTimeout(ctx, time.Duration(cfg.TimeoutSec)*time.Second)
				defer cancel()
				return m.aiBatch(bctx, cfg, os, batch)
			}
			fs, berr := call()
			// 429 限流按指数退避重试（15s/30s），非限流错误仅快速重试一次
			for attempt := 0; berr != nil && attempt < 2; attempt++ {
				backoff := 3 * time.Second
				if ai.IsRateLimited(berr) {
					backoff = time.Duration(15*(attempt+1)) * time.Second
				}
				slog.Warn("AI 分批调用失败，退避重试", "batch", bi+1, "backoff", backoff.String(), "err", berr)
				select {
				case <-time.After(backoff):
				case <-ctx.Done(): // 扫描整体终止
					resCh <- batchRes{idx: bi, comps: batch, err: ctx.Err()}
					return
				}
				fs, berr = call()
			}
			if berr != nil {
				slog.Warn("AI 分批调用重试后仍失败", "batch", bi+1, "comps", len(batch), "err", berr)
			}
			resCh <- batchRes{idx: bi, comps: batch, findings: fs, err: berr}
		}(bi, batch)
	}
	wg.Wait()
	close(resCh)

	findings := []VulnFinding{}
	batchErrs := []string{}
	skippedComps := []string{}
	for r := range resCh {
		if r.err != nil {
			compNames := make([]string, 0, len(r.comps))
			for _, c := range r.comps {
				compNames = append(compNames, c.Name)
			}
			batchErrs = append(batchErrs, fmt.Sprintf("批%v（%s）: %s", r.idx+1, compNames[0]+"等"+fmt.Sprint(len(r.comps))+"个", truncate(errStr(r.err), 120)))
			skippedComps = append(skippedComps, compNames...)
			continue
		}
		findings = append(findings, r.findings...)
	}
	if len(batchErrs) == len(batches) {
		return "", nil, notes, fmt.Errorf("全部分批（%d）调用失败（首个错误: %s）", len(batches), batchErrs[0])
	}
	if len(batchErrs) > 0 {
		notes = append(notes, fmt.Sprintf("AI 分批分析中 %d/%d 批失败已跳过（含重试；可重新扫描补全）。失败详情：%s。未分析到的组件：%s",
			len(batchErrs), len(batches), strings.Join(batchErrs, "；"), truncate(strings.Join(skippedComps, "、"), 200)))
	}

	// 总结报告单独调用（输入仅为 OSV 摘要 + AI 发现概览，生成快）
	overview := make([]string, 0, len(findings))
	for _, f := range findings {
		overview = append(overview, fmt.Sprintf("- %s %s（%s）：%s", f.Component, f.Version, f.Severity, f.Title))
	}
	if len(overview) == 0 {
		overview = []string{"（AI 分批分析未新增发现）"}
	}
	if len(overview) > 15 {
		overview = overview[:15]
	}
	summaryUser := fmt.Sprintf(`基于以下信息写一段 200 字以内的中文设备安全风险总报告：整体评价一句、最需优先处理的问题 Top3-5（带组件名）、修复路线一句。不要罗列 CVE 编号。
注意：Debian/RHEL 系发行版对低优先级 CVE 不回补丁——组件已是仓库最新版本时 OSV 仍会命中这些 CVE，属发行版策略而非未修复，报告中如涉及请向用户说明，避免误导为「升级无效」。
设备：%s
OSV 确定性匹配摘要：
%s
AI 补充发现概览：
%s
严格输出 JSON：{"summary":"..."}`,
		os, strings.Join(osvBrief, "\n"), strings.Join(overview, "\n"))
	summaryOut, serr := cfg.Chat(ctx, "你是资深服务器安全分析师。你必须严格输出 JSON，不得输出 JSON 之外的任何文本。", summaryUser, true)
	aiSummary := ""
	if serr == nil {
		var sp struct {
			Summary string `json:"summary"`
		}
		if json.Unmarshal([]byte(ai.ExtractJSON(summaryOut)), &sp) == nil && strings.TrimSpace(sp.Summary) != "" {
			aiSummary = strings.TrimSpace(sp.Summary)
		}
	}
	if aiSummary == "" {
		aiSummary = "AI 总结报告生成失败，以下为确定性摘要。"
		notes = append(notes, "AI 总结调用失败："+errStr(serr))
	}
	return aiSummary, findings, notes, nil
}

// aiBatch 单批组件分析调用。
func (m *Module) aiBatch(ctx context.Context, cfg ai.Config, os string, batch []component) ([]VulnFinding, error) {
	batchJSON, _ := json.Marshal(batch)
	user := fmt.Sprintf(`你是服务器安全分析师。分析下列设备组件（JSON 数组）是否存在已知漏洞，补充 OSV 数据库覆盖不到的部分（内核/OpenSSH/glibc/OpenSSL/EOL 状态/Docker 镜像 tag 过期/应用版本风险）。
设备：%s
组件：%s
要求：1. 仅报告有把握的真实漏洞，cve_ids 必须是真实 CVE 编号（CVE-YYYY-NNNNN 格式），严禁编造。2. severity 取值 high/medium/low，note 写利用条件与暴露面，fix 给具体修复建议。3. findings 最多 3 条，无把握宁漏报不误报，可为空数组。4. 严格输出 JSON：{"findings":[{"component":"...","kind":"kernel|service|library|docker_image|app|runtime|panel|system_pkg","version":"...","cve_ids":"CVE-xxxx","severity":"high|medium|low","title":"...","note":"...","fix":"..."}]}`,
		os, string(batchJSON))
	out, err := cfg.Chat(ctx, "你是服务器安全分析师。你必须严格输出 JSON，不得输出 JSON 之外的任何文本。", user, true)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Findings []struct {
			Component string `json:"component"`
			Kind      string `json:"kind"`
			Version   string `json:"version"`
			CVEIDs    string `json:"cve_ids"`
			Severity  string `json:"severity"`
			Title     string `json:"title"`
			Note      string `json:"note"`
			Fix       string `json:"fix"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(ai.ExtractJSON(out)), &parsed); err != nil {
		return nil, fmt.Errorf("AI 输出解析失败: %w", err)
	}
	findings := []VulnFinding{}
	for _, f := range parsed.Findings {
		if !cveAnyRe.MatchString(f.CVEIDs) {
			continue // 无 CVE 编号的 AI 结论不予入库（防幻觉）
		}
		sev := strings.ToLower(f.Severity)
		if sev != "high" && sev != "medium" && sev != "low" {
			sev = "medium"
		}
		findings = append(findings, VulnFinding{
			Component: truncate(strings.TrimSpace(f.Component), 120),
			Kind:      f.Kind, Version: truncate(f.Version, 120),
			CVEIDs:   truncate(strings.TrimSpace(f.CVEIDs), 500),
			Severity: sev, Title: truncate(strings.TrimSpace(f.Title), 240),
			Source: "ai", Note: f.Note, Fix: f.Fix,
		})
	}
	return findings, nil
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

var cveAnyRe = regexp.MustCompile(`CVE-\d{4}-\d{4,}`)

// basicSummary 无 AI 时的确定性中文摘要。
func (m *Module) basicSummary(info *osInfo, compCount int, osvOK, osvAttempted bool, findings []VulnFinding, notes []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "本轮共盘点 %d 个组件", compCount)
	if info != nil && info.Pretty != "" {
		fmt.Fprintf(&b, "（%s）", info.Pretty)
	}
	fmt.Fprintf(&b, "，命中 %d 条漏洞发现。", len(findings))
	if !osvOK {
		if osvAttempted {
			b.WriteString("OSV 数据源本轮不可用，系统包确定性匹配未完成。")
		} else {
			b.WriteString("本机无可进行 OSV 确定性匹配的系统包（未覆盖的发行版或非 Linux 环境）。")
		}
	}
	highs := []VulnFinding{}
	for _, f := range findings {
		if f.Severity == "high" {
			highs = append(highs, f)
		}
	}
	if len(highs) > 0 {
		b.WriteString("\n\n高危组件：")
		for i, f := range highs {
			if i >= 8 {
				fmt.Fprintf(&b, "\n- …等共 %d 个高危组件", len(highs))
				break
			}
			fmt.Fprintf(&b, "\n- %s %s（%s）", f.Component, f.Version, f.CVEIDs)
		}
	}
	if len(notes) > 0 {
		b.WriteString("\n\n" + strings.Join(notes, "\n"))
	}
	return b.String()
}

// ---- 自动扫描调度 ----

func (m *Module) loadCfg() ScanCfg {
	cfg := ScanCfg{Freq: "daily", Hour: 3}
	if raw := core.GetSetting(m.db, core.KVulnScanCfg); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.Freq != "daily" && cfg.Freq != "weekly" {
		cfg.Freq = "daily"
	}
	if cfg.Hour < 0 || cfg.Hour > 23 {
		cfg.Hour = 3
	}
	if cfg.Weekday < 0 || cfg.Weekday > 6 {
		cfg.Weekday = 0
	}
	return cfg
}

func (m *Module) saveCfg(cfg ScanCfg) error {
	b, _ := json.Marshal(cfg)
	return core.SetSetting(m.db, core.KVulnScanCfg, string(b))
}

// autoDue 判断当前时刻是否到达自动扫描时间（错过窗口在同小时内补跑）。
func (m *Module) autoDue(now time.Time) bool {
	cfg := m.loadCfg()
	if !cfg.Enabled || now.Hour() < cfg.Hour {
		return false
	}
	var last time.Time
	if cfg.LastAuto != "" {
		if t, err := time.Parse(time.RFC3339, cfg.LastAuto); err == nil {
			last = t
		}
	}
	if cfg.Freq == "weekly" {
		if y1, w1 := last.ISOWeek(); y1 == now.Year() {
			if _, w2 := now.ISOWeek(); w1 == w2 {
				return false // 本周已跑
			}
		}
		return int(now.Weekday()) == cfg.Weekday
	}
	y1, m1, d1 := last.Date()
	y2, m2, d2 := now.Date()
	return !(y1 == y2 && m1 == m2 && d1 == d2) // 今日未跑
}

func (m *Module) autoLoop() {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		if !m.autoDue(time.Now()) || !m.tryStart() {
			continue
		}
		cfg := m.loadCfg()
		cfg.LastAuto = time.Now().Format(time.RFC3339)
		_ = m.saveCfg(cfg)
		scan := &VulnScan{StartedAt: time.Now(), Status: "running", Step: "自动扫描启动中"}
		m.db.Create(scan)
		slog.Info("定时漏洞扫描启动", "scan", scan.ID)
		go m.execute(scan)
	}
}

// ---- Handlers ----

// latestDoneScanId 最近一次完成的扫描（无则取最近一条，供轮询场景）。
func (m *Module) latestScanID() uint {
	var scan VulnScan
	if err := m.db.Where("status = ?", "done").Order("id DESC").First(&scan).Error; err == nil {
		return scan.ID
	}
	var any VulnScan
	if err := m.db.Order("id DESC").First(&any).Error; err == nil {
		return any.ID
	}
	return 0
}

func (m *Module) summary(c *gin.Context) {
	var scan VulnScan
	err := m.db.Order("id DESC").First(&scan).Error
	var data gin.H
	if err != nil {
		data = gin.H{"scan": nil, "ai_ready": ai.Load(m.db).Ready()}
	} else {
		data = gin.H{"scan": scan, "ai_ready": ai.Load(m.db).Ready()}
	}
	core.OK(c, data)
}

func (m *Module) status(c *gin.Context) {
	var scan VulnScan
	if err := m.db.Order("id DESC").First(&scan).Error; err != nil {
		core.OK(c, gin.H{"status": "none"})
		return
	}
	core.OK(c, gin.H{"status": scan.Status, "step": scan.Step, "scan_id": scan.ID,
		"error": scan.Error, "started_at": scan.StartedAt})
}

func (m *Module) findings(c *gin.Context) {
	scanID := uint(0)
	if v := c.Query("scan_id"); v != "" {
		id, _ := strconv.Atoi(v)
		scanID = uint(id)
	}
	if scanID == 0 {
		scanID = m.latestScanID()
	}
	q := m.db.Where("scan_id = ?", scanID)
	if sev := c.Query("severity"); sev != "" {
		q = q.Where("severity = ?", sev)
	}
	if c.Query("ignored") != "1" {
		q = q.Where("ignored = ?", false)
	}
	rows := []VulnFinding{}
	q.Order("CASE severity WHEN 'high' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END, cvss DESC").Find(&rows)
	core.OK(c, gin.H{"scan_id": scanID, "rows": rows})
}

func (m *Module) history(c *gin.Context) {
	rows := []VulnScan{}
	m.db.Order("id DESC").Limit(20).Find(&rows)
	core.OK(c, gin.H{"rows": rows})
}

func (m *Module) run(c *gin.Context) {
	if !m.tryStart() {
		core.Err(c, 409, "已有扫描任务进行中，请稍候")
		return
	}
	scan := &VulnScan{StartedAt: time.Now(), Status: "running", Step: "排队中"}
	if err := m.db.Create(scan).Error; err != nil {
		m.finishLock()
		core.Err(c, 500, "创建扫描任务失败: "+err.Error())
		return
	}
	go m.execute(scan)
	core.OK(c, gin.H{"scan_id": scan.ID})
}

func (m *Module) ignoreFinding(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var body struct {
		Ignored *bool `json:"ignored"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Ignored == nil {
		core.BindErr(c, fmt.Errorf("需要 ignored 布尔字段"))
		return
	}
	res := m.db.Model(&VulnFinding{}).Where("id = ?", id).Update("ignored", *body.Ignored)
	if res.Error != nil {
		core.Err(c, 500, "更新失败: "+res.Error.Error())
		return
	}
	if res.RowsAffected == 0 {
		core.Err(c, 404, "发现条目不存在")
		return
	}
	core.OK(c, gin.H{"ignored": *body.Ignored})
}

func (m *Module) getConfig(c *gin.Context) {
	core.OK(c, gin.H{
		"ai":      ai.Masked(ai.Load(m.db)),
		"auto":    m.loadCfg(),
		"presets": ai.Presets,
	})
}

func (m *Module) putConfig(c *gin.Context) {
	var body struct {
		AI *struct {
			Enabled    bool    `json:"enabled"`
			Preset     string  `json:"preset"`
			BaseURL    string  `json:"base_url"`
			APIKey     *string `json:"api_key"` // nil 或空串 = 不变更旧密钥
			Model      string  `json:"model"`
			TimeoutSec int     `json:"timeout_sec"`
		} `json:"ai"`
		Auto *ScanCfg `json:"auto"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		core.BindErr(c, err)
		return
	}
	if body.AI != nil {
		cfg := ai.Load(m.db)
		cfg.Enabled = body.AI.Enabled
		cfg.Preset = body.AI.Preset
		cfg.BaseURL = strings.TrimSpace(body.AI.BaseURL)
		cfg.Model = strings.TrimSpace(body.AI.Model)
		if body.AI.TimeoutSec > 0 {
			cfg.TimeoutSec = body.AI.TimeoutSec
		}
		if body.AI.APIKey != nil && *body.AI.APIKey != "" {
			cfg.APIKey = strings.TrimSpace(*body.AI.APIKey)
		}
		if err := ai.Save(m.db, cfg); err != nil {
			core.Err(c, 500, "保存 AI 配置失败: "+err.Error())
			return
		}
	}
	if body.Auto != nil {
		cfg := *body.Auto
		if cfg.Freq != "daily" && cfg.Freq != "weekly" {
			core.Err(c, 400, "freq 仅支持 daily/weekly")
			return
		}
		if cfg.Hour < 0 || cfg.Hour > 23 || cfg.Weekday < 0 || cfg.Weekday > 6 {
			core.Err(c, 400, "hour 取值 0-23，weekday 取值 0-6")
			return
		}
		old := m.loadCfg()
		cfg.LastAuto = old.LastAuto // 手动修改配置不重置自动扫描节奏
		if err := m.saveCfg(cfg); err != nil {
			core.Err(c, 500, "保存自动扫描配置失败: "+err.Error())
			return
		}
	}
	core.OK(c, gin.H{"ok": true})
}

// aiTest 用「传入值或已存配置」测试 AI 连通性。
func (m *Module) aiTest(c *gin.Context) {
	cfg := ai.Load(m.db)
	var body struct {
		Preset  string  `json:"preset"`
		BaseURL string  `json:"base_url"`
		APIKey  *string `json:"api_key"` // nil/空 = 用已存密钥
		Model   string  `json:"model"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.BaseURL != "" {
		cfg.BaseURL = strings.TrimSpace(body.BaseURL)
	}
	if body.Model != "" {
		cfg.Model = strings.TrimSpace(body.Model)
	}
	if body.Preset != "" {
		cfg.Preset = body.Preset
	}
	if body.APIKey != nil && *body.APIKey != "" {
		cfg.APIKey = strings.TrimSpace(*body.APIKey)
	}
	cfg.Enabled = true
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cfg.Test(ctx); err != nil {
		core.Err(c, 500, "AI 连通性测试失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true, "model": cfg.Model})
}

func (m *Module) osvTest(c *gin.Context) {
	ms, err := osvTest()
	if err != nil {
		core.Err(c, 500, "OSV 数据源测试失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"ok": true, "latency_ms": ms})
}
