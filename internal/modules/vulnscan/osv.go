// osv.go —— OSV.dev CVE 数据源客户端（免 Key，仅 HTTPS 出站）。
// 单包查询 POST /v1/query 返回完整漏洞详情（含 CVSS 向量），按并发池扫描系统包；
// 版本串直接使用发行版包管理器的原始版本（dpkg/rpm 全量版本号与 OSV 数据一致，实测有效）。
package vulnscan

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	osvQueryURL = "https://api.osv.dev/v1/query"
	osvWorkers  = 16 // 并发查询数（OSV 单包查询实测约 0.3-0.8s；真机 528 包 8 并发 68s → 16 并发约 35s）
	osvTimeout  = 20 * time.Second
	osvMaxCVEs  = 40 // 单包聚合 CVE 编号上限
)

// osvHTTPClient 复用连接池：默认 Transport 的 MaxIdleConnsPerHost=2 会让高并发单域名
// 场景反复重建 TLS 握手，显式调大才能吃满并发。
var osvHTTPClient = &http.Client{
	Timeout: osvTimeout,
	Transport: &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	},
}

// osvPkg OSV 查询的包描述。
type osvPkg struct {
	Name      string `json:"name"`
	Ecosystem string `json:"ecosystem"` // 需带版本：Debian:12 / Ubuntu:22.04:LTS / Alpine:v3.19 ...
}

// osvQuery 单包查询请求。
type osvQuery struct {
	Package osvPkg `json:"package"`
	Version string `json:"version"`
}

// osvSeverity OSV 漏洞评级条目（type: CVSS_V3 → 向量；发行版类型 → low/medium/high/...）。
type osvSeverity struct {
	Type  string `json:"type"`
	Score string `json:"score"`
}

// osvVuln 单条漏洞详情（仅取展示所需字段）。
type osvVuln struct {
	ID               string        `json:"id"`
	Aliases          []string      `json:"aliases"`
	Summary          string        `json:"summary"`
	Severity         []osvSeverity `json:"severity"`
	DatabaseSpecific struct {
		Severity string `json:"severity"`
	} `json:"database_specific"`
}

