// 应用源（多仓库）：软件商店从多个 git 仓库清单源获取软件安装脚本与源码声明。
// 内置默认源（寒语馨脚本仓库，jiaoben 分支）+ 用户自建仓库源（任意 http(s) 清单 URL，可启停/刷新/删除）。
// 每源独立缓存清单（内嵌在源记录里），合并进模板列表并按源顺序去重。
// 清单格式与脚本编写规范见脚本仓库 jiaoben 分支 docs/DEVELOPMENT.md。
package appstore

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

const (
	maxCatalogSize = 1 << 20 // 单清单 1MB
	maxCatalogApps = 200
	// maxCatalogOptions 单参数下拉选项上限：过大选项列表会拖垮前端渲染
	maxCatalogOptions = 200
	maxSources        = 20
)

type remoteNative struct {
	URLs               map[string]string            `json:"urls"`
	Archive            bool                         `json:"archive"`
	InArchive          string                       `json:"in_archive"`
	Binary             string                       `json:"binary"`
	Args               []string                     `json:"args"`
	Env                map[string]string            `json:"env"`
	Files              map[string]string            `json:"files"`
	Dirs               []string                     `json:"dirs"`
	Tool               bool                         `json:"tool"`
	ArchAlias          map[string]string            `json:"arch_alias"`
	MirrorPaths        map[string]map[string]string `json:"mirror_paths"`
	VersionMirrorPaths map[string]map[string]string `json:"version_mirror_paths"`
}

// remoteApp 远程清单中的一个应用定义（纯声明式，无代码）。
type remoteApp struct {
	Key          string        `json:"key"`
	Name         string        `json:"name"`
	Desc         string        `json:"desc"`
	Kind         string        `json:"kind"` // compose | native | script
	Version      string        `json:"version"`
	Category     string        `json:"category"` // 可选分类（前端聚合筛选）
	Icon         string        `json:"icon"`     // 可选图标（emoji/单字）
	Params       []Param       `json:"params"`
	Compose      string        `json:"compose"`
	Native       *remoteNative `json:"native"`
	Script       string        `json:"script"`                  // script 用：bash 内容或 HTTPS URL（仅刷新时下载）
	ScriptSHA256 string        `json:"script_sha256,omitempty"` // 可选的发布内容摘要，下载不匹配时拒绝物化

	// script 动态版本：versions_url 指向镜像站目录页（解析数字子目录为版本列表），
	// versions_param 指定选中版本注入的参数 key；该参数的静态 options 仅作拉取失败兜底。
	VersionsURL   string `json:"versions_url"`
	VersionsParam string `json:"versions_param"`

	// 运行时填充（不序列化）：来源信息，前端来源徽章用
	SourceID   string `json:"-"`
	SourceName string `json:"-"`
}

func substitute(s string, p map[string]string) string {
	for k, v := range p {
		s = strings.ReplaceAll(s, "{{"+k+"}}", v)
	}
	return s
}

// remoteToTemplate 将远程声明式定义转为可安装模板。
func remoteToTemplate(def remoteApp) *Template {
	t := &Template{Key: def.Key, Name: def.Name, Desc: def.Desc, Kind: def.Kind, Params: def.Params, Script: def.Script}
	if def.Kind == "compose" {
		t.Gen = func(p map[string]string) (string, error) {
			return substitute(def.Compose, p), nil
		}
		return t
	}
	if def.Kind == "script" {
		if def.VersionsURL != "" {
			url := def.VersionsURL
			t.VersionList = func() ([]AppVersion, error) {
				return fetchNumericDirVersions(url)
			}
			t.VersionsParam = def.VersionsParam
			// DefaultVersion 留空：默认值由 listVersions 取清单首项（最新版本），
			// 避免清单应用版本（如 1.1.0）被误当脚本版本注入参数
		}
		return t // Script 字段已在构造时带入（installScript 解析 URL/内容）
	}
	nd := def.Native
	t.Native = &NativeSpec{
		Archive:            nd.Archive,
		InArchive:          nd.InArchive,
		Binary:             nd.Binary,
		Dirs:               nd.Dirs,
		URLs:               nd.URLs,
		Tool:               nd.Tool,
		ArchAlias:          nd.ArchAlias,
		MirrorPaths:        nd.MirrorPaths,
		VersionMirrorPaths: nd.VersionMirrorPaths,
		Args: func(p map[string]string) []string {
			out := make([]string, len(nd.Args))
			for i, a := range nd.Args {
				out[i] = substitute(a, p)
			}
			return out
		},
		Env: func(p map[string]string) map[string]string {
			m := map[string]string{}
			for k, v := range nd.Env {
				m[k] = substitute(v, p)
			}
			return m
		},
		Files: func(name string, p map[string]string) map[string]string {
			m := map[string]string{}
			for k, v := range nd.Files {
				m[k] = substitute(v, p)
			}
			return m
		},
	}
	return t
}

