package vulnscan

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type osvTransport func(*http.Request) (*http.Response, error)

func (f osvTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOSVScanMappingAndFailures(t *testing.T) {
	cases := []struct {
		name    string
		inputs  []string
		want    []string
		wantErr bool
	}{
		{"adjacent", []string{"A", "A", "B"}, []string{"A", "A", "B"}, false},
		{"non-adjacent", []string{"A", "B", "A", "C", "B"}, []string{"A", "B", "A", "C", "B"}, false},
		{"empty-and-failed", []string{"empty", "http-error", "empty", "bad-json", "timeout", "http-error"}, []string{"empty", "failed", "empty", "failed", "failed", "failed"}, false},
		{"partial", []string{"A", "http-error", "B", "A", "http-error", "empty"}, []string{"A", "failed", "B", "A", "failed", "empty"}, false},
		{"all-empty", []string{"empty", "empty"}, []string{"empty", "empty"}, false},
		{"probe-failed", []string{"http-error", "A"}, nil, true},
		{"no-queries", nil, []string{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			old := osvHTTPClient
			osvHTTPClient = &http.Client{Transport: osvTransport(func(r *http.Request) (*http.Response, error) {
				var q osvQuery
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
					return nil, err
				}
				name := q.Package.Name
				mu.Lock()
				counts[name]++
				mu.Unlock()
				status, body := 200, `{"vulns":[{"id":"`+name+`"}]}`
				switch name {
				case "empty":
					body = `{}`
				case "http-error":
					status, body = 503, `unavailable`
				case "bad-json":
					body = `{invalid`
				case "timeout":
					return nil, context.DeadlineExceeded
				}
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			t.Cleanup(func() { osvHTTPClient = old })
			var queries []osvQuery
			for _, name := range tc.inputs {
				queries = append(queries, osvQuery{Package: osvPkg{Name: name, Ecosystem: "Debian:12"}, Version: "1"})
			}
			results, err := osvScan(queries)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error: %v", err)
			}
			if !tc.wantErr {
				got := make([]string, len(results))
				for i, vulns := range results {
					switch {
					case vulns == nil:
						got[i] = "failed"
					case len(vulns) == 0:
						got[i] = "empty"
					default:
						got[i] = vulns[0].ID
					}
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
			wantCounts := map[string]int{}
			for _, name := range tc.inputs {
				wantCounts[name] = 1
				if tc.wantErr {
					break
				}
			}
			if !reflect.DeepEqual(counts, wantCounts) {
				t.Fatalf("requests: %v want %v (probe must not be repeated)", counts, wantCounts)
			}
		})
	}
}

func TestOSVScanDedupeUsesFullQuery(t *testing.T) {
	old := osvHTTPClient
	osvHTTPClient = &http.Client{Transport: osvTransport(func(r *http.Request) (*http.Response, error) {
		var q osvQuery
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			return nil, err
		}
		data, _ := json.Marshal(map[string]any{"vulns": []osvVuln{{ID: q.Package.Ecosystem + "/" + q.Version}}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(data))), Request: r}, nil
	})}
	t.Cleanup(func() { osvHTTPClient = old })
	queries := []osvQuery{
		{Package: osvPkg{Name: "pkg", Ecosystem: "Debian:12"}, Version: "1"},
		{Package: osvPkg{Name: "pkg", Ecosystem: "Debian:12"}, Version: "2"},
		{Package: osvPkg{Name: "pkg", Ecosystem: "Debian:13"}, Version: "1"},
	}
	results, err := osvScan(queries)
	if err != nil {
		t.Fatal(err)
	}
	for i, q := range queries {
		if len(results[i]) != 1 || results[i][0].ID != q.Package.Ecosystem+"/"+q.Version {
			t.Fatalf("result %d: %v", i, results[i])
		}
	}
}

// 已知官方示例分数验证 CVSS v3.1 基础分计算。
func TestCVSSBaseScore(t *testing.T) {
	cases := []struct {
		vector string
		want   float64
	}{
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", 9.8},
		{"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H", 10.0},
		{"CVSS:3.1/AV:N/AC:H/PR:L/UI:R/S:U/C:L/I:N/A:N", 2.6},
		{"CVSS:3.1/AV:P/AC:H/PR:H/UI:R/S:U/C:N/I:N/A:N", 0}, // 影响全无 → 0
		{"not-a-vector", 0},
		{"CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", 0}, // 非法指标
	}
	for _, c := range cases {
		if got := cvssBaseScore(c.vector); got != c.want {
			t.Errorf("cvssBaseScore(%q) = %v, want %v", c.vector, got, c.want)
		}
	}
}

// OBS-07：severity.score 双口径——向量优先，无向量时接受 0-10 数值；
// 发行版文本评级（low/medium/...）不得被误解析为分数。
func TestVulnScoreNumeric(t *testing.T) {
	cases := []struct {
		name string
		v    osvVuln
		want float64
	}{
		{"向量优先", osvVuln{Severity: []osvSeverity{{Type: "CVSS_V3", Score: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}, {Type: "GHSA", Score: "5.1"}}}, 9.8},
		{"数值口径", osvVuln{Severity: []osvSeverity{{Type: "GHSA", Score: " 7.5 "}}}, 7.5},
		{"越界数值忽略", osvVuln{Severity: []osvSeverity{{Type: "GHSA", Score: "15"}}}, 0},
		{"发行版文本不算分", osvVuln{Severity: []osvSeverity{{Type: "Ubuntu", Score: "medium"}}}, 0},
		{"空条目", osvVuln{}, 0},
	}
	for _, c := range cases {
		if got := vulnScore(c.v); got != c.want {
			t.Errorf("%s: vulnScore = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSevFromScore(t *testing.T) {
	if sevFromScore(9.8) != "high" || sevFromScore(7.0) != "high" ||
		sevFromScore(6.9) != "medium" || sevFromScore(4.0) != "medium" ||
		sevFromScore(3.9) != "low" || sevFromScore(0.1) != "low" {
		t.Fatal("sevFromScore 映射错误")
	}
}

func TestVulnCVE(t *testing.T) {
	if got := vulnCVE(osvVuln{ID: "UBUNTU-CVE-2024-1234"}); got != "CVE-2024-1234" {
		t.Errorf("vulnCVE(id) = %q", got)
	}
	if got := vulnCVE(osvVuln{ID: "USN-5495-2", Aliases: []string{"CVE-2022-1006"}}); got != "CVE-2022-1006" {
		t.Errorf("vulnCVE(alias) = %q", got)
	}
	if got := vulnCVE(osvVuln{ID: "USN-5495-2"}); got != "" {
		t.Errorf("vulnCVE(no-cve) = %q, want empty", got)
	}
}

func TestAggregatePackage(t *testing.T) {
	comp := component{Name: "curl", Kind: "system_pkg", Version: "7.81.0-1", Ecosystem: "Ubuntu:22.04:LTS"}
	vulns := []osvVuln{
		{ID: "U-CVE-2022-1", Aliases: []string{"CVE-2022-1111"}, Severity: []osvSeverity{{Type: "CVSS_V3", Score: "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}}},
		{ID: "U-CVE-2022-2", Aliases: []string{"CVE-2022-2222"}, Severity: []osvSeverity{{Type: "Ubuntu", Score: "low"}}},
		{ID: "U-CVE-2022-3", Aliases: []string{"CVE-2022-1111"}}, // 重复 CVE 应去重
		{ID: "USN-1-1"}, // 无 CVE 编号跳过
	}
	f := aggregatePackage(comp, vulns)
	if f == nil {
		t.Fatal("aggregatePackage 返回 nil")
	}
	if f.Severity != "high" || f.CVSS != 9.8 {
		t.Errorf("severity=%s cvss=%v, want high/9.8", f.Severity, f.CVSS)
	}
	if f.Note != "共命中 2 个 CVE（高危 1 / 中危 0 / 低危 1）" {
		t.Errorf("note = %q", f.Note)
	}
	if f.Source != "osv" || f.Component != "curl" || f.Ecosystem != "Ubuntu:22.04:LTS" {
		t.Errorf("字段错误: %+v", f)
	}
}

func TestOsvEcosystem(t *testing.T) {
	cases := []struct {
		id, ver, want string
	}{
		{"ubuntu", "22.04", "Ubuntu:22.04:LTS"},
		{"ubuntu", "23.10", "Ubuntu:23.10"},
		{"debian", "12", "Debian:12"},
		{"alpine", "3.19.1", "Alpine:v3.19"},
		{"rocky", "9.3", "Rocky Linux:9"},
		{"openeuler", "22.03", ""}, // 未覆盖
	}
	for _, c := range cases {
		if got := osvEcosystem(c.id, c.ver); got != c.want {
			t.Errorf("osvEcosystem(%q,%q) = %q, want %q", c.id, c.ver, got, c.want)
		}
	}
}

func TestNotableForAI(t *testing.T) {
	comps := []component{
		{Name: "openssl", Kind: "system_pkg", Version: "3.0.2"},
		{Name: "libnl-3-200", Kind: "system_pkg", Version: "3.5.0"},
		{Name: "nginx", Kind: "app", Version: "1.24"},
	}
	got := notableForAI(comps, 10)
	if len(got) != 2 || got[0].Name != "openssl" || got[1].Name != "nginx" {
		t.Errorf("notableForAI = %+v", got)
	}
}
