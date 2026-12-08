package appstore

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// TestRegisterRefreshAllRoute 新增的商店「刷新」路由不与已有 :id 通配路由冲突
// （gin 在路由注册阶段会 panic，故用一次完整注册来验证）。
func TestRegisterRefreshAllRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api")
	m := &Module{}
	m.Register(api, api, api)
	for _, route := range r.Routes() {
		if route.Method == http.MethodPost && route.Path == "/api/apps/refresh-sources" {
			return
		}
	}
	t.Fatal("未注册 POST /api/apps/refresh-sources")
}

// TestRefreshSourcesForce 手动刷新（force=true）忽略 ETag 304 并强制重新物化脚本目录：
// 仓库脚本文件已更新但 catalog.json 未变时，自动刷新沿用缓存不会覆盖脚本，手动刷新会拉回最新脚本。
func TestRefreshSourcesForce(t *testing.T) {
	const script = "#!/bin/bash\necho from-repo"
	const stale = "#!/bin/bash\necho stale"
	catalog := `[{"key":"repo-script","name":"仓库脚本","kind":"script","script":` + strconv.Quote(script) + `}]`
	var mu sync.Mutex
	fullFetch := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		fullFetch++
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, catalog)
	}))
	defer srv.Close()

	dir := t.TempDir()
	db, err := core.OpenDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	m := New(db, dir)
	m.saveSources([]AppSource{{ID: "s1", Name: "测试源", URL: srv.URL + "/catalog.json", Enabled: true}})

	readScript := func() string {
		b, err := os.ReadFile(filepath.Join(m.scriptPkgDir("repo-script"), "install.sh"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	countFetch := func() int {
		mu.Lock()
		defer mu.Unlock()
		return fullFetch
	}

	sum := m.refreshSources("测试", false)
	if len(sum.Errors) != 0 || sum.Sources != 1 || sum.Apps != 1 {
		t.Fatalf("首次刷新结果异常: %+v", sum)
	}
	if got := readScript(); got != script {
		t.Fatalf("首次刷新未物化脚本: %q", got)
	}

	// 模拟托管脚本内容变旧（对应仓库脚本已 push、清单 ETag 未变）
	if err := os.WriteFile(filepath.Join(m.scriptPkgDir("repo-script"), "install.sh"), []byte(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	before := countFetch()
	m.refreshSources("测试", false)
	if countFetch() != before {
		t.Fatal("自动刷新不应发起全量拉取（应命中 304）")
	}
	if got := readScript(); got != stale {
		t.Fatalf("自动刷新不应覆盖脚本，实际: %q", got)
	}

	sum = m.refreshSources("测试", true)
	if countFetch() != before+1 {
		t.Fatal("手动刷新应忽略 ETag 发起一次全量拉取")
	}
	if len(sum.Errors) != 0 || sum.Apps != 1 {
		t.Fatalf("手动刷新结果异常: %+v", sum)
	}
	if got := readScript(); got != script {
		t.Fatalf("手动刷新应从仓库更新脚本，实际: %q", got)
	}
}

func TestMigrateSourceURLs(t *testing.T) {
	// 旧版单源迁移产物（无内置源）：指向旧默认地址 → 收编为内置源并更名
	list := []AppSource{{ID: "s1", Name: "我的应用源", URL: legacyAppSource, Enabled: true}}
	if !migrateSourceURLs(list) {
		t.Fatal("应发生迁移")
	}
	if !list[0].Builtin || list[0].Name != DefaultSourceName || list[0].URL != DefaultAppSource {
		t.Errorf("收编失败: %+v", list[0])
	}
	// 已有内置源：旧地址自建源仅改址，不收编
	list2 := []AppSource{
		{ID: "b", Name: DefaultSourceName, URL: DefaultAppSource, Enabled: true, Builtin: true},
		{ID: "c", Name: "我的应用源", URL: legacyAppSource, Enabled: true},
	}
	if !migrateSourceURLs(list2) {
		t.Fatal("应发生迁移")
	}
	if !list2[0].Builtin || list2[1].Builtin || list2[1].URL != DefaultAppSource {
		t.Errorf("自建源应仅改址: %+v", list2[1])
	}
	// 内置源地址漂移 → 同步回默认值
	list3 := []AppSource{{ID: "b", Name: DefaultSourceName, URL: "https://old.example/catalog.json", Enabled: true, Builtin: true}}
	if !migrateSourceURLs(list3) || list3[0].URL != DefaultAppSource {
		t.Errorf("内置源应同步默认地址: %+v", list3[0])
	}
	// 无需迁移
	list4 := []AppSource{
		{ID: "b", Name: DefaultSourceName, URL: DefaultAppSource, Enabled: true, Builtin: true},
		{ID: "c", Name: "自建", URL: "https://example.com/catalog.json", Enabled: true},
	}
	if migrateSourceURLs(list4) {
		t.Fatal("无需迁移时不应改动")
	}
}

// TestMaterializeScriptPkg 仓库源同步生成脚本应用本地安装目录：
// 内嵌脚本清单免网络即可物化；托管目录 force 覆盖、用户自建同名包不触碰。
func TestMaterializeScriptPkg(t *testing.T) {
	dir := t.TempDir()
	m := &Module{dataDir: dir}
	def := remoteApp{
		Key: "demo-app", Name: "演示应用", Desc: "演示", Kind: "script", Version: "1.0.0",
		Category: "运维工具", Icon: "🧪",
		Params: []Param{{Key: "port", Label: "端口", Def: "8080"}},
		Script: "#!/bin/bash\necho v1",
	}
	m.syncScriptPkgDirs([]remoteApp{def}, false)
	pkgDir := m.scriptPkgDir("demo-app")
	content, err := os.ReadFile(filepath.Join(pkgDir, "install.sh"))
	if err != nil {
		t.Fatalf("安装目录未生成: %v", err)
	}
	if string(content) != "#!/bin/bash\necho v1" {
		t.Errorf("脚本内容不符: %q", string(content))
	}
	raw, _ := os.ReadFile(filepath.Join(pkgDir, "meta.json"))
	var meta ScriptMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("meta.json 解析失败: %v", err)
	}
	if !meta.Managed || meta.Name != "demo-app" || meta.Title != "演示应用" || meta.Version != "1.0.0" || len(meta.Params) != 1 {
		t.Errorf("托管 meta 不符: %+v", meta)
	}

	// 清单更新（脚本内容变化）→ force 同步覆盖
	def.Script = "#!/bin/bash\necho v2"
	m.syncScriptPkgDirs([]remoteApp{def}, true)
	content, _ = os.ReadFile(filepath.Join(pkgDir, "install.sh"))
	if string(content) != "#!/bin/bash\necho v2" {
		t.Errorf("force 更新未生效: %q", string(content))
	}

	// 用户自建同名包（无 managed 标记）→ force 也不触碰
	userMeta := ScriptMeta{Name: "demo-app", Title: "我的包", Managed: false}
	ub, _ := json.Marshal(userMeta)
	_ = os.WriteFile(filepath.Join(pkgDir, "meta.json"), ub, 0o600)
	_ = os.WriteFile(filepath.Join(pkgDir, "install.sh"), []byte("#!/bin/bash\necho mine"), 0o700)
	m.syncScriptPkgDirs([]remoteApp{def}, true)
	content, _ = os.ReadFile(filepath.Join(pkgDir, "install.sh"))
	if string(content) != "#!/bin/bash\necho mine" {
		t.Errorf("用户自建包不应被覆盖: %q", string(content))
	}
}

func TestParsePanelInfo(t *testing.T) {
	out := []byte(`==> 步骤 1
some normal output
PANEL_INFO_URL=http://1.2.3.4:16723
PANEL_INFO_USER=hanyuxin
PANEL_INFO_PASS=abc123XYZ
  PANEL_INFO_URL=http://5.6.7.8:16723
PANEL_INFO_NOTE=备注不收集
PANEL_INFO_USER=
`)
	info := parsePanelInfo(out)
	if info["URL"] != "http://5.6.7.8:16723" {
		t.Errorf("URL 后值覆盖: %q", info["URL"])
	}
	if info["USER"] != "hanyuxin" {
		t.Errorf("USER 空值不覆盖: %q", info["USER"])
	}
	if info["PASS"] != "abc123XYZ" {
		t.Errorf("PASS: %q", info["PASS"])
	}
	if len(info) != 3 {
		t.Errorf("不应收集 NOTE 等其他标记: %v", info)
	}
	if got := parsePanelInfo([]byte("no markers here")); len(got) != 0 {
		t.Errorf("无标记应返回空: %v", got)
	}
}

func TestParamPorts(t *testing.T) {
	got := paramPorts(map[string]string{"port": "16723", "web_port": "9876", "swap_size": "2048", "root_pass": "x", "interval": "300", "admin_port": "0", "db_port": "99999"})
	want := []string{"16723", "9876"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paramPorts = %v, want %v", got, want)
	}
}

func TestComposeHostPorts(t *testing.T) {
	yaml := `services:
  web:
    image: nginx
    ports:
      - "8088:80"
      - 33061:3306
      - "127.0.0.1:9000:9000"
      - "8080-8090:8080"
      - "53:53/udp"
  x:
    image: y
`
	got := composeHostPorts(yaml)
	want := []string{"8088", "33061", "53"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("composeHostPorts = %v, want %v", got, want)
	}
}

func TestAutoOpenDBSkip(t *testing.T) {
	if opened, _ := autoOpenAppPorts("mysql", "compose", map[string]string{"port": "33061"}, nil, ""); len(opened) != 0 {
		t.Errorf("数据库类应跳过自动放行: %v", opened)
	}
	if opened, _ := autoOpenAppPorts("nginx-pkg", "package", nil, nil, ""); len(opened) != 0 {
		t.Errorf("package 类型不走自动放行: %v", opened)
	}
	// 无端口来源 → 不触发
	if opened, _ := autoOpenAppPorts("hello-test", "script", map[string]string{"note": "x"}, nil, ""); len(opened) != 0 {
		t.Errorf("无端口不应放行: %v", opened)
	}
}

func TestProxyImage(t *testing.T) {
	cases := []struct{ in, want string }{
		{"mysql:8", "docker.m.daocloud.io/library/mysql:8"},
		{"nginx", "docker.m.daocloud.io/library/nginx"},
		{"user/app:1.0", "docker.m.daocloud.io/user/app:1.0"},
		{"docker.io/library/redis:7", "docker.m.daocloud.io/library/redis:7"},
		{"ghcr.io/x/y:2", "docker.m.daocloud.io/ghcr.io/x/y:2"},
		{"localhost:5000/a", "docker.m.daocloud.io/localhost:5000/a"},
		{"registry.example.com:443/a/b", "docker.m.daocloud.io/registry.example.com:443/a/b"},
	}
	for _, c := range cases {
		if got := proxyImage(c.in, "docker.m.daocloud.io"); got != c.want {
			t.Errorf("proxyImage(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestApplyDockerMirror(t *testing.T) {
	yaml := `services:
  db:
    image: mysql:8
    environment:
      MYSQL_ROOT_PASSWORD: "p"
  cache:
    image: redis:7-alpine
`
	want := `services:
  db:
    image: docker.m.daocloud.io/library/mysql:8
    environment:
      MYSQL_ROOT_PASSWORD: "p"
  cache:
    image: docker.m.daocloud.io/library/redis:7-alpine
`
	if got := applyDockerMirror(yaml, "docker.m.daocloud.io"); got != want {
		t.Errorf("applyDockerMirror mismatch:\n got=%s\nwant=%s", got, want)
	}
}

func TestApplyGitHubMirror(t *testing.T) {
	u := "https://github.com/fatedier/frp/releases/download/v0.61.1/frp_0.61.1_linux_amd64.tar.gz"
	want := "https://ghfast.top/" + u
	if got := applyGitHubMirror(u, "https://ghfast.top/"); got != want {
		t.Errorf("applyGitHubMirror = %q, want %q", got, want)
	}
	if got := applyGitHubMirror("https://dl.min.io/server/minio/release/linux-amd64/minio", "https://ghfast.top"); got != "https://dl.min.io/server/minio/release/linux-amd64/minio" {
		t.Errorf("非 GitHub 地址不应被改写: %q", got)
	}
}

func TestSubstitute(t *testing.T) {
	s := substitute("image: {{image}}\nport: {{port}}", map[string]string{"image": "a:1", "port": "8080"})
	if s != "image: a:1\nport: 8080" {
		t.Errorf("substitute = %q", s)
	}
}

func TestParamOptions(t *testing.T) {
	var defs struct {
		Params []Param `json:"params"`
	}
	data := []byte(`{"params":[
		{"key":"ver","label":"版本","def":"21","options":["8",{"label":"21（LTS）","value":"21"}]},
		{"key":"plain","label":"无选项"}
	]}`)
	if err := json.Unmarshal(data, &defs); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	opts := defs.Params[0].Options
	if len(opts) != 2 || opts[0].Value != "8" || opts[0].Label != "8" || opts[1].Label != "21（LTS）" || opts[1].Value != "21" {
		t.Fatalf("options 解析不符: %+v", opts)
	}
	if err := checkParamOptions(defs.Params, map[string]string{"ver": "21"}); err != nil {
		t.Errorf("命中选项不应报错: %v", err)
	}
	if err := checkParamOptions(defs.Params, map[string]string{"ver": "99"}); err == nil {
		t.Errorf("未命中选项应报错")
	}
	if err := checkParamOptions(defs.Params, map[string]string{"ver": ""}); err != nil {
		t.Errorf("空值应交由 required/脚本自检: %v", err)
	}
	if err := checkParamOptions(defs.Params, map[string]string{"plain": "任意"}); err != nil {
		t.Errorf("未声明 options 的参数不应受约束: %v", err)
	}
}

func TestParseNumericDirVersions(t *testing.T) {
	body := `<html><a href="/">root</a><a href="21/">21</a><a href="8/">8</a><a href="21/">dup</a>` +
		`<a href="assets/x.js">js</a><a href="17/">17</a><a href="latest/">no</a></html>`
	vers := parseNumericDirVersions(body)
	got := []string{}
	for _, v := range vers {
		got = append(got, v.Version)
	}
	if want := []string{"21", "17", "8"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("parseNumericDirVersions = %v, want %v", got, want)
	}
	if vers[0].Note != "LTS" || vers[1].Note != "LTS" || vers[2].Note != "LTS" {
		t.Fatalf("LTS 注记缺失: %+v", vers)
	}
}

func TestValidateVersionsURL(t *testing.T) {
	base := func(mod func(*remoteApp)) remoteApp {
		d := remoteApp{Key: "appx", Name: "x", Kind: "script", Script: "https://example.com/a.sh",
			VersionsURL: "https://mirrors.example.com/Adoptium/", VersionsParam: "ver",
			Params: []Param{{Key: "ver", Label: "版本", Def: "21"}}}
		mod(&d)
		return d
	}
	if err := validateRemoteDefs([]remoteApp{base(func(d *remoteApp) {})}); err != nil {
		t.Errorf("合法 versions_url 不应报错: %v", err)
	}
	if err := validateRemoteDefs([]remoteApp{base(func(d *remoteApp) { d.Kind = "compose"; d.Script = ""; d.Compose = "a: 1" })}); err == nil {
		t.Errorf("compose + versions_url 应报错")
	}
	if err := validateRemoteDefs([]remoteApp{base(func(d *remoteApp) { d.VersionsURL = "ftp://x/" })}); err == nil {
		t.Errorf("非 http(s) versions_url 应报错")
	}
	if err := validateRemoteDefs([]remoteApp{base(func(d *remoteApp) { d.VersionsParam = "nope" })}); err == nil {
		t.Errorf("versions_param 未在 params 声明应报错")
	}
}

func TestApplyVersionParam(t *testing.T) {
	tpl := &Template{VersionsParam: "java_major"}
	p := map[string]string{"java_major": "21", "set_default": "1"}
	if !applyVersionParam(tpl, "18", p) {
		t.Fatalf("应注入")
	}
	if p["java_major"] != "18" || p["set_default"] != "1" {
		t.Fatalf("注入结果不符: %v", p)
	}
	if applyVersionParam(tpl, "", p) || applyVersionParam(&Template{}, "18", p) || applyVersionParam(nil, "18", p) {
		t.Fatalf("空版本/未声明 versions_param/nil 模板不应注入")
	}
}

func TestResolveMirror(t *testing.T) {
	if m, note := resolveMirror("", "compose"); m.Docker != "docker.m.daocloud.io" || note == "" {
		t.Errorf("auto compose 应选中 DaoCloud, got %+v %q", m, note)
	}
	if m, _ := resolveMirror("", "native"); m.GitHub == "" {
		t.Errorf("auto native 应选中 GitHub 加速源")
	}
	if m, _ := resolveMirror("off", "compose"); m.Docker != "" || m.Name != "官方直连" {
		t.Errorf("off 应返回官方直连, got %+v", m)
	}
	if m, _ := resolveMirror("nonexistent", "native"); m.Name != "官方直连" {
		t.Errorf("未知 ID 应回退官方直连, got %+v", m)
	}
}

func TestResolveNativeURL(t *testing.T) {
	urls := map[string]string{
		"amd64": "https://github.com/x/y/releases/download/v1/y-v1-linux-amd64.tar.gz",
	}
	mirrorPaths := map[string]map[string]string{
		"aliyun": {"amd64": "nodejs-release/v20.18.1/node-v20.18.1-linux-x64.tar.gz"},
	}
	p := map[string]string{}
	const myAccel = "https://my-gh-accel.example"

	// auto + GitHub → 内置加速前缀（未配置自定义加速）
	u, note, err := resolveNativeURL(urls, mirrorPaths, "amd64", "auto", p, "")
	if err != nil || !strings.HasPrefix(u, "https://ghfast.top/https://github.com/") || note == "" {
		t.Errorf("auto github: u=%q note=%q err=%v", u, note, err)
	}
	// auto + GitHub + 自定义加速 → 自定义前缀优先
	u, note, err = resolveNativeURL(urls, mirrorPaths, "amd64", "auto", p, myAccel)
	if err != nil || !strings.HasPrefix(u, "https://my-gh-accel.example/https://github.com/") || note != "自动 → GitHub 加速（自定义）" {
		t.Errorf("auto 自定义加速优先: u=%q note=%q err=%v", u, note, err)
	}
	// official
	u, _, err = resolveNativeURL(urls, mirrorPaths, "amd64", "official", p, "")
	if err != nil || !strings.HasPrefix(u, "https://github.com/") {
		t.Errorf("official: u=%q err=%v", u, err)
	}
	// github 自定义指定：已配置 / 未配置
	u, _, err = resolveNativeURL(urls, mirrorPaths, "amd64", "github", p, myAccel)
	if err != nil || !strings.HasPrefix(u, "https://my-gh-accel.example/https://github.com/") {
		t.Errorf("github 自定义: u=%q err=%v", u, err)
	}
	if _, _, err = resolveNativeURL(urls, mirrorPaths, "amd64", "github", p, ""); err == nil {
		t.Errorf("未配置自定义加速选 github 应报错")
	}
	// ghfast 指定
	u, _, err = resolveNativeURL(urls, mirrorPaths, "amd64", "ghfast", p, "")
	if err != nil || !strings.HasPrefix(u, "https://ghfast.top/") {
		t.Errorf("ghfast: u=%q err=%v", u, err)
	}
	// 镜像站命中（注意 node 的 x64 命名由 MirrorPaths 值本身承载）
	nodeURLs := map[string]string{"amd64": "https://nodejs.org/dist/v20.18.1/node-v20.18.1-linux-x64.tar.gz"}
	u, note, err = resolveNativeURL(nodeURLs, mirrorPaths, "amd64", "aliyun", p, "")
	if err != nil || u != "https://mirrors.aliyun.com/nodejs-release/v20.18.1/node-v20.18.1-linux-x64.tar.gz" {
		t.Errorf("aliyun: u=%q err=%v", u, err)
	}
	_ = note
	// 未收录镜像站
	if _, _, err = resolveNativeURL(urls, mirrorPaths, "amd64", "tuna", p, ""); err == nil {
		t.Errorf("tuna 未收录应报错")
	}
	// 镜像站无该架构
	if _, _, err = resolveNativeURL(nodeURLs, map[string]map[string]string{"aliyun": {"arm64": "x"}}, "amd64", "aliyun", p, ""); err == nil {
		t.Errorf("无架构应报错")
	}
	// 非 GitHub 应用选 GitHub 加速 → 报错
	if _, _, err = resolveNativeURL(map[string]string{"amd64": "https://dl.min.io/a"}, nil, "amd64", "ghfast", p, ""); err == nil {
		t.Errorf("非 GitHub 选加速应报错")
	}
	// 非 GitHub 原生应用可通过专用镜像站解析指定版本路径。
	u, note, err = resolveNativeURL(
		map[string]string{"amd64": "https://dl.min.io/server/minio/release/linux-amd64/archive/minio.RELEASE.2025-01-01T00-00-00Z"},
		map[string]map[string]string{"minio-cn": {"amd64": "server/minio/release/linux-amd64/archive/minio.{{ver}}"}},
		"amd64", "minio-cn", map[string]string{"ver": "RELEASE.2025-01-01T00-00-00Z"}, "",
	)
	if err != nil || u != "https://dl.minio.org.cn/server/minio/release/linux-amd64/archive/minio.RELEASE.2025-01-01T00-00-00Z" || note != "MinIO 中国镜像" {
		t.Errorf("MinIO 镜像版本路径: u=%q note=%q err=%v", u, note, err)
	}
	// 参数替换
	if u, _, _ = resolveNativeURL(map[string]string{"amd64": "https://mirrors.aliyun.com/golang/go{{ver}}.tar.gz"},
		map[string]map[string]string{"aliyun": {"amd64": "golang/go{{ver}}.tar.gz"}}, "amd64", "aliyun", map[string]string{"ver": "1.23.4"}, ""); u != "https://mirrors.aliyun.com/golang/go1.23.4.tar.gz" {
		t.Errorf("参数替换失败: %q", u)
	}
	// 自定义加速进入 supportedSoftSources
	ids := supportedSoftSources(urls, nil, nil, myAccel)
	if len(ids) < 3 || ids[2] != "github" {
		t.Errorf("自定义加速应排在内置加速前: %v", ids)
	}
	if ids2 := supportedSoftSources(urls, nil, nil, ""); len(ids2) < 2 || ids2[2] == "github" {
		t.Errorf("未配置自定义加速不应出现 github 选项: %v", ids2)
	}
}

func TestParseAptMadisonVersions(t *testing.T) {
	raw := `memcached | 1.6.24-1build1 | http://archive.ubuntu.com/ubuntu noble/universe amd64 Packages
memcached | 1.6.18-1ubuntu1 | http://archive.ubuntu.com/ubuntu jammy/universe amd64 Packages
memcached | 1.6.24-1build1 | http://security.ubuntu.com/ubuntu noble-security/universe amd64 Packages`
	got := parseAptMadisonVersions(raw)
	want := []string{"1.6.24-1build1", "1.6.18-1ubuntu1"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d]=%q, want %q", i, got[i], want[i])
		}
	}
}

func TestMinioVersionURL(t *testing.T) {
	got, err := minioVersionURL("RELEASE.2025-01-01T00-00-00Z", "arm64")
	if err != nil || got != "https://github.com/minio/minio/releases/download/RELEASE.2025-01-01T00-00-00Z/minio.linux-arm64.RELEASE.2025-01-01T00-00-00Z" {
		t.Errorf("archive URL = %q", got)
	}
}

func TestCrossPlatformVersionParsers(t *testing.T) {
	maria := parseMariaDBRepoVersions(`<a href="10.6/">10.6/</a><a href="10.11/">10.11/</a><a href="10.6/">10.6/</a><a href="10.rolling/">10.rolling/</a>`)
	if !reflect.DeepEqual(maria, []string{"10.6", "10.11", "10.rolling"}) {
		t.Fatalf("mariadb versions = %v", maria)
	}

	nginx := parseNginxDownloadVersions(`<a href="nginx-1.26.2.tar.gz">1.26.2</a><a href="nginx-1.27.4.tar.gz">1.27.4</a><a href="nginx-1.26.2.tar.gz">duplicate</a>`)
	if !reflect.DeepEqual(nginx, []string{"1.27.4", "1.26.2"}) {
		t.Fatalf("nginx versions = %v", nginx)
	}

	redis := parseRedisArchiveVersions(`<a href="redis-7.2.5.tar.gz">redis-7.2.5.tar.gz</a><a href="redis-6.2.14.tar.gz">redis-6.2.14.tar.gz</a>`)
	if !reflect.DeepEqual(redis, []string{"7.2.5", "6.2.14"}) {
		t.Fatalf("redis versions = %v", redis)
	}

	github := parseGitHubVersionTags([]byte(`[{"name":"v1.6.24"},{"name":"1.6.23"},{"name":"latest"},{"name":"v1.6.24"}]`))
	if !reflect.DeepEqual(github, []string{"1.6.24", "1.6.23"}) {
		t.Fatalf("github versions = %v", github)
	}
}

func TestSoftwareStoreVersionContracts(t *testing.T) {
	want := []string{"nginx-pkg", "mysql", "mariadb", "redis-pkg", "postgresql-pkg", "minio", "frps"}
	for _, key := range want {
		var got *Template
		for i := range templates {
			if templates[i].Key == key {
				got = &templates[i]
				break
			}
		}
		if got == nil {
			t.Errorf("missing software template %s", key)
			continue
		}
		// 系统包：版本统一走系统镜像源（listVersions 经 systemPkgVersions 提供，默认 distro 可 pin 指定版本）
		if got.Kind == "package" {
			if got.DefaultVersion != "distro" {
				t.Errorf("%s package default version must be distro", key)
			}
			if got.Pkg == nil {
				t.Errorf("%s must define package list for the system source", key)
			}
			continue
		}
		if got.DefaultVersion == "" || got.VersionList == nil {
			t.Errorf("%s must expose a selectable version list", key)
		}
		if got.Kind == "native" && got.NativeVersionURL == nil {
			t.Errorf("%s must resolve a selected native version", key)
		}
	}
}

// TestUpgradeWriteMissingFiles RUN-05：升级路径模板配置只在缺失时写入，
// 用户已修改过的同名文件不被默认模板静默覆盖。
func TestUpgradeWriteMissingFiles(t *testing.T) {
	dir := t.TempDir()
	// 预置用户自定义配置（升级前已存在）
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "conf", "app.yml"), []byte("# user customized"), 0o644); err != nil {
		t.Fatal(err)
	}
	written, err := writeMissingFiles(dir, map[string]string{
		"conf/app.yml":  "# default template",
		"conf/new.conf": "# newly introduced",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[0] != "conf/new.conf" {
		t.Fatalf("written = %v; want [conf/new.conf]", written)
	}
	if b, rerr := os.ReadFile(filepath.Join(dir, "conf", "app.yml")); rerr != nil || string(b) != "# user customized" {
		t.Fatalf("existing file overwritten: %q err=%v", b, rerr)
	}
	if b, rerr := os.ReadFile(filepath.Join(dir, "conf", "new.conf")); rerr != nil || string(b) != "# newly introduced" {
		t.Fatalf("missing file not written: %q err=%v", b, rerr)
	}
}

// TestUpgradeRollbackBinary RUN-05 恢复点：发布失败后旧二进制回到原位；
// 线上本无二进制（不该出现的升级路径）时移除新候选不留混合状态。
func TestUpgradeRollbackBinary(t *testing.T) {
	root := t.TempDir()
	binPath := filepath.Join(root, "bin", "app")
	stage := filepath.Join(root, "bin", ".upgrade")
	if err := os.MkdirAll(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	// 场景一：线上有旧二进制 → 备份在 stage，回滚后原位可执行文件恢复。
	if err := os.WriteFile(binPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(binPath, filepath.Join(stage, "old-binary")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	rollbackBinary(binPath, stage, true)
	if b, rerr := os.ReadFile(binPath); rerr != nil || string(b) != "old" {
		t.Fatalf("rollback = %q err=%v; want old", b, rerr)
	}
	// 场景二：线上本无二进制 → 新候选被移除，不留半发布状态。
	if err := os.WriteFile(binPath, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	rollbackBinary(binPath, stage, false)
	if _, serr := os.Stat(binPath); !os.IsNotExist(serr) {
		t.Fatalf("candidate not removed: stat=%v", serr)
	}
}