// DefaultAppSource 寒语馨脚本仓库（默认内置源，jiaoben 分支根清单）。
// CNB raw 直链对非默认分支同样可用（2026-11-21 实测），脚本仓库 push 即生效，无需合并 main。
const DefaultAppSource = "https://cnb.cool/hanyuxin/panel/-/git/raw/jiaoben/catalog.json"

const DefaultSourceName = "寒语馨脚本仓库"

// AppSource 仓库源记录：URL 指向清单 JSON（裸数组或 {"apps":[...]}），缓存内嵌。
type AppSource struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	URL     string      `json:"url"`
	Enabled bool        `json:"enabled"`
	Builtin bool        `json:"builtin"` // 内置源不可删除，可停用
	Cache   []remoteApp `json:"cache"`   // 最近一次成功拉取的清单
	Updated string      `json:"updated"` // 最近成功刷新时间
	Err     string      `json:"err"`     // 最近一次刷新失败原因（空 = 正常）
	ETag    string      `json:"etag"`    // 清单条件请求凭证（Last-Modified 同）；服务端支持时自动刷新近乎零开销
	LastMod string      `json:"last_mod"`
}

// loadSources 读取源列表；空且无旧单源时注入内置默认源（启动迁移）。
func (m *Module) loadSources() []AppSource {
	raw := core.GetSetting(m.db, core.KAppSources)
	var list []AppSource
	if raw != "" {
		if json.Unmarshal([]byte(raw), &list) == nil && list != nil {
			m.migrateSources(list)
			return list
		}
		return []AppSource{}
	}
	// 迁移：旧单源设置（KAppSourceURL/Cache）转成一条源记录
	oldURL := core.GetSetting(m.db, core.KAppSourceURL)
	oldCache := core.GetSetting(m.db, core.KAppSourceCache)
	if oldURL != "" {
		var defs []remoteApp
		_ = json.Unmarshal([]byte(oldCache), &defs)
		list = []AppSource{{ID: newSourceID(), Name: "我的应用源", URL: oldURL, Enabled: true, Cache: defs, Updated: time.Now().Format("2006-01-02 15:04")}}
	} else {
		// 首次启动：注入内置默认源并尝试拉取
		src := AppSource{ID: newSourceID(), Name: DefaultSourceName, URL: DefaultAppSource, Enabled: true, Builtin: true}
		if defs, err := fetchCatalog(DefaultAppSource); err == nil {
			src.Cache = defs
			src.Updated = time.Now().Format("2006-01-02 15:04")
		} else {
			src.Err = err.Error()
		}
		list = []AppSource{src}
	}
	m.saveSources(list)
	slog.Info("软件商店源已初始化", "sources", len(list))
	return list
}

func (m *Module) saveSources(list []AppSource) {
	raw, _ := json.Marshal(list)
	if err := core.SetSetting(m.db, core.KAppSources, string(raw)); err != nil {
		slog.Warn("保存应用源失败", "err", err.Error())
	}
}

// legacyAppSource v0.42.3 前的默认清单地址（main 的 jiaoben/ 目录已清理，现为 404）。
// 旧版单源迁移产物（名为「我的应用源」的自建源）通常仍指向它，缓存旧清单导致商店不更新。
const legacyAppSource = "https://cnb.cool/hanyuxin/panel/-/git/raw/main/jiaoben/catalog.json"

// migrateSourceURLs 源地址迁移（纯函数，返回是否发生变更）：
//   - 内置源：URL 恒等于当前默认值（默认源地址调整后旧安装自动跟随）
//   - 指向旧默认地址的自建源：已有内置源时仅改址；无内置源（旧版单源迁移产物）
//     则收编为内置源并更名，此后默认源调整自动跟随
func migrateSourceURLs(list []AppSource) bool {
	hasBuiltin := false
	for i := range list {
		if list[i].Builtin {
			hasBuiltin = true
		}
	}
	changed := false
	for i := range list {
		switch {
		case list[i].Builtin && list[i].URL != DefaultAppSource:
			list[i].URL = DefaultAppSource
			changed = true
		case !list[i].Builtin && list[i].URL == legacyAppSource:
			list[i].URL = DefaultAppSource
			if !hasBuiltin {
				list[i].Builtin = true
				list[i].Name = DefaultSourceName
			}
			changed = true
		}
	}
	return changed
}

// migrateSources 执行源地址迁移并持久化（loadSources 每次读取时调用，未变更时零开销）。
func (m *Module) migrateSources(list []AppSource) {
	if migrateSourceURLs(list) {
		slog.Info("应用源地址已迁移", "url", DefaultAppSource)
		m.saveSources(list)
	}
}

func newSourceID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "src-" + hex.EncodeToString(b)
}

// remoteCatalog 合并所有启用源的应用定义（源顺序优先，key 重复时先注册源生效），并填充来源信息。
func (m *Module) remoteCatalog() []remoteApp {
	seen := map[string]bool{}
	var out []remoteApp
	for _, src := range m.loadSources() {
		if !src.Enabled {
			continue
		}
		for _, def := range src.Cache {
			if seen[def.Key] {
				continue
			}
			seen[def.Key] = true
			def.SourceID = src.ID
			def.SourceName = src.Name
			if def.Kind == "script" {
				selected, err := m.selectedScript(def)
				if err != nil {
					continue // not verified/materialized yet; never offer an unbound script
				}
				// Round-trip through the existing parameter form without changing the
				// stable app key (also used by the UI as the default instance name).
				def.Params = append(append([]Param(nil), def.Params...), snapshotParam(selected))
			}
			out = append(out, def)
		}
	}
	return out
}

func (m *Module) findTemplate(key string) *Template {
	if strings.Contains(key, "@") {
		return m.snapshotTemplate(key)
	}
	for i := range templates {
		if templates[i].Key == key {
			return &templates[i]
		}
	}
	for _, def := range m.remoteCatalog() {
		if def.Key == key {
			return remoteToTemplate(def)
		}
	}
	// 本地自定义脚本（custom:<name>）
	if strings.HasPrefix(key, "custom:") {
		if t := m.customTemplate(strings.TrimPrefix(key, "custom:")); t != nil {
			return t
		}
	}
	return nil
}

func validateRemoteDefs(defs []remoteApp) error {
	if len(defs) == 0 {
		return fmt.Errorf("清单为空")
	}
	if len(defs) > maxCatalogApps {
		return fmt.Errorf("应用数量超过上限 %d", maxCatalogApps)
	}
	seen := map[string]bool{}
	for _, d := range defs {
		if !nameRe.MatchString(d.Key) {
			return fmt.Errorf("应用 key 非法: %q", d.Key)
		}
		if seen[d.Key] {
			return fmt.Errorf("应用 key 重复: %s", d.Key)
		}
		seen[d.Key] = true
		if d.Name == "" {
			return fmt.Errorf("应用 %s 缺少 name", d.Key)
		}
		switch d.Kind {
		case "compose":
			if strings.TrimSpace(d.Compose) == "" {
				return fmt.Errorf("应用 %s 缺少 compose 内容", d.Key)
			}
		case "native":
			if d.Native == nil || len(d.Native.URLs) == 0 || d.Native.Binary == "" {
				return fmt.Errorf("原生应用 %s 缺少 urls 或 binary", d.Key)
			}
		case "script":
			if strings.TrimSpace(d.Script) == "" {
				return fmt.Errorf("脚本应用 %s 缺少 script", d.Key)
			}
		default:
			return fmt.Errorf("应用 %s kind 非法: %s", d.Key, d.Kind)
		}
		if d.Kind == "script" {
			if err := validateScriptParams(d.Params); err != nil {
				return fmt.Errorf("应用 %s: %w", d.Key, err)
			}
			for _, p := range d.Params {
				if p.Key == scriptSnapshotParam { return fmt.Errorf("应用 %s 使用了保留参数名", d.Key) }
			}
			if d.ScriptSHA256 != "" && !scriptDigestRe.MatchString(d.ScriptSHA256) {
				return fmt.Errorf("应用 %s script_sha256 非法", d.Key)
			}
		}
		for _, prm := range d.Params {
			if len(prm.Options) > maxCatalogOptions {
				return fmt.Errorf("应用 %s 参数 %s options 超过上限 %d", d.Key, prm.Key, maxCatalogOptions)
			}
		}
		if d.VersionsURL != "" {
			if d.Kind != "script" {
				return fmt.Errorf("应用 %s 仅 script 支持动态版本 versions_url", d.Key)
			}
			if !strings.HasPrefix(d.VersionsURL, "http://") && !strings.HasPrefix(d.VersionsURL, "https://") {
				return fmt.Errorf("应用 %s versions_url 需以 http(s):// 开头", d.Key)
			}
			if d.VersionsParam != "" {
				declared := false
				for _, prm := range d.Params {
					if prm.Key == d.VersionsParam {
						declared = true
						break
					}
				}
				if !declared {
					return fmt.Errorf("应用 %s versions_param %s 未在 params 中声明", d.Key, d.VersionsParam)
				}
			}
		}
	}
	return nil
}