// osvQueryOne 单包查询，返回命中的漏洞列表（无命中返回空切片）。
func osvQueryOne(ctx context.Context, hc *http.Client, q osvQuery) ([]osvVuln, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, osvQueryURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OSV 接口返回 %d: %s", resp.StatusCode, truncate(string(data), 120))
	}
	var out struct {
		Vulns []osvVuln `json:"vulns"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out.Vulns == nil {
		out.Vulns = []osvVuln{} // 成功但无漏洞，与失败项的 nil 区分
	}
	return out.Vulns, nil
}

// osvScan 并发扫描全部查询，按输入顺序返回结果（失败项返回 nil 不中断整体）。
// 相同 name+ecosystem+version 的查询自动去重共享结果（多源组件重复出现时不重复请求）。
// 若首个查询即失败（网络不可达/接口异常），返回错误以便上层整体降级。
func osvScan(queries []osvQuery) ([][]osvVuln, error) {
	out := make([][]osvVuln, len(queries))

	// 去重：相同查询只发一次
	dedupe := map[string]int{} // key -> 唯一查询下标
	idxOf := make([]int, len(queries))
	uniq := []osvQuery{}
	for i, q := range queries {
		key := q.Package.Ecosystem + "\x00" + q.Package.Name + "\x00" + q.Version
		if first, ok := dedupe[key]; ok {
			idxOf[i] = first
		} else {
			dedupe[key] = len(uniq)
			idxOf[i] = len(uniq)
			uniq = append(uniq, q)
		}
	}

	// 唯一查询的结果独立保存，不能写入原始输入数组的前段。
	uniqueResults := make([][]osvVuln, len(uniq))
	if len(uniq) == 0 {
		return out, nil
	}
	// 探测也是第一个查询的结果，复用它，避免重复请求。
	probeCtx, cancel := context.WithTimeout(context.Background(), osvTimeout)
	probe, err := osvQueryOne(probeCtx, osvHTTPClient, uniq[0])
	cancel()
	if err != nil {
		return nil, fmt.Errorf("OSV 数据源不可达: %w", err)
	}
	uniqueResults[0] = probe

	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < osvWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				ctx, cancel := context.WithTimeout(context.Background(), osvTimeout)
				vulns, err := osvQueryOne(ctx, osvHTTPClient, uniq[idx])
				cancel()
				if err == nil {
					uniqueResults[idx] = vulns
				} // 失败保留 nil；成功无漏洞是非 nil 空切片
			}
		}()
	}
	for i := 1; i < len(uniq); i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for i, idx := range idxOf {
		out[i] = uniqueResults[idx]
	}
	return out, nil
}

// osvTest 数据源连通性测试（用一个无害的固定查询验证）。
func osvTest() (int, error) {
	hc := &http.Client{Timeout: osvTimeout}
	ctx, cancel := context.WithTimeout(context.Background(), osvTimeout)
	defer cancel()
	start := time.Now()
	_, err := osvQueryOne(ctx, hc, osvQuery{
		Package: osvPkg{Name: "openssl", Ecosystem: "Debian:12"}, Version: "3.0.11",
	})
	return int(time.Since(start).Milliseconds()), err
}

var cveRe = regexp.MustCompile(`CVE-\d{4}-\d{4,}`)

// vulnCVE 取漏洞的 CVE 编号（id 或 aliases 中的 CVE- 形式；纯 USN/RHSA 无 CVE 时返回空）。
func vulnCVE(v osvVuln) string {
	for _, c := range append([]string{v.ID}, v.Aliases...) {
		if m := cveRe.FindString(c); m != "" {
			return m
		}
	}
	return ""
}

// vulnScore 从 severity 条目解析 CVSS 基础分，双口径（OBS-07）：
//  1. 向量口径（type=CVSS_V3，score=CVSS:3.x/...）——按公式计算基础分；
//  2. 数值口径（部分数据源 score 直接给 0-10 数值）——按数值解析；
//     发行版文本评级（low/medium/...）ParseFloat 失败自然返回 0，不误判。
func vulnScore(v osvVuln) float64 {
	for _, s := range v.Severity {
		if strings.HasPrefix(strings.ToUpper(s.Type), "CVSS") {
			if score := cvssBaseScore(s.Score); score > 0 {
				return score
			}
		}
	}
	for _, s := range v.Severity {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s.Score), 64); err == nil && f > 0 && f <= 10 {
			return f
		}
	}
	return 0
}

// vulnSev 综合定级：优先 CVSS 分数，退回 database_specific / 发行版文本评级。
func vulnSev(v osvVuln) (string, float64) {
	if score := vulnScore(v); score > 0 {
		return sevFromScore(score), score
	}
	low := strings.ToLower(v.DatabaseSpecific.Severity)
	for _, s := range v.Severity {
		if strings.EqualFold(s.Type, "Ubuntu") || strings.EqualFold(s.Type, "Alpine") ||
			strings.EqualFold(s.Type, "Debian") || strings.EqualFold(s.Type, "Rocky") {
			low = strings.ToLower(s.Score)
			break
		}
	}
	switch low {
	case "critical", "high":
		return "high", 0
	case "medium", "moderate":
		return "medium", 0
	case "low":
		return "low", 0
	}
	return "medium", 0 // 无任何评级依据时保守取中
}

// sevFromScore CVSS 分数 → 三级定级（critical 并入 high 展示）。
func sevFromScore(score float64) string {
	switch {
	case score >= 7:
		return "high"
	case score >= 4:
		return "medium"
	default:
		return "low"
	}
}

// cvssBaseScore 计算 CVSS v3.0/3.1 基础分（公式一致）；向量无效返回 0。
func cvssBaseScore(vector string) float64 {
	m := map[string]string{}
	for _, p := range strings.Split(vector, "/") {
		if kv := strings.SplitN(p, ":", 2); len(kv) == 2 {
			m[strings.ToUpper(kv[0])] = strings.ToUpper(kv[1])
		}
	}
	wAV := map[string]float64{"N": 0.85, "L": 0.62, "H": 0.27}
	wAC := map[string]float64{"L": 0.77, "H": 0.44}
	wUI := map[string]float64{"N": 0.85, "R": 0.62}
	wCIA := map[string]float64{"H": 0.56, "L": 0.22, "N": 0}
	av, ok1 := wAV[m["AV"]]
	ac, ok2 := wAC[m["AC"]]
	ui, ok3 := wUI[m["UI"]]
	c, ok4 := wCIA[m["C"]]
	i, ok5 := wCIA[m["I"]]
	a, ok6 := wCIA[m["A"]]
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return 0
	}
	var pr float64
	var okPR bool
	if m["S"] == "C" { // Scope Changed 时 PR 权重不同
		pr, okPR = map[string]float64{"N": 0.85, "L": 0.68, "H": 0.5}[m["PR"]]
	} else {
		pr, okPR = map[string]float64{"N": 0.85, "L": 0.62, "H": 0.27}[m["PR"]]
	}
	if !okPR {
		return 0
	}
	iss := 1 - (1-c)*(1-i)*(1-a)
	var impact float64
	if m["S"] == "C" {
		impact = 7.52*(iss-0.029) - 3.25*math.Pow(iss-0.02, 15)
	} else {
		impact = 6.42 * iss
	}
	if impact <= 0 {
		return 0
	}
	return math.Ceil(math.Min(impact+8.22*av*ac*pr*ui, 10)*10) / 10
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
