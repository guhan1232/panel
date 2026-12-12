// 服务端核心定义、版本清单与下载安装链路（对标 MSLX「环境部署」：内置下载镜像源，
// 自动化下载与构建各类 MC Java 版核心，兼容基岩版）。
// 下载源：官方直连 / BMCLAPI 国内加速（重写 Mojang piston、Forge maven 域名）。
package mcserver

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/archive"
	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	rtm "cnb.cool/hanyuxin/panel/internal/modules/runtime"
)

// ---- 核心定义 ----

type coreDef struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Desc        string `json:"desc"`
	Kind        string `json:"kind"` // java | bedrock
	DefaultPort int    `json:"default_port"`
	MinMC       string `json:"min_mc,omitempty"` // 最低 MC 版本（如 Forge 需 1.17+）
}

var coreDefs = []coreDef{
	{Key: "vanilla", Name: "原版 Vanilla", Desc: "Mojang 官方服务端，无插件/模组支持", Kind: "java", DefaultPort: 25565},
	{Key: "paper", Name: "Paper 插件服", Desc: "高性能 Spigot 分支，Bukkit/Spigot 插件", Kind: "java", DefaultPort: 25565},
	{Key: "purpur", Name: "Purpur 插件服", Desc: "Paper 分支，更多特性与可玩性配置", Kind: "java", DefaultPort: 25565},
	{Key: "fabric", Name: "Fabric 模组服", Desc: "轻量模组加载器，更新最快", Kind: "java", DefaultPort: 25565},
	{Key: "forge", Name: "Forge 模组服", Desc: "主流模组加载器，需 1.17+ 且安装耗时较长", Kind: "java", DefaultPort: 25565, MinMC: "1.17"},
	{Key: "bds", Name: "基岩版 Bedrock", Desc: "Mojang 官方基岩版专用服务器 (BDS)，手机/主机可联机", Kind: "bedrock", DefaultPort: 19132},
}

func coreDefByKey(key string) (coreDef, bool) {
	for _, d := range coreDefs {
		if d.Key == key {
			return d, true
		}
	}
	return coreDef{}, false
}

// RecommendJava 按 MC 版本推荐 Java 大版本。
// 规则：≤1.12 → 8；1.13–1.16 → 11；1.17–1.20.4 → 17；≥1.20.5 / 日期式新版本（26.x）→ 21。
func RecommendJava(core, mcVersion string) int {
	n := mcVerNums(mcVersion)
	if len(n) < 2 {
		return 21
	}
	if n[0] > 1 { // 日期式版本（26.3 等）
		return 21
	}
	if n[1] > 20 || (n[1] == 20 && len(n) >= 3 && n[2] >= 5) {
		return 21
	}
	if n[1] >= 17 {
		return 17
	}
	if n[1] >= 13 {
		return 11
	}
	return 8
}

// isModernMC 是否为 1.17 及以上版本（Forge 模组服支持范围）。
func isModernMC(mc string) bool {
	n := mcVerNums(mc)
	return len(n) >= 2 && (n[0] > 1 || n[1] >= 17)
}