// parseCatalog 清单 JSON 解析与校验（兼容裸数组与 {"apps":[...]} 两种格式，jiaoben 仓库为后者）。
func parseCatalog(data []byte) ([]remoteApp, error) {
	var wrapper struct {
		Apps []remoteApp
	}
	var defs []remoteApp
	if err := json.Unmarshal(data, &wrapper); err == nil && len(wrapper.Apps) > 0 {
		defs = wrapper.Apps
	} else if err := json.Unmarshal(data, &defs); err != nil {
		return nil, fmt.Errorf("清单 JSON 解析失败: %w", err)
	}
	if err := validateRemoteDefs(defs); err != nil {
		return nil, err
	}
	return defs, nil
}

// catalogFetch 一次清单拉取结果（支持条件请求）。
type catalogFetch struct {
	defs        []remoteApp
	notModified bool   // 服务端返回 304：清单无变化，沿用现有缓存
	etag        string // 响应 ETag（供下次 If-None-Match）
	lastMod     string // 响应 Last-Modified（供下次 If-Modified-Since）
}

// fetchCatalogCond 条件请求拉取清单：携带 ETag / Last-Modified，服务端清单未变化时 304 直接复用缓存。
// 服务端不支持条件请求时自动退化为全量拉取（与 fetchCatalog 行为一致），对刷新频率无感知负担。
func fetchCatalogCond(url, etag, lastMod string) (catalogFetch, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return catalogFetch{}, err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastMod != "" {
		req.Header.Set("If-Modified-Since", lastMod)
	}
	resp, err := client.Do(req)
	if err != nil {
		return catalogFetch{}, err
	}
	defer resp.Body.Close()
	out := catalogFetch{etag: resp.Header.Get("ETag"), lastMod: resp.Header.Get("Last-Modified")}
	if resp.StatusCode == http.StatusNotModified {
		out.notModified = true
		return out, nil
	}
	if resp.StatusCode != 200 {
		return catalogFetch{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogSize))
	if err != nil {
		return catalogFetch{}, err
	}
	defs, err := parseCatalog(data)
	if err != nil {
		return catalogFetch{}, err
	}
	out.defs = defs
	return out, nil
}

func fetchCatalog(url string) ([]remoteApp, error) {
	res, err := fetchCatalogCond(url, "", "")
	if err != nil {
		return nil, err
	}
	return res.defs, nil
}

