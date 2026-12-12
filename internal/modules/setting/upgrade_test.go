package setting

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// 进度状态机：互斥抢占、下载计数映射、总量未知、失败与终态。
func TestUpgradeProgressState(t *testing.T) {
	var p upgradeProgressState

	// 互斥：第二次抢占必须失败
	if !p.tryStart() {
		t.Fatal("首次 tryStart 应成功")
	}
	if p.tryStart() {
		t.Fatal("运行中 tryStart 应被拒绝")
	}

	// 下载计数映射到 0~95
	p.setTotal(1000)
	p.addDownloaded(500)
	if p.downloaded != 500 || p.percent != 47 { // 500*95/1000
		t.Fatalf("downloaded=%d percent=%d，期望 500/47", p.downloaded, p.percent)
	}
	p.addDownloaded(1000) // 超过总量：封顶 95
	if p.percent != 95 {
		t.Fatalf("超量下载 percent=%d，期望封顶 95", p.percent)
	}

	// 总量未知：percent=-1（前端改展示字节量）
	var q upgradeProgressState
	q.tryStart()
	q.setTotal(0)
	q.addDownloaded(2048)
	if q.percent != -1 {
		t.Fatalf("未知总量 percent=%d，期望 -1", q.percent)
	}

	// 失败：running 复位、stage=error；失败后可再次抢占
	var r upgradeProgressState
	r.tryStart()
	r.fail("SHA256 校验失败")
	if r.running || r.stage != "error" || r.err == "" {
		t.Fatalf("fail 后状态异常: running=%v stage=%s err=%q", r.running, r.stage, r.err)
	}
	if !r.tryStart() {
		t.Fatal("失败后 tryStart 应可重新开始")
	}

	// 终态：restart 置满进度并复位 running
	var s upgradeProgressState
	s.tryStart()
	s.finish("restart", "正在重启面板…")
	if s.running || s.stage != "restart" || s.percent != 100 {
		t.Fatalf("finish 后状态异常: running=%v stage=%s percent=%d", s.running, s.stage, s.percent)
	}
}

// GET /upgrade/progress 返回当前进度快照。
func TestUpgradeProgressHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{}
	m.upProgress.tryStart()
	m.upProgress.set("verify", 96, "校验 SHA256…")
	m.upProgress.setTotal(2048)
	m.upProgress.addDownloaded(1024)

	router := gin.New()
	router.GET("/api/setting/upgrade/progress", m.upgradeProgress)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/setting/upgrade/progress", nil))

	body := rec.Body.String()
	for _, want := range []string{`"stage":"verify"`, `"percent":47`, `"downloaded":1024`, `"total":2048`, `"running":true`} {
		if !strings.Contains(body, want) {
			t.Fatalf("progress 响应缺少 %s: %s", want, body)
		}
	}
}

// upgradeApply 受理校验：缺哈希 / 非 HTTPS / 任务互斥；校验失败不得占用任务槽。
func TestUpgradeApplyValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := &Module{}
	router := gin.New()
	router.POST("/api/setting/upgrade/apply", m.upgradeApply)

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/setting/upgrade/apply", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	// 缺 SHA256（B11）→ 拒绝且不占用任务槽
	if rec := post(`{"urls":["https://example.com/panel.gz"]}`); !strings.Contains(rec.Body.String(), "SHA256") {
		t.Fatalf("缺哈希应被拒绝: %s", rec.Body.String())
	}
	if !m.upProgress.tryStart() {
		t.Fatal("被拒请求不应占用升级任务槽")
	}
	m.upProgress.mu.Lock()
	m.upProgress.running = false
	m.upProgress.mu.Unlock()

	// 非 HTTPS 下载地址 → 拒绝（防明文信道投递二进制）
	if rec := post(`{"urls":["http://example.com/panel.gz"],"sha256":"abc"}`); !strings.Contains(rec.Body.String(), "HTTPS") {
		t.Fatalf("http 地址应被拒绝: %s", rec.Body.String())
	}

	// 任务运行中 → 409
	if !m.upProgress.tryStart() {
		t.Fatal("前置 tryStart 应成功")
	}
	if rec := post(`{"urls":["https://example.com/panel.gz"],"sha256":"abc"}`); !strings.Contains(rec.Body.String(), "已有升级任务") {
		t.Fatalf("任务运行中应返回 409 提示: %s", rec.Body.String())
	}
}
// 升级残留清理：面板内升级备份/半成品与 install.sh 带时间戳备份全删，
// 真身保留；临时目录陈旧下载残留删、新近残留保留；幂等（重复执行不误删）。
func TestCleanupUpgradeResiduals(t *testing.T) {
	dir, tmp := t.TempDir(), t.TempDir()
	exe := filepath.Join(dir, "clupanel")
	// 更名迁移兼容：旧品牌 hanyuxin.bak-* / hanyuxin-upgrade-* 残留一并清理
	residuals := []string{
		"clupanel.bak", "clupanel.new", "clupanel.bak-20260101120000", "clupanel.bak-20260202130000",
		"hanyuxin.bak-20260101000000", "hanyuxin.bak-20260202000000",
	}
	for _, f := range append([]string{"clupanel"}, residuals...) {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("binary"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cleanupUpgradeResiduals(dir, "clupanel", tmp)

	// 真身必须保留，残留全删
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("二进制真身被误删: %v", err)
	}
	for _, f := range residuals {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Fatalf("升级残留未清理: %s", f)
		}
	}

	// 临时目录下载残留：mtime 超 24h 删，新近（进行中任务）保留
	oldTmp := filepath.Join(tmp, "clupanel-upgrade-old")
	newTmp := filepath.Join(tmp, "clupanel-upgrade-new")
	legacyTmp := filepath.Join(tmp, "hanyuxin-upgrade-old") // 旧品牌残留同样清理
	for _, p := range []string{oldTmp, newTmp, legacyTmp} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stale := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(oldTmp, stale, stale); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(legacyTmp, stale, stale); err != nil {
		t.Fatal(err)
	}
	cleanupUpgradeResiduals(dir, "clupanel", tmp)
	if _, err := os.Stat(oldTmp); !os.IsNotExist(err) {
		t.Fatal("陈旧下载临时文件应被清理")
	}
	if _, err := os.Stat(legacyTmp); !os.IsNotExist(err) {
		t.Fatal("旧品牌下载临时文件应被清理")
	}
	if _, err := os.Stat(newTmp); err != nil {
		t.Fatal("新近下载临时文件不应被清理（可能正在进行升级）")
	}

	// 幂等：重复执行不报错、不再误删真身
	cleanupUpgradeResiduals(dir, "clupanel", tmp)
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("幂等重复清理误删真身: %v", err)
	}
}