// mcVerNums 解析 "1.21.4" → [1,21,4]（容错 forge/fabric 后缀）。
func mcVerNums(v string) []int {
	m := regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`).FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	out := []int{atoi(m[1]), atoi(m[2])}
	out = append(out, atoi(m[3]))
	return out
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// meta 返回核心清单 / 下载源 / 实例根目录。
func (m *Module) meta(c *gin.Context) {
	sources := []gin.H{
		{"id": "bmclapi", "name": "国内加速（镜像优先，失败自动回退官方）"},
		{"id": "official", "name": "官方源直连"},
	}
	core.OK(c, gin.H{
		"cores":   coreDefs,
		"sources": sources,
		"root":    m.ServerRoot(),
	})
}

// ---- 版本清单 ----

type coreVersion struct {
	Version string `json:"version"` // MC 版本号
	Label   string `json:"label,omitempty"`
	Date    string `json:"date,omitempty"`
}

var mcDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// versions 版本清单：vanilla→Mojang manifest；paper/purpur/fabric→官方 API；
// forge→promotions；bds→内置近期版本（可手动填任意版本）。
func (m *Module) versions(c *gin.Context) {
	key := c.Query("core")
	source := c.Query("source")
	if source == "" {
		source = "bmclapi"
	}
	def, ok := coreDefByKey(key)
	if !ok {
		core.Err(c, 400, "未知服务端核心")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	var (
		vers []coreVersion
		err  error
	)
	switch key {
	case "vanilla":
		vers, err = listVanillaVersions(ctx, source)
	case "paper":
		vers, err = listPaperVersions(ctx)
	case "purpur":
		vers, err = listPurpurVersions(ctx)
	case "fabric":
		vers, err = listFabricVersions(ctx)
	case "forge":
		vers, err = listForgeVersions(ctx)
	case "bds":
		vers = listBedrockVersions(ctx)
	}
	if err != nil {
		core.Err(c, 500, "获取版本清单失败: "+err.Error())
		return
	}
	if vers == nil {
		vers = []coreVersion{}
	}
	core.OK(c, gin.H{"core": def, "versions": vers, "java": RecommendJava(key, firstVersion(vers))})
}

func firstVersion(vers []coreVersion) string {
	if len(vers) > 0 {
		return vers[0].Version
	}
	return ""
}

// manifestCandidates 原版版本清单候选：官方优先（BMCLAPI 已下线清单镜像，旧路径仅作恢复兜底）。
func manifestCandidates(source string) []string {
	if source == "bmclapi" {
		return []string{
			"https://piston-meta.mojang.com/mc/game/version_manifest_v2.json",
			"https://bmclapi2.bangbang93.com/version_manifest_v2.json",
		}
	}
	return []string{"https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"}
}

// forgeMetadataCandidates Forge 全量版本清单（maven-metadata.xml）候选：
// promotions_slim.json 已停止更新（官方 files 站仅剩远古版本），metadata 为唯一权威来源；
// BMCLAPI maven 镜像（302 跳高校镜像）优先，官方 maven 兜底。
func forgeMetadataCandidates() []string {
	return []string{
		"https://bmclapi2.bangbang93.com/maven/net/minecraftforge/forge/maven-metadata.xml",
		"https://maven.minecraftforge.net/net/minecraftforge/forge/maven-metadata.xml",
	}
}

// candidateURLs 候选下载地址：bmclapi 源镜像在前（经 302 跳高校镜像）、官方兜底；official 仅官方。
func candidateURLs(u, source string) []string {
	if source == "bmclapi" {
		if rw := rewriteSource(u, "bmclapi"); rw != u {
			return []string{rw, u}
		}
	}
	return []string{u}
}

func listVanillaVersions(ctx context.Context, source string) ([]coreVersion, error) {
	var man struct {
		Versions []struct {
			ID          string `json:"id"`
			Type        string `json:"type"`
			ReleaseTime string `json:"releaseTime"`
			URL         string `json:"url"`
		} `json:"versions"`
	}
	if err := httpGetJSONAny(ctx, manifestCandidates(source), &man); err != nil {
		return nil, err
	}
	out := []coreVersion{}
	for _, v := range man.Versions {
		if v.Type != "release" {
			continue
		}
		out = append(out, coreVersion{Version: v.ID, Date: mcDateRe.FindString(v.ReleaseTime)})
		if len(out) >= 80 {
			break
		}
	}
	return out, nil
}

// listPaperVersions fill.papermc.io v3（下载服务；api.papermc.io v1/v2/v3-legacy 已下线返回 410/404）。
// versions 按大版本家族分组、组内新→旧排序，需展平并过滤预发布。
func listPaperVersions(ctx context.Context) ([]coreVersion, error) {
	var r struct {
		Versions map[string][]string `json:"versions"`
	}
	if err := httpGetJSON(ctx, "https://fill.papermc.io/v3/projects/paper", &r); err != nil {
		return nil, err
	}
	type fam struct {
		name string
		vers []string
	}
	fams := make([]fam, 0, len(r.Versions))
	for k, vs := range r.Versions {
		fams = append(fams, fam{k, vs})
	}
	sort.Slice(fams, func(i, j int) bool { return verFamilyGreater(fams[i].name, fams[j].name) })
	out := []coreVersion{}
	for _, f := range fams {
		for _, v := range f.vers {
			if strings.Contains(v, "-rc") || strings.Contains(v, "-pre") {
				continue
			}
			out = append(out, coreVersion{Version: v})
		}
	}
	return out, nil
}

// verFamilyGreater 版本家族（"1.21" / "26.3"）数值降序比较，兼容日期式新版本号。
func verFamilyGreater(a, b string) bool {
	an, bn := verInts(a), verInts(b)
	for i := 0; i < len(an) && i < len(bn); i++ {
		if an[i] != bn[i] {
			return an[i] > bn[i]
		}
	}
	return len(an) > len(bn)
}

func verInts(s string) []int {
	parts := strings.Split(s, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

func listPurpurVersions(ctx context.Context) ([]coreVersion, error) {
	var r struct {
		Project  string   `json:"project"`
		Versions []string `json:"versions"`
	}
	if err := httpGetJSON(ctx, "https://api.purpurmc.org/v2/purpur", &r); err != nil {
		return nil, err
	}
	out := []coreVersion{}
	for _, v := range r.Versions {
		out = append(out, coreVersion{Version: v})
	}
	// API 按版本升序返回，面板统一降序展示
	sort.Slice(out, func(i, j int) bool { return verFamilyGreater(out[i].Version, out[j].Version) })
	return out, nil
}

func listFabricVersions(ctx context.Context) ([]coreVersion, error) {
	var r []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := httpGetJSON(ctx, "https://meta.fabricmc.net/v2/versions/game", &r); err != nil {
		return nil, err
	}
	out := []coreVersion{}
	for _, v := range r {
		if !v.Stable {
			continue
		}
		out = append(out, coreVersion{Version: v.Version})
		if len(out) >= 80 {
			break
		}
	}
	return out, nil
}

// forgeBuildRe 解析 maven-metadata.xml 的 <version>1.20.1-47.2.0</version> 条目。
var forgeBuildRe = regexp.MustCompile(`<version>(\d+\.\d+(?:\.\d+)?)-([0-9][0-9.]*)</version>`)

// listForgeVersions 经 maven-metadata 全量清单取每个 MC 版本（1.17+）的最新 Forge 构建。
func listForgeVersions(ctx context.Context) ([]coreVersion, error) {
	meta, err := httpGetTextAny(ctx, forgeMetadataCandidates(), 30*time.Second, 8<<20)
	if err != nil {
		return nil, err
	}
	type ent struct {
		mc, build string
	}
	seq := map[string]int{}
	latest := map[string]ent{}
	for _, m := range forgeBuildRe.FindAllStringSubmatch(meta, -1) {
		seq[m[1]]++ // metadata 按时间升序，最后一次出现即最新构建
		latest[m[1]] = ent{m[1], m[2]}
	}
	if len(latest) == 0 {
		return nil, fmt.Errorf("Forge 版本清单解析为空")
	}
	mcs := []string{}
	for mc := range latest {
		if isModernMC(mc) {
			mcs = append(mcs, mc)
		}
	}
	sort.Slice(mcs, func(i, j int) bool { return verFamilyGreater(mcs[i], mcs[j]) })
	out := []coreVersion{}
	for _, mc := range mcs {
		out = append(out, coreVersion{Version: mc, Label: "最新 " + latest[mc].build})
	}
	return out, nil
}

// latestForgeBuild 取指定 MC 版本的最新 Forge 构建号。
func latestForgeBuild(ctx context.Context, mcVer string) (string, error) {
	meta, err := httpGetTextAny(ctx, forgeMetadataCandidates(), 30*time.Second, 8<<20)
	if err != nil {
		return "", fmt.Errorf("获取 Forge 构建清单失败: %w", err)
	}
	build := ""
	for _, m := range forgeBuildRe.FindAllStringSubmatch(meta, -1) {
		if m[1] == mcVer {
			build = m[2]
		}
	}
	if build == "" {
		return "", fmt.Errorf("Forge 暂无 %s 的可用构建", mcVer)
	}
	return build, nil
}

// knownBedrockVersions 内置兜底版本（Mojang 无稳定版本清单 API）。
var knownBedrockVersions = []string{
	"1.21.94.2", "1.21.93.2", "1.21.92.2", "1.21.82.2",
	"1.21.62.2", "1.21.51.2", "1.21.50.10", "1.21.44.2",
	"1.21.2.2", "1.20.81.1", "1.20.72.1", "1.20.62.2",
}

// listBedrockVersions 尽力解析官方下载页 HTML，失败回退内置清单。
func listBedrockVersions(ctx context.Context) []coreVersion {
	out := []coreVersion{}
	if html, err := httpGetText(ctx, "https://www.minecraft.net/en-us/download/server/bedrock", 15*time.Second, 4<<20); err == nil {
		re := regexp.MustCompile(`bedrock-server-(\d+\.\d+\.\d+\.\d+)\.zip`)
		seen := map[string]bool{}
		for _, m := range re.FindAllStringSubmatch(html, -1) {
			v := m[1]
			if !seen[v] {
				seen[v] = true
				out = append(out, coreVersion{Version: v})
			}
		}
	}
	for _, v := range knownBedrockVersions {
		dup := false
		for _, e := range out {
			if e.Version == v {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, coreVersion{Version: v})
		}
	}
	return out
}

// ---- 下载源 ----

// rewriteSource 按 source 重写下载 URL：BMCLAPI 镜像 Mojang piston 与 Forge maven。
func rewriteSource(url, source string) string {
	if source != "bmclapi" {
		return url
	}
	for _, pair := range [][2]string{
		{"https://piston-meta.mojang.com", "https://bmclapi2.bangbang93.com"},
		{"https://piston-data.mojang.com", "https://bmclapi2.bangbang93.com"},
		{"https://launchermeta.mojang.com", "https://bmclapi2.bangbang93.com"},
		{"https://launcher.mojang.com", "https://bmclapi2.bangbang93.com"},
		{"https://resources.download.minecraft.net", "https://bmclapi2.bangbang93.com/assets"},
		{"https://maven.minecraftforge.net", "https://bmclapi2.bangbang93.com/maven"},
	} {
		url = strings.ReplaceAll(url, pair[0], pair[1])
	}
	return url
}

// ---- 安装 ----

// installCore 按核心类型下载部署。进度：Java/下载 0-70、Forge 安装 70-90、配置 90-95。
func (m *Module) installCore(t *installTask, s *McServer, req *createReq) error {
	t.mu.Lock()
	t.Step = "准备运行环境"
	t.Progress = 5
	t.mu.Unlock()

	if s.Kind == "bedrock" {
		return m.installBedrock(t, s, req.Source)
	}

	// Java 环境：优先复用/自动安装运行时管理中的 OpenJDK（联动软件商店链路）
	javaPath := s.JavaPath
	if javaPath == "" {
		javaPath = ResolveJava(m.db, m.dataDir, s.JavaMajor)
	}
	if javaPath == "" {
		t.logf("未找到 Java %d，开始自动安装（联动「运行时管理」）...", s.JavaMajor)
		path, err := rtm.EnsureJava(m.db, m.dataDir, s.JavaMajor)
		if err != nil {
			return fmt.Errorf("Java %d 准备失败: %w", s.JavaMajor, err)
		}
		javaPath = path
		t.logf("Java %d 安装完成: %s", s.JavaMajor, path)
	}
	s.JavaPath = javaPath
	m.db.Model(s).Update("java_path", javaPath)
	if out, _, _ := execx.Run("mcserver", 30*time.Second, javaPath, "-version"); out != "" {
		t.logf("Java 可用: %s", strings.TrimSpace(firstNonEmpty(out, "版本输出为空")))
	}

	t.mu.Lock()
	t.Step = "下载服务端核心"
	t.Progress = 15
	t.mu.Unlock()

	var err error
	switch s.Core {
	case "vanilla":
		err = m.installVanilla(t, s, req.Source)
	case "paper":
		err = m.installPaper(t, s)
	case "purpur":
		err = m.installPurpur(t, s)
	case "fabric":
		err = m.installFabric(t, s)
	case "forge":
		err = m.installForge(t, s, req.Source)
	default:
		err = fmt.Errorf("未知核心: %s", s.Core)
	}
	if err != nil {
		return err
	}

	t.mu.Lock()
	t.Step = "写入配置"
	t.Progress = 93
	t.mu.Unlock()
	writeJavaConfig(s)
	t.logf("eula.txt / server.properties 已写入（正版验证: %v）", !s.OfflineMode)
	return nil
}

// installVanilla 原版：manifest → 版本 JSON → server jar（SHA1 校验）。
func (m *Module) installVanilla(t *installTask, s *McServer, source string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var man struct {
		Versions []struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"versions"`
	}
	if err := httpGetJSONAny(ctx, manifestCandidates(source), &man); err != nil {
		return fmt.Errorf("获取版本清单失败: %w", err)
	}
	var vurl string
	for _, v := range man.Versions {
		if v.ID == s.MCVersion {
			vurl = v.URL // 版本 JSON 经 candidateURLs 走镜像→官方兜底
			break
		}
	}
	if vurl == "" {
		return fmt.Errorf("版本清单中未找到 %s", s.MCVersion)
	}
	var ver struct {
		Downloads struct {
			Server struct {
				URL  string `json:"url"`
				SHA1 string `json:"sha1"`
			} `json:"server"`
		} `json:"downloads"`
		JavaVersion struct {
			MajorVersion int `json:"majorVersion"`
		} `json:"javaVersion"`
	}
	verURLs := candidateURLs(vurl, source)
	if len(verURLs) > 1 {
		// 元数据必须与官方一致（镜像可能滞后甚至与包内容不匹配），官方优先、镜像兜底
		verURLs[0], verURLs[1] = verURLs[1], verURLs[0]
	}
	if err := httpGetJSONAny(ctx, verURLs, &ver); err != nil {
		return err
	}
	// 按 Mojang 元数据要求的 Java 大版本自动校正（如 26.3 需 Java 25，配置 21
	// 会在启动时报 UnsupportedClassVersionError），缺装则联动运行时管理自动安装
	if reqJava := ver.JavaVersion.MajorVersion; reqJava > 0 && reqJava != s.JavaMajor {
		t.logf("MC %s 需要 Java %d（实例配置 Java %d），自动切换", s.MCVersion, reqJava, s.JavaMajor)
		jp := ResolveJava(m.db, m.dataDir, reqJava)
		if jp == "" {
			path, err := rtm.EnsureJava(m.db, m.dataDir, reqJava)
			if err != nil {
				return fmt.Errorf("MC %s 需要 Java %d，自动安装失败: %w", s.MCVersion, reqJava, err)
			}
			jp = path
			t.logf("Java %d 安装完成: %s", reqJava, jp)
		}
		s.JavaMajor = reqJava
		s.JavaPath = jp
		m.db.Model(s).Updates(map[string]any{"java_major": reqJava, "java_path": jp})
		if out, _, _ := execx.Run("mcserver", 30*time.Second, jp, "-version"); out != "" {
			t.logf("Java 可用: %s", strings.TrimSpace(firstNonEmpty(out, "版本输出为空")))
		}
	}
	jar := ver.Downloads.Server.URL
	if jar == "" {
		return fmt.Errorf("版本 %s 未提供服务端下载", s.MCVersion)
	}
	return m.downloadJar(t, s, candidateURLs(jar, source), s.MCVersion, ver.Downloads.Server.SHA1, ctx)
}

// installPaper Paper：fill.papermc.io v3 下载服务取最新构建（SHA256 校验）。
func (m *Module) installPaper(t *installTask, s *McServer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var b struct {
		ID        int    `json:"id"`
		Channel   string `json:"channel"`
		Downloads map[string]struct {
			Name      string            `json:"name"`
			Checksums map[string]string `json:"checksums"`
			URL       string            `json:"url"`
		} `json:"downloads"`
	}
	if err := httpGetJSON(ctx, "https://fill.papermc.io/v3/projects/paper/versions/"+s.MCVersion+"/builds/latest", &b); err != nil {
		return fmt.Errorf("获取 Paper 构建失败: %w", err)
	}
	dl, ok := b.Downloads["server:default"]
	if !ok || dl.URL == "" {
		return fmt.Errorf("Paper %s 构建未提供服务端下载", s.MCVersion)
	}
	s.CoreVersion = strconv.Itoa(b.ID)
	m.db.Model(s).Update("core_version", s.CoreVersion)
	t.logf("选中 Paper 构建 #%d (%s)", b.ID, dl.Name)
	return m.downloadJar(t, s, []string{dl.URL}, s.MCVersion, dl.Checksums["sha256"], ctx)
}

// installPurpur Purpur：api.purpurmc.org 取最新构建。
func (m *Module) installPurpur(t *installTask, s *McServer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var v struct {
		Builds struct {
			Latest string   `json:"latest"`
			All    []string `json:"all"`
		} `json:"builds"`
	}
	base := "https://api.purpurmc.org/v2/purpur/" + s.MCVersion
	if err := httpGetJSON(ctx, base, &v); err != nil {
		return err
	}
	if v.Builds.Latest == "" {
		return fmt.Errorf("Purpur %s 暂无可用构建", s.MCVersion)
	}
	s.CoreVersion = v.Builds.Latest
	m.db.Model(s).Update("core_version", s.CoreVersion)
	url := fmt.Sprintf("%s/%s/download", base, v.Builds.Latest)
	return m.downloadJar(t, s, []string{url}, s.MCVersion, "", ctx)
}

// installFabric Fabric：官方 launcher jar（首次启动自动下载依赖库）。
func (m *Module) installFabric(t *installTask, s *McServer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := httpGetJSON(ctx, "https://meta.fabricmc.net/v2/versions/loader/"+s.MCVersion, &loaders); err != nil {
		return err
	}
	if len(loaders) == 0 {
		return fmt.Errorf("Fabric 暂不支持 %s", s.MCVersion)
	}
	loaderVer := loaders[0].Loader.Version
	var installers []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := httpGetJSON(ctx, "https://meta.fabricmc.net/v2/versions/installer", &installers); err != nil {
		return err
	}
	if len(installers) == 0 {
		return fmt.Errorf("Fabric 安装器清单获取失败")
	}
	instVer := installers[0].Version
	s.CoreVersion = loaderVer
	m.db.Model(s).Update("core_version", s.CoreVersion)
	url := fmt.Sprintf("https://meta.fabricmc.net/v2/versions/loader/%s/%s/%s/server/jar", s.MCVersion, loaderVer, instVer)
	return m.downloadJar(t, s, []string{url}, s.MCVersion, "", ctx)
}

// installForge Forge：下载 installer → java -jar installer --installServer（耗时较长）。
// 启动文件由 installer 生成（run.sh + user_jvm_args.txt），启动时探测。
func (m *Module) installForge(t *installTask, s *McServer, source string) error {
	n := mcVerNums(s.MCVersion)
	if len(n) < 2 || !isModernMC(s.MCVersion) {
		return fmt.Errorf("Forge 仅支持 1.17 及以上版本（旧版本请使用 Fabric）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	// promotions 已停更，从 maven-metadata 解析该 MC 版本的最新构建
	build, err := latestForgeBuild(ctx, s.MCVersion)
	if err != nil {
		return err
	}
	s.CoreVersion = build
	m.db.Model(s).Update("core_version", build)
	t.logf("选中 Forge %s 构建（最新）", build)

	installerURLs := candidateURLs(fmt.Sprintf("https://maven.minecraftforge.net/net/minecraftforge/forge/%s-%s/forge-%s-%s-installer.jar", s.MCVersion, build, s.MCVersion, build), source)
	installer := filepath.Join(s.Dir, "forge-installer.jar")
	t.logf("下载 installer ...")
	if err := downloadAny(ctx, installerURLs, installer, func(done, total int64) { setDLProgress(t, 18, 35, done, total) }); err != nil {
		return fmt.Errorf("installer 下载失败: %w", err)
	}
	t.mu.Lock()
	t.Step = "运行 Forge 安装器（需要联网下载依赖库，可能 5-20 分钟）"
	t.Progress = 40
	t.mu.Unlock()

	// 安装器必须用兼容版本的 Java 运行
	javaPath := s.JavaPath
	if javaPath == "" {
		javaPath = ResolveJava(m.db, m.dataDir, s.JavaMajor)
	}
	if javaPath == "" {
		path, err := rtm.EnsureJava(m.db, m.dataDir, s.JavaMajor)
		if err != nil {
			return fmt.Errorf("Java %d 准备失败: %w", s.JavaMajor, err)
		}
		javaPath = path
	}
	s.JavaPath = javaPath
	m.db.Model(s).Update("java_path", javaPath)

	out, code, err := execx.RunContext(ctx, "mcserver", javaPath, "-jar", installer, "--installServer")
	t.logf("installer exit=%d %s", code, summarize(out))
	if err != nil || code != 0 {
		return fmt.Errorf("Forge 安装失败(exit %d): %s", code, summarize(out))
	}
	_ = os.Remove(installer)

	// 记录启动 jar（旧版产出 *-shaded.jar；新版 run.sh 模式由启动探测决定）
	matches, _ := filepath.Glob(filepath.Join(s.Dir, "*-shaded.jar"))
	if len(matches) > 0 {
		s.JarFile = filepath.Base(matches[0])
		m.db.Model(s).Update("jar_file", s.JarFile)
	}
	// 内存参数写入 user_jvm_args.txt（存在则替换 -Xmx 行）
	writeForgeJvmArgs(s)
	return nil
}

// installBedrock BDS：下载 zip → 解压 → chmod → 预写 server.properties。
func (m *Module) installBedrock(t *installTask, s *McServer, source string) error {
	if strings.Contains(s.MCVersion, "-") || !regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`).MatchString(s.MCVersion) {
		return fmt.Errorf("基岩版版本号格式应为 x.y.z.w（如 1.21.51.2）")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	// BDS 无镜像源（BMCLAPI 不镜像），固定官方直连
	url := "https://minecraftbedrock.azureedge.net/bin-linux/bedrock-server-" + s.MCVersion + ".zip"
	t.logf("下载 BDS %s ...", s.MCVersion)
	zipPath := filepath.Join(s.Dir, "bds.zip")
	if err := downloadFile(ctx, url, zipPath, func(done, total int64) { setDLProgress(t, 10, 70, done, total) }); err != nil {
		return fmt.Errorf("BDS 下载失败: %w", err)
	}
	t.mu.Lock()
	t.Step = "解压基岩版服务端"
	t.Progress = 85
	t.mu.Unlock()
	if err := archive.UnZip(zipPath, s.Dir); err != nil {
		return fmt.Errorf("解压失败: %w", err)
	}
	_ = os.Remove(zipPath)
	bin := filepath.Join(s.Dir, "bedrock_server")
	if err := os.Chmod(bin, 0o755); err != nil {
		return fmt.Errorf("bedrock_server 加执行权限失败: %w", err)
	}
	upsertBedrockProps(s)
	s.JarFile = "bedrock_server"
	m.db.Model(s).Update("jar_file", s.JarFile)
	t.logf("基岩版服务端就绪（端口 %d UDP）", s.Port)
	return nil
}

// downloadJar 下载服务端 jar 并校验（按校验值长度自动选 SHA1(40)/SHA256(64)）。
// 镜像源可能短暂提供与元数据不符的旧构建：逐候选源「下载→校验→不符换下一源」，
// 全部候选耗尽才报错（downloadAny 只兜底下载失败，校验不符需在此处重试）。
// RUN-10：校验结果区分「已验证」与「仅下载成功」——元数据未提供摘要时不得
// 声称完整性校验通过，日志与告警如实标注未验证。
func (m *Module) downloadJar(t *installTask, s *McServer, urls []string, mcVer, checksum string, ctx context.Context) error {
	t.logf("下载 %s 核心 (%s) ...", s.Core, mcVer)
	jar := filepath.Join(s.Dir, "server.jar")
	verified, unverified, badSum := false, false, ""
	for i, u := range urls {
		if err := downloadFile(ctx, u, jar, func(done, total int64) { setDLProgress(t, 18, 88, done, total) }); err != nil {
			t.logf("来源 %d/%d 下载失败，尝试下一来源", i+1, len(urls))
			slog.Warn("MC 模块核心下载源失败，尝试下一候选", "url", truncURL(u), "err", err)
			continue
		}
		if checksum == "" {
			// 元数据未提供摘要：仅下载成功，不虚报校验通过（RUN-10）
			unverified = true
			break
		}
		sum, err := fileSum(jar, checksumAlgo(checksum))
		if err != nil {
			return err
		}
		if strings.EqualFold(sum, checksum) {
			verified = true
			break
		}
		badSum = sum
		t.logf("来源 %d/%d 校验不符（实际 %s=%s），尝试下一来源", i+1, len(urls), checksumAlgo(checksum), sum[:12])
		slog.Warn("MC 模块核心校验不符，尝试下一候选", "url", truncURL(u), "want", checksum, "got", sum)
	}
	if !verified && !unverified {
		if badSum != "" {
			return fmt.Errorf("完整性校验失败（sha=%s，已回退全部候选源）", badSum[:12])
		}
		return fmt.Errorf("核心下载失败：无可用来源")
	}
	if verified {
		t.logf("完整性校验通过")
	} else {
		t.logf("下载完成（来源未提供摘要，跳过完整性校验——制品未经验证）")
		slog.Warn("MC 模块核心未经验证（元数据无摘要），仅下载成功", "server", s.Name, "core", s.Core, "version", mcVer)
	}
	s.JarFile = "server.jar"
	m.db.Model(s).Update("jar_file", s.JarFile)
	return nil
}

// checksumAlgo 按十六进制长度选哈希算法：40 位 SHA1（Mojang 元数据），64 位 SHA256（Paper 等）。
func checksumAlgo(sum string) string {
	if len(sum) == 64 {
		return "sha256"
	}
	return "sha1"
}

func fileSum(path, algo string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var h hash.Hash
	if algo == "sha1" {
		h = sha1.New()
	} else {
		h = sha256.New()
	}
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func setDLProgress(t *installTask, base, span int, done, total int64) {
	if total <= 0 {
		return
	}
	p := base + int(float64(span)*float64(done)/float64(total))
	if p > base+span {
		p = base + span
	}
	t.mu.Lock()
	if p > t.Progress {
		t.Progress = p
	}
	t.mu.Unlock()
}

// ---- 配置文件 ----

// writeJavaConfig 写 eula.txt 与 server.properties。
func writeJavaConfig(s *McServer) {
	eula := "# 已由面板代为接受 Minecraft EULA（https://aka.ms/MinecraftEULA）\neula=true\n"
	_ = os.WriteFile(filepath.Join(s.Dir, "eula.txt"), []byte(eula), 0o644)
	upsertJavaProps(s)
}

// upsertJavaProps 更新 server.properties 关键项（保留其余用户配置）。
func upsertJavaProps(s *McServer) {
	vals := map[string]string{
		"server-port":     strconv.Itoa(s.Port),
		"motd":            s.Name,
		"online-mode":     boolStr(!s.OfflineMode),
		"max-players":     "20",
		"view-distance":   "10",
		"enable-rcon":     "false",
		"enable-query":    "false",
		"level-seed":      s.Seed,
		"spawn-protection": "16",
	}
	p := filepath.Join(s.Dir, "server.properties")
	lines := []string{}
	if data, err := os.ReadFile(p); err == nil {
		lines = strings.Split(string(data), "\n")
	}
	seen := map[string]bool{}
	out := []string{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		key := strings.SplitN(trimmed, "=", 2)[0]
		if v, ok := vals[key]; ok {
			out = append(out, key+"="+v)
			seen[key] = true
		} else {
			out = append(out, line)
		}
	}
	for k, v := range vals {
		if !seen[k] && v != "" {
			out = append(out, k+"="+v)
		}
	}
	_ = os.WriteFile(p, []byte(strings.Join(out, "\n")), 0o644)
}

// upsertBedrockProps 更新 BDS server.properties（首启前预写端口）。
func upsertBedrockProps(s *McServer) {
	p := filepath.Join(s.Dir, "server.properties")
	vals := map[string]string{
		"server-port":   strconv.Itoa(s.Port),
		"server-portv6": strconv.Itoa(s.Port + 1),
	}
	lines := []string{}
	if data, err := os.ReadFile(p); err == nil {
		lines = strings.Split(string(data), "\n")
	} else {
		lines = []string{
			"server-name=" + s.Name, "gamemode=survival", "difficulty=easy",
			"max-players=20", "online-mode=true", "allow-cheats=false",
		}
	}
	out := []string{}
	seen := map[string]bool{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key := strings.SplitN(trimmed, "=", 2)[0]
		if v, ok := vals[key]; ok {
			out = append(out, key+"="+v)
			seen[key] = true
		} else {
			out = append(out, line)
		}
	}
	for k, v := range vals {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	_ = os.WriteFile(p, []byte(strings.Join(out, "\n")), 0o644)
}

// writeForgeJvmArgs Forge：user_jvm_args.txt 中替换/追加内存参数。
func writeForgeJvmArgs(s *McServer) {
	p := filepath.Join(s.Dir, "user_jvm_args.txt")
	lines := []string{}
	if data, err := os.ReadFile(p); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			t := strings.TrimSpace(line)
			if t != "" && !strings.HasPrefix(t, "#") &&
				(strings.HasPrefix(t, "-Xms") || strings.HasPrefix(t, "-Xmx")) {
				continue
			}
			out := line
			lines = append(lines, out)
		}
	} else {
		lines = []string{"# Forge JVM 参数（面板维护 -Xms/-Xmx）"}
	}
	lines = append(lines, "-Xms"+strconv.Itoa(s.MinMem)+"M", "-Xmx"+strconv.Itoa(s.MaxMem)+"M")
	_ = os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// ---- HTTP 下载助手 ----

var dlUA = "clupanel-panel/" + core.Version

func newDLClient() *http.Client { return &http.Client{} }

func httpGetJSON(ctx context.Context, url string, out any) error {
	data, err := httpGetText(ctx, url, 30*time.Second, 32<<20)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(data), out); err != nil {
		return fmt.Errorf("响应解析失败: %w", err)
	}
	return nil
}

// httpGetJSONAny 依次尝试候选 URL 获取 JSON（镜像 → 官方兜底），返回最后错误。
func httpGetJSONAny(ctx context.Context, urls []string, out any) error {
	var last error
	for _, u := range urls {
		err := httpGetJSON(ctx, u, out)
		if err == nil {
			return nil
		}
		last = err
		slog.Warn("MC 模块清单源失败，尝试下一候选", "url", truncURL(u), "err", err)
	}
	return last
}

// downloadAny 依次尝试候选 URL 下载（镜像 → 官方兜底），首个成功即返回。
func downloadAny(ctx context.Context, urls []string, dest string, prog func(done, total int64)) error {
	var last error
	for i, u := range urls {
		err := downloadFile(ctx, u, dest, prog)
		if err == nil {
			if i > 0 {
				slog.Info("MC 模块镜像源回退成功", "url", truncURL(u))
			}
			return nil
		}
		last = err
		slog.Warn("MC 模块下载源失败，尝试下一候选", "url", truncURL(u), "err", err)
	}
	return fmt.Errorf("已尝试 %d 个下载源均失败: %w", len(urls), last)
}

func httpGetText(ctx context.Context, url string, timeout time.Duration, limit int64) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", dlUA)
	resp, err := newDLClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, truncURL(url))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// httpGetTextAny 依次尝试候选 URL 获取文本（镜像 → 官方兜底）。
func httpGetTextAny(ctx context.Context, urls []string, timeout time.Duration, limit int64) (string, error) {
	var last error
	for _, u := range urls {
		data, err := httpGetText(ctx, u, timeout, limit)
		if err == nil {
			return data, nil
		}
		last = err
		slog.Warn("MC 模块清单源失败，尝试下一候选", "url", truncURL(u), "err", err)
	}
	return "", last
}

// downloadFile 流式下载到 dest，prog 上报进度（重定向自动跟随，总时长由调用方 ctx 管控）。
func downloadFile(ctx context.Context, url, dest string, prog func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", dlUA)
	resp, err := newDLClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d (%s)", resp.StatusCode, truncURL(url))
	}
	total := resp.ContentLength
	if prog != nil {
		prog(0, total)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	var done int64
	buf := make([]byte, 128<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if prog != nil && total > 0 {
				prog(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if prog != nil {
		prog(done, done)
	}
	slog.Info("MC 模块下载完成", "url", truncURL(url), "size", done)
	return nil
}

func truncURL(u string) string {
	if len(u) > 120 {
		return u[:120] + "..."
	}
	return u
}

func summarize(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		s = s[len(s)-400:]
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