// candidateCatalogURLs 清单地址候选：用户可直接填 git 仓库地址，按常见托管平台
// 的 raw 路径约定自动发现 catalog.json（CNB/GitLab 式、GitHub 式、主分支 main/master）。
func candidateCatalogURLs(u string) []string {
	u = strings.TrimSuffix(u, "/")
	if strings.HasSuffix(u, ".json") {
		return []string{u}
	}
	// 已是 raw 链接形态则按序尝试补 catalog.json
	cands := []string{
		u + "/-/git/raw/main/catalog.json",         // CNB 默认分支
		u + "/-/git/raw/main/jiaoben/catalog.json", // CNB 仓库约定子目录（旧）
		u + "/-/git/raw/jiaoben/catalog.json",      // CNB jiaoben 分支约定（寒语馨脚本仓库形态）
		u + "/-/raw/main/catalog.json",             // GitLab / Gitea
		u + "/-/raw/master/catalog.json",
		u + "/raw/main/catalog.json", // GitHub blob raw 形态
		u + "/raw/master/catalog.json",
	}
	// GitHub 仓库地址（github.com/<owner>/<repo>）走 raw.githubusercontent.com
	if i := strings.Index(u, "github.com/"); i >= 0 {
		rest := u[i+len("github.com/"):]
		cands = append(cands,
			"https://raw.githubusercontent.com/"+rest+"/main/catalog.json",
			"https://raw.githubusercontent.com/"+rest+"/master/catalog.json",
		)
	}
	return cands
}

// resolveCatalog 解析用户输入为清单内容：返回 (定义, 最终清单URL, 错误)。
func resolveCatalog(input string) ([]remoteApp, string, error) {
	if strings.HasSuffix(strings.TrimSuffix(strings.TrimSpace(input), "/"), ".json") || strings.Contains(input, ".json?") {
		defs, err := fetchCatalog(strings.TrimSpace(input))
		return defs, strings.TrimSpace(input), err
	}
	var errs []string
	for _, cand := range candidateCatalogURLs(input) {
		defs, err := fetchCatalog(cand)
		if err == nil {
			return defs, cand, nil
		}
		errs = append(errs, cand+" → "+err.Error())
	}
	return nil, "", fmt.Errorf("未在仓库中找到 catalog.json（尝试过: %s）", strings.Join(errs, "; "))
}

// ---- 脚本应用动态版本（镜像站目录页）----

// versionDirRe 匹配目录页中的数字子目录 href（如清华 Adoptium 根目录的 href="21/"）。
var versionDirRe = regexp.MustCompile(`href="(\d+)/"`)

// ltsMajors 已知 LTS 大版本（版本注记用）。
var ltsMajors = map[string]bool{"8": true, "11": true, "17": true, "21": true, "25": true}

// parseNumericDirVersions 从目录页 HTML 提取数字子目录，按版本号降序去重。
func parseNumericDirVersions(body string) []AppVersion {
	seen := map[string]bool{}
	for _, m := range versionDirRe.FindAllStringSubmatch(body, -1) {
		seen[m[1]] = true
	}
	out := make([]AppVersion, 0, len(seen))
	for v := range seen {
		note := ""
		if ltsMajors[v] {
			note = "LTS"
		}
		out = append(out, AppVersion{Version: v, Note: note})
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := strconv.Atoi(out[i].Version)
		b, _ := strconv.Atoi(out[j].Version)
		return a > b
	})
	return out
}

// fetchNumericDirVersions 拉取镜像站目录页并解析数字子目录为版本清单（脚本应用 versions_url）。
func fetchNumericDirVersions(url string) ([]AppVersion, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	vers := parseNumericDirVersions(string(data))
	if len(vers) == 0 {
		return nil, fmt.Errorf("目录页未解析到版本")
	}
	return vers, nil
}

// ---- 路由：多仓库源管理 ----

func sourceDTO(s AppSource) gin.H {
	return gin.H{"id": s.ID, "name": s.Name, "url": s.URL, "enabled": s.Enabled, "builtin": s.Builtin, "count": len(s.Cache), "updated": s.Updated, "err": s.Err}
}

// listSources 列出全部仓库源（按内置优先、名称排序）。
func (m *Module) listSources(c *gin.Context) {
	list := m.loadSources()
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Builtin != list[j].Builtin {
			return list[i].Builtin
		}
		return list[i].Name < list[j].Name
	})
	out := make([]gin.H, 0, len(list))
	for _, s := range list {
		out = append(out, sourceDTO(s))
	}
	core.OK(c, out)
}

// withSources N27：源清单「读-改-写」串行化入口。mutate 返回 (新列表, 是否保存)；
// 网络拉取请在锁外完成后，再进来应用结果，避免长时间持锁阻塞其他写操作。
func (m *Module) withSources(mutate func(list []AppSource) ([]AppSource, bool)) []AppSource {
	m.srcMu.Lock()
	defer m.srcMu.Unlock()
	list := m.loadSources()
	list2, save := mutate(list)
	if save {
		m.saveSources(list2)
	}
	return list2
}

// addSource 添加仓库源：立即拉取校验，成功才入库。
func (m *Module) addSource(c *gin.Context) {
	var req struct {
		Name string `json:"name" binding:"required"`
		URL  string `json:"url" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	url := strings.TrimSpace(req.URL)
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		core.Err(c, 400, "仓库源地址需以 http(s):// 开头")
		return
	}
	defs, finalURL, err := resolveCatalog(url)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	var src AppSource
	m.withSources(func(list []AppSource) ([]AppSource, bool) {
		if len(list) >= maxSources {
			return list, false
		}
		src = AppSource{ID: newSourceID(), Name: strings.TrimSpace(req.Name), URL: finalURL, Enabled: true, Cache: defs, Updated: time.Now().Format("2006-01-02 15:04")}
		return append(list, src), true
	})
	if src.ID == "" {
		core.Err(c, 400, "仓库源数量已达上限")
		return
	}
	slog.Info("仓库源已添加", "name", src.Name, "url", url, "apps", len(defs), "by", c.GetString("user"))
	go m.syncScriptPkgDirs(defs, true) // 后台生成脚本应用本地安装目录
	core.OK(c, sourceDTO(src))
}

// updateSource 启停/改名/改址（改址时重新拉取）。
func (m *Module) updateSource(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Name    *string `json:"name"`
		URL     *string `json:"url"`
		Enabled *bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	var newURL string
	var newDefs []remoteApp
	if req.URL != nil {
		input := strings.TrimSpace(*req.URL)
		if !strings.HasPrefix(input, "http://") && !strings.HasPrefix(input, "https://") {
			core.Err(c, 400, "仓库源地址需以 http(s):// 开头")
			return
		}
		defs, finalURL, err := resolveCatalog(input)
		if err != nil {
			core.Err(c, 500, err.Error())
			return
		}
		newURL, newDefs = finalURL, defs
	}
	found := false
	var out AppSource
	m.withSources(func(list []AppSource) ([]AppSource, bool) {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			found = true
			if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
				list[i].Name = strings.TrimSpace(*req.Name)
			}
			if req.Enabled != nil {
				list[i].Enabled = *req.Enabled
			}
			if req.URL != nil {
				list[i].URL = newURL
				list[i].Cache = newDefs
				list[i].Updated = time.Now().Format("2006-01-02 15:04")
				list[i].Err = ""
			}
			out = list[i]
			return list, true
		}
		return list, false
	})
	if !found {
		core.Err(c, 404, "仓库源不存在")
		return
	}
	core.OK(c, sourceDTO(out))
}

// deleteSource 删除仓库源（内置源拒绝）。
func (m *Module) deleteSource(c *gin.Context) {
	id := c.Param("id")
	deleted, builtinDenied := false, false
	m.withSources(func(list []AppSource) ([]AppSource, bool) {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			if list[i].Builtin {
				builtinDenied = true
				return list, false
			}
			list = append(list[:i], list[i+1:]...)
			deleted = true
			return list, true
		}
		return list, false
	})
	if builtinDenied {
		core.Err(c, 400, "内置源不可删除，可停用")
		return
	}
	if deleted {
		slog.Info("仓库源已删除", "id", id, "by", c.GetString("user"))
		core.OK(c, nil)
		return
	}
	core.Err(c, 404, "仓库源不存在")
}

// refreshSource 手动刷新源清单。
func (m *Module) refreshSource(c *gin.Context) {
	id := c.Param("id")
	var srcURL, name string
	var enabled bool
	m.withSources(func(list []AppSource) ([]AppSource, bool) {
		for _, s := range list {
			if s.ID == id {
				srcURL, name, enabled = s.URL, s.Name, s.Enabled
			}
		}
		return nil, false // 只读快照，不保存
	})
	if srcURL == "" {
		core.Err(c, 404, "仓库源不存在")
		return
	}
	defs, err := fetchCatalog(srcURL) // 网络拉取在锁外
	applied := false
	m.withSources(func(list []AppSource) ([]AppSource, bool) {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			applied = true
			if err != nil {
				list[i].Err = err.Error()
			} else {
				list[i].Cache = defs
				list[i].Updated = time.Now().Format("2006-01-02 15:04")
				list[i].Err = ""
			}
			return list, true
		}
		return list, false
	})
	if !applied {
		core.Err(c, 404, "仓库源不存在")
		return
	}
	if err != nil {
		core.Err(c, 500, "刷新失败: "+err.Error())
		return
	}
	slog.Info("仓库源已刷新", "name", name, "apps", len(defs), "by", c.GetString("user"))
	go m.syncScriptPkgDirs(defs, true) // 后台生成/更新脚本应用本地安装目录
	core.OK(c, sourceDTO(AppSource{ID: id, Name: name, URL: srcURL, Enabled: enabled, Cache: defs, Updated: time.Now().Format("2006-01-02 15:04")}))
}

// refreshAllSources 手动刷新：点击商店「刷新」时一次性拉取全部启用源，并强制重新下载
// 脚本应用（force=true），使仓库里脚本文件的改动无需改动 catalog.json 也能落地。
// 与自动刷新共用并发闸，但阻塞等待而非跳过，保证每次点击都有明确结果返回前端。
func (m *Module) refreshAllSources(c *gin.Context) {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	m.lastRefresh.Store(time.Now().Unix())
	sum := m.refreshSources("手动", true)
	slog.Info("手动刷新仓库源完成", "sources", sum.Sources, "apps", sum.Apps, "changed", sum.Changed, "errors", len(sum.Errors), "by", c.GetString("user"))
	core.OK(c, sum)
}

// EnsureDefaultSource 启动时加载/初始化源列表（含旧单源迁移），失败静默。
func (m *Module) EnsureDefaultSource() {
	list := m.loadSources()
	total := 0
	for _, s := range list {
		if s.Enabled {
			total += len(s.Cache)
		}
	}
	slog.Info("软件商店源就绪", "sources", len(list), "apps", total)
	// 后台自动刷新：让仓库脚本更新与新应用免手动进入商店
	go m.autoRefreshSources()
}

// autoRefreshSources 启动后 10 秒首刷，之后每 30 分钟条件刷新全部启用源
// （ETag / Last-Modified 条件请求，仓库无更新时近乎零开销）。
// 脚本仓库 push 后最多 30 分钟自动生效；打开商店页面还有兜底补刷（maybeSyncOnView），
// 清单更新后同步为脚本应用自动生成本地安装目录（syncScriptPkgDirs）。
func (m *Module) autoRefreshSources() {
	time.Sleep(10 * time.Second)
	m.refreshEnabledSources("启动")
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for range t.C {
		m.refreshEnabledSources("定时")
	}
}

// viewRefreshGap 打开商店页面的兜底补刷间隔：距上次自动刷新超过该值才触发。
const viewRefreshGap = 5 * time.Minute

// maybeSyncOnView 打开商店（GET /apps/templates）时触发源刷新：脚本仓库刚 push 过时
// 无需等待 30 分钟定时器，打开页面即可看到最新应用（后台执行，不阻塞响应）。
func (m *Module) maybeSyncOnView() {
	if time.Since(time.Unix(m.lastRefresh.Load(), 0)) < viewRefreshGap {
		return
	}
	go m.refreshEnabledSources("访问")
}

// refreshEnabledSources 自动刷新入口：TryLock 防止定时刷新与页面访问补刷并发重复拉取
// （正在刷新时本次直接跳过）；条件请求，仓库无更新时近乎零开销。
func (m *Module) refreshEnabledSources(via string) {
	if !m.refreshMu.TryLock() {
		return
	}
	defer m.refreshMu.Unlock()
	m.lastRefresh.Store(time.Now().Unix())
	m.refreshSources(via, false)
}

// refreshSummary 一次刷新的汇总结果，供手动刷新接口反馈给前端。
type refreshSummary struct {
	Sources int      `json:"sources"` // 启用源数量
	Apps    int      `json:"apps"`    // 刷新后启用源的应用总数
	Changed int      `json:"changed"` // 清单内容发生变化的源数量
	Errors  []string `json:"errors"`  // 刷新失败的源（名称: 错误）
}

// refreshSources 拉取全部启用源清单并写回缓存；调用方须持有 refreshMu。
// force=true（手动刷新）：不带 ETag 全量拉取并强制重下脚本，仓库脚本文件更新即可生效；
// force=false（自动刷新）：携带 ETag / Last-Modified，服务端未变化时 304 沿用缓存，
// 仅清单变化时重下脚本。失败记录到源 Err 与结果 Errors，不影响其他源。
// N27：拉取在锁外批量完成后一次性持锁写回，避免与增删改并发时后写覆盖先写。
// 清单更新后同步为脚本应用生成本地安装目录（data/appstore/scripts/<key>/）。
func (m *Module) refreshSources(via string, force bool) refreshSummary {
	type fetchResult struct {
		defs          []remoteApp
		notModified   bool
		etag, lastMod string
		err           error
	}
	type matJob struct {
		defs  []remoteApp
		force bool
	}
	snapshot := map[string][3]string{} // id → {url, etag, lastMod}
	m.withSources(func(list []AppSource) ([]AppSource, bool) {
		for _, s := range list {
			if s.Enabled {
				snapshot[s.ID] = [3]string{s.URL, s.ETag, s.LastMod}
			}
		}
		return nil, false // 只读快照
	})
	results := map[string]fetchResult{}
	for id, c := range snapshot {
		etag, lastMod := c[1], c[2]
		if force {
			etag, lastMod = "", "" // 手动刷新忽略 304，避免漏掉仓库脚本文件的更新
		}
		res, err := fetchCatalogCond(c[0], etag, lastMod)
		results[id] = fetchResult{defs: res.defs, notModified: res.notModified, etag: res.etag, lastMod: res.lastMod, err: err}
	}
	sum := refreshSummary{Sources: len(snapshot), Errors: []string{}}
	var jobs []matJob
	list := m.withSources(func(list []AppSource) ([]AppSource, bool) {
		for i := range list {
			r, active := results[list[i].ID]
			if !active {
				continue
			}
			if r.err != nil {
				slog.Warn("应用源刷新失败", "via", via, "name", list[i].Name, "err", r.err.Error())
				list[i].Err = r.err.Error()
				sum.Errors = append(sum.Errors, list[i].Name+": "+r.err.Error())
				continue
			}
			list[i].Updated = time.Now().Format("2006-01-02 15:04")
			list[i].Err = ""
			if r.notModified {
				// 304：清单无变化，沿用缓存；仍补建缺失的脚本安装目录（如用户手动删除过）
				if len(list[i].Cache) > 0 {
					jobs = append(jobs, matJob{defs: list[i].Cache})
				}
				continue
			}
			changed := !sameCatalog(list[i].Cache, r.defs)
			if changed {
				slog.Info("应用源清单有更新", "via", via, "name", list[i].Name, "apps", len(r.defs))
				sum.Changed++
			}
			list[i].Cache = r.defs
			list[i].ETag = r.etag
			list[i].LastMod = r.lastMod
			jobs = append(jobs, matJob{defs: r.defs, force: force || changed})
		}
		return list, true
	})
	for _, s := range list {
		if s.Enabled {
			sum.Apps += len(s.Cache)
		}
	}
	// 安装目录物化含脚本下载，锁外执行（失败不影响清单缓存）
	for _, j := range jobs {
		m.syncScriptPkgDirs(j.defs, j.force)
	}
	return sum
}

// sameCatalog 比较两份清单内容是否一致（SourceID/SourceName 不序列化，不影响比较）。
func sameCatalog(a, b []remoteApp) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(ab) == string(bb)
}

// registerSourceRoutes 注册仓库源路由：读与一键刷新挂 apps 组，源增删改挂 admin 组。
func (m *Module) registerSourceRoutes(g gin.IRouter, admin gin.IRouter) {
	g.GET("/sources", m.listSources)
	g.POST("/refresh-sources", m.refreshAllSources) // 商店顶部「刷新」：一键从仓库更新全部脚本
	admin.POST("/apps/sources", m.addSource)
	admin.PUT("/apps/sources/:id", m.updateSource)
	admin.DELETE("/apps/sources/:id", m.deleteSource)
	admin.POST("/apps/sources/:id/refresh", m.refreshSource)
}
