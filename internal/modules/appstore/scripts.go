// 脚本类应用：仓库托管脚本一键安装 + 用户三方脚本包（元数据+参数声明，商店一等公民）。
// 存储为目录式脚本包：data/appstore/scripts/<key>/{install.sh, meta.json}；旧单文件 .sh 自动迁移。
package appstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

var scriptNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,62}$`)
var scriptParamRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
var scriptDigestRe = regexp.MustCompile(`^[a-f0-9]{64}$`)
var scriptPkgMu sync.Mutex

const scriptSnapshotParam = "panel_snapshot"

func snapshotParam(selection string) Param {
	return Param{Key: scriptSnapshotParam, Label: "已验证脚本快照（勿修改）", Def: selection, Required: true}
}

func validateScriptParams(params []Param) error {
	seen := map[string]bool{}
	for _, p := range params {
		if !scriptParamRe.MatchString(p.Key) || seen[p.Key] {
			return fmt.Errorf("参数 key 非法或重复: %s", p.Key)
		}
		seen[p.Key] = true
	}
	return nil
}

// Script parameters are data, never Bash source. Strip inherited protocol values
// and Bash startup hooks so a stale environment cannot supply omitted parameters.
func scriptEnvironment(base []string, p map[string]string) ([]string, error) {
	env := make([]string, 0, len(base)+len(p))
	for _, entry := range base {
		k, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(k, "PANEL_") || k == "BASH_ENV" || k == "ENV" || k == "SHELLOPTS" || k == "BASHOPTS" {
			continue
		}
		env = append(env, entry)
	}
	for k, v := range p {
		if !scriptParamRe.MatchString(k) || strings.ContainsRune(v, 0) {
			return nil, fmt.Errorf("脚本参数非法: %q", k)
		}
		env = append(env, "PANEL_PARAM_"+strings.ToUpper(k)+"="+v)
	}
	return env, nil
}

func scriptDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Both metadata and downloaded bytes are bound by the selection digest.
// Snapshots are never overwritten; the readable install.sh is only an editor/cache copy.
type scriptSnapshot struct {
	Definition remoteApp `json:"definition"`
	Content    string    `json:"content"`
}

func (m *Module) saveScriptSnapshot(def remoteApp, content string) (string, error) {
	if def.ScriptSHA256 != "" && def.ScriptSHA256 != scriptDigest([]byte(content)) {
		return "", fmt.Errorf("脚本 SHA256 不匹配")
	}
	raw, err := json.Marshal(scriptSnapshot{Definition: def, Content: content})
	if err != nil {
		return "", err
	}
	digest := scriptDigest(raw)
	dir := filepath.Join(m.scriptPkgDir(def.Key), "snapshots")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, digest+".json")
	if old, err := os.ReadFile(path); err == nil {
		if scriptDigest(old) != digest {
			return "", fmt.Errorf("脚本快照已损坏")
		}
		return digest, nil
	}
	return digest, writeScriptFile(path, raw, 0o600)
}

func writeScriptFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".script-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (m *Module) readScriptSnapshot(key string) (scriptSnapshot, error) {
	name, digest, ok := strings.Cut(strings.TrimPrefix(key, "custom:"), "@")
	if !ok || !scriptNameRe.MatchString(name) || !scriptDigestRe.MatchString(digest) {
		return scriptSnapshot{}, fmt.Errorf("请选择已验证的脚本快照并重试")
	}
	raw, err := os.ReadFile(filepath.Join(m.scriptPkgDir(name), "snapshots", digest+".json"))
	if err != nil {
		return scriptSnapshot{}, err
	}
	if scriptDigest(raw) != digest {
		return scriptSnapshot{}, fmt.Errorf("脚本快照摘要不匹配")
	}
	var snapshot scriptSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return snapshot, err
	}
	if snapshot.Definition.Key != name || snapshot.Definition.Kind != "script" {
		return snapshot, fmt.Errorf("脚本快照身份不匹配")
	}
	return snapshot, validateScriptParams(snapshot.Definition.Params)
}

func (m *Module) selectedScript(def remoteApp) (string, error) {
	meta := readScriptMeta(m.scriptPkgDir(def.Key), def.Key)
	key := def.Key + "@" + meta.Snapshot
	snapshot, err := m.readScriptSnapshot(key)
	if err != nil {
		return "", err
	}
	if !meta.Managed || !sameCatalog([]remoteApp{snapshot.Definition}, []remoteApp{def}) {
		return "", fmt.Errorf("脚本元数据尚未同步")
	}
	return key, nil
}

func (m *Module) snapshotTemplate(key string) *Template {
	snapshot, err := m.readScriptSnapshot(key)
	if err != nil {
		return nil
	}
	allowed := false
	if strings.HasPrefix(key, "custom:") {
		_, err := os.Stat(filepath.Join(m.scriptPkgDir(snapshot.Definition.Key), "install.sh"))
		allowed = err == nil && !readScriptMeta(m.scriptPkgDir(snapshot.Definition.Key), snapshot.Definition.Key).Managed
	} else {
		for _, src := range m.loadSources() {
			if !src.Enabled {
				continue
			}
			for _, def := range src.Cache {
				if def.Key == snapshot.Definition.Key && def.Kind == "script" {
					allowed = true
				}
			}
		}
	}
	if !allowed {
		return nil
	}
	tpl := remoteToTemplate(snapshot.Definition)
	tpl.Key, tpl.Script = key, snapshot.Content
	return tpl
}

// ScriptMeta 三方脚本包元数据（商店展示 + 参数表单声明）。
type ScriptMeta struct {
	Name     string  `json:"name"`  // 包 key（小写字母数字_-）
	Title    string  `json:"title"` // 显示名
	Desc     string  `json:"desc"`
	Version  string  `json:"version"`
	Category string  `json:"category"` // 分类（前端聚合筛选）
	Icon     string  `json:"icon"`     // 图标（emoji/单字，可空）
	Params   []Param `json:"params"`   // 参数声明（安装时表单）
	Updated  string  `json:"updated"`
	Managed  bool    `json:"managed,omitempty"`  // 仓库源同步生成的托管包（本地脚本列表不重复展示）
	Snapshot string  `json:"snapshot,omitempty"` // 元数据与脚本的 SHA256 绑定
}

func (m *Module) scriptsDir() string {
	// 绝对路径：bash 子进程的 cwd 可能与面板工作目录不同，相对路径会找不到文件
	d, err := filepath.Abs(filepath.Join(m.dataDir, "appstore", "scripts"))
	if err != nil {
		return filepath.Join(m.dataDir, "appstore", "scripts")
	}
	return d
}

func (m *Module) scriptPkgDir(name string) string {
	return filepath.Join(m.scriptsDir(), name)
}

// readScriptMeta 读取脚本包元数据（缺失时返回仅含 name 的默认值）。
func readScriptMeta(dir, name string) ScriptMeta {
	meta := ScriptMeta{Name: name, Title: name}
	if b, err := os.ReadFile(filepath.Join(dir, "meta.json")); err == nil {
		var m ScriptMeta
		if json.Unmarshal(b, &m) == nil && m.Name == name {
			return m
		}
	}
	return meta
}

// migrateLegacyScript 旧单文件 <name>.sh 迁移为目录式脚本包（一次性，成功后删除旧文件）。
// 仅对有 meta.json 目录包冲突场景外的情况生效——平铺文件若是仓库脚本安装留下的执行快照
// （数据库存在同名 script 实例），保持快照原样不迁移（迁移会产生幽灵本地脚本包）。
func (m *Module) migrateLegacyScript(name string) {
	old := filepath.Join(m.scriptsDir(), name+".sh")
	if _, err := os.Stat(old); err != nil {
		return
	}
	// 数据库有同名 script 实例 → 该平铺文件是安装快照，不迁移
	var count int64
	m.db.Model(&AppInst{}).Where("name = ? AND kind = ?", name, "script").Count(&count)
	if count > 0 {
		return
	}
	dir := m.scriptPkgDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	if b, err := os.ReadFile(old); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "install.sh"), b, 0o700)
		meta := ScriptMeta{Name: name, Title: name, Updated: time.Now().Format("2006-01-02 15:04")}
		if raw, jerr := json.Marshal(meta); jerr == nil {
			_ = os.WriteFile(filepath.Join(dir, "meta.json"), raw, 0o600)
		}
		_ = os.Remove(old)
		slog.Info("旧版脚本已迁移为脚本包", "name", name)
	}
}

// scriptContent 读取脚本包内容（含旧单文件迁移兜底）。
func (m *Module) scriptContent(name string) (string, error) {
	if !scriptNameRe.MatchString(name) {
		return "", fmt.Errorf("脚本名非法")
	}
	m.migrateLegacyScript(name)
	b, err := os.ReadFile(filepath.Join(m.scriptPkgDir(name), "install.sh"))
	if err != nil {
		return "", fmt.Errorf("脚本不存在")
	}
	return string(b), nil
}

// customTemplate 将自定义脚本包转为商店模板（key = custom:<name>，统一走 install 引擎）。
func (m *Module) customTemplate(name string) *Template {
	if !scriptNameRe.MatchString(name) {
		return nil
	}
	m.migrateLegacyScript(name)
	dir := m.scriptPkgDir(name)
	content, err := os.ReadFile(filepath.Join(dir, "install.sh"))
	if err != nil {
		return nil
	}
	meta := readScriptMeta(dir, name)
	def := remoteApp{Key: name, Name: meta.Title, Desc: meta.Desc, Kind: "script", Version: meta.Version, Params: meta.Params, Script: string(content)}
	digest, err := m.saveScriptSnapshot(def, string(content))
	if err != nil {
		return nil
	}
	return &Template{
		Key:    "custom:" + name,
		Name:   meta.Title,
		Desc:   meta.Desc,
		Kind:   "script",
		Params: append(append([]Param(nil), meta.Params...), snapshotParam("custom:"+name+"@"+digest)),
		Script: string(content),
	}
}

// resolveScriptContent 模板 Script 字段：https URL 则拉取（仓库托管），否则视为内嵌内容。
// E3：仅允许 HTTPS——脚本内容将以 root 执行，明文 HTTP 信道可被中间人注入命令；
// 拉取结果做 HTML 检测：部分平台 raw 形式错误时返回网页而非脚本，防止把 HTML 当 bash 执行。
func resolveScriptContent(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("脚本内容为空")
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if !strings.HasPrefix(s, "https://") {
			return "", fmt.Errorf("脚本地址必须为 HTTPS（脚本将以 root 执行，明文 HTTP 信道可被篡改）: %s", s)
		}
		client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || len(via) >= 10 {
				return fmt.Errorf("不安全或过多的脚本重定向")
			}
			return nil
		}}
		resp, err := client.Get(s)
		if err != nil {
			return "", fmt.Errorf("脚本下载失败: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("脚本下载失败: HTTP %d", resp.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		if err != nil {
			return "", err
		}
		if len(b) > 4<<20 {
			return "", fmt.Errorf("脚本超过 4MB 上限")
		}
		content := string(b)
		if ct := resp.Header.Get("Content-Type"); strings.Contains(ct, "text/html") || strings.HasPrefix(strings.TrimSpace(content), "<!DOCTYPE") || strings.HasPrefix(strings.TrimSpace(content), "<html") {
			return "", fmt.Errorf("该地址返回的是网页而非脚本文件（请使用仓库 raw 直链，如 /-/git/raw/main/... 或 raw.githubusercontent.com/...）")
		}
		return content, nil
	}
	return s, nil
}

// parsePanelInfo 从脚本输出提取 PANEL_INFO_*= 登录信息标记（URL/USER/PASS）。
// 脚本应用用它向面板回显登录地址与凭据（同名标记后值覆盖前值）。
// PANEL_INFO_PORT=80,443（可多行）收集到 info["PORTS"]（逗号分隔），供安装后自动放行。
func parsePanelInfo(out []byte) map[string]string {
	info := map[string]string{}
	var ports []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "PANEL_INFO_PORT="); ok {
			for _, s := range strings.Split(v, ",") {
				s = strings.TrimSpace(s)
				n, err := strconv.Atoi(s)
				if err == nil && n >= 1 && n <= 65535 {
					ports = append(ports, s)
				}
			}
			continue
		}
		for _, k := range []string{"URL", "USER", "PASS"} {
			if v, ok := strings.CutPrefix(line, "PANEL_INFO_"+k+"="); ok && strings.TrimSpace(v) != "" {
				info[k] = strings.TrimSpace(v)
			}
		}
	}
	if len(ports) > 0 {
		info["PORTS"] = strings.Join(ports, ",")
	}
	return info
}

// splitScriptOutput runs before persistence or error-tail construction. The JSON
// side channel preserves arbitrary passwords (including whitespace and newlines).
// Legacy one-line markers are accepted but never copied into ordinary logs.
func splitScriptOutput(out []byte, info map[string]string, params map[string]string) string {
	secrets := []string{info["PASS"]}
	for _, line := range strings.Split(string(out), "\n") {
		if _, value, ok := strings.Cut(line, "PANEL_INFO_PASS="); ok { secrets = append(secrets, value) }
	}
	for _, v := range params {
		secrets = append(secrets, v)
	}
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "PANEL_INFO_") {
			continue
		}
		lines = append(lines, line)
	}
	clean := strings.Join(lines, "\n")
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		clean = strings.ReplaceAll(clean, secret, "[REDACTED]")
		// Also suppress individual lines of multiline values and JSON-escaped forms.
		for _, part := range strings.Split(secret, "\n") {
			if part != "" {
				clean = strings.ReplaceAll(clean, part, "[REDACTED]")
			}
		}
		quoted, _ := json.Marshal(secret)
		if len(quoted) > 2 {
			clean = strings.ReplaceAll(clean, string(quoted[1:len(quoted)-1]), "[REDACTED]")
		}
	}
	return clean
}

// installScript executes verified bytes, never a URL or substituted source.
func (m *Module) installScript(tpl *Template, name string, p map[string]string) (string, map[string]string, error) {
	if !scriptNameRe.MatchString(name) {
		return "", nil, fmt.Errorf("实例名非法")
	}
	content := tpl.Script
	definitions := tpl.Params
	for _, prm := range tpl.Params {
		if prm.Key != scriptSnapshotParam { continue }
		selection := p[scriptSnapshotParam]
		base, _, _ := strings.Cut(selection, "@")
		if base != tpl.Key { return "", nil, fmt.Errorf("脚本快照缺失或与所选应用不匹配，请刷新后重新选择") }
		snapshot, err := m.readScriptSnapshot(selection)
		if err != nil { return "", nil, err }
		content, definitions = snapshot.Content, snapshot.Definition.Params
	}
	if strings.Contains(tpl.Key, "@") {
		snapshot, err := m.readScriptSnapshot(tpl.Key)
		if err != nil { return "", nil, err }
		content, definitions = snapshot.Content, snapshot.Definition.Params
	}
	if strings.HasPrefix(strings.TrimSpace(content), "https://") || strings.HasPrefix(strings.TrimSpace(content), "http://") {
		return "", nil, fmt.Errorf("脚本未绑定已验证快照，请刷新商店后重新选择")
	}
	if err := validateScriptParams(tpl.Params); err != nil {
		return "", nil, err
	}
	params := map[string]string{}
	for _, prm := range definitions {
		params[prm.Key] = prm.Def
	}
	for k, v := range p {
		if k != scriptSnapshotParam { params[k] = v }
	}
	env, err := scriptEnvironment(os.Environ(), params)
	if err != nil {
		return "", nil, err
	}
	dir := m.scriptsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	runDir, err := os.MkdirTemp(dir, ".run-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(runDir)
	// Remove old parameter-expanded snapshots left by previous executor versions.
	_ = os.Remove(filepath.Join(dir, name+".sh"))
	path := filepath.Join(runDir, "install.sh")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", nil, err
	}
	infoPath := filepath.Join(runDir, "info.json")
	if err := os.WriteFile(infoPath, nil, 0o600); err != nil {
		return "", nil, err
	}
	cmd := exec.Command("bash", path)
	cmd.Dir = runDir
	cmd.Env = append(env, "PANEL_APP_NAME="+name, "PANEL_INFO_FILE="+infoPath)
	out, runErr := CaptureRun(cmd, 30*time.Minute)
	info := parsePanelInfo(out)
	// RUN-09：凭据文件先查大小再读——异常/恶意脚本写超大文件时不读入内存
	//（此前 ReadFile 全量读入后才检查 64KiB 上限）。
	var infoBytes []byte
	if st, serr := os.Stat(infoPath); serr == nil && st.Size() <= 64<<10 {
		infoBytes, _ = os.ReadFile(infoPath)
	}
	if len(infoBytes) > 0 {
		var private map[string]string
		if json.Unmarshal(infoBytes, &private) != nil {
			// Unknown/partially written credentials cannot safely be redacted.
			out = []byte("脚本凭据通道无效；已抑制输出")
			runErr = fmt.Errorf("脚本凭据通道无效")
		} else {
			for _, k := range []string{"URL", "USER", "PASS", "PORTS"} {
				if v, ok := private[k]; ok {
					info[k] = v
				}
			}
		}
	}
	clean := splitScriptOutput(out, info, params)
	logPath := filepath.Join(dir, name+".sh.log")
	if err := writeScriptFile(logPath, []byte(clean), 0o600); err != nil {
		return "", nil, fmt.Errorf("保存脚本日志失败")
	}
	if runErr != nil {
		slog.Warn("脚本应用安装失败", "app", name)
		return "", nil, fmt.Errorf("脚本执行失败（日志见 %s.sh.log）: %s", name, tailStr(clean, 300))
	}
	slog.Info("脚本应用安装完成", "app", name)
	return "脚本执行成功（日志 data/appstore/scripts/" + name + ".sh.log）", info, nil
}

func tailStr(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

// syncScriptPkgDirs 将仓库源清单中的脚本类应用同步为本地安装目录
// data/appstore/scripts/<key>/{install.sh, meta.json}（meta 带 managed 标记）。
//   - force=true（清单有更新/手动刷新）：重新拉取脚本并覆盖托管目录，源分支的脚本更新随之落地；
//   - force=false：仅补建缺失的目录（全部就位时不产生任何下载）。
//
// 用户自建同名脚本包（meta 无 managed 标记）一律不触碰。单个应用失败仅记日志，不影响其他应用。
func (m *Module) syncScriptPkgDirs(defs []remoteApp, force bool) {
	for _, def := range defs {
		if def.Kind != "script" || strings.TrimSpace(def.Script) == "" {
			continue
		}
		m.materializeScriptPkg(def, force)
	}
}

// materializeScriptPkg 为单个脚本应用生成/更新本地安装目录（见 syncScriptPkgDirs）。
func (m *Module) materializeScriptPkg(def remoteApp, force bool) {
	if !nameRe.MatchString(def.Key) || validateScriptParams(def.Params) != nil {
		return
	}
	scriptPkgMu.Lock()
	defer scriptPkgMu.Unlock()
	dir := m.scriptPkgDir(def.Key)
	metaPath := filepath.Join(dir, "meta.json")
	haveMeta := false
	if b, err := os.ReadFile(metaPath); err == nil {
		haveMeta = true
		var meta ScriptMeta
		if json.Unmarshal(b, &meta) == nil && !meta.Managed {
			return // 用户自建同名脚本包，不触碰
		}
	}
	var content string
	// Reuse only immutable verified bytes, never the editable cache copy. Metadata
	// is still republished below even when the script itself has not changed.
	if haveMeta && !force {
		meta := readScriptMeta(dir, def.Key)
		if old, err := m.readScriptSnapshot(def.Key + "@" + meta.Snapshot); err == nil && old.Definition.Script == def.Script && old.Definition.ScriptSHA256 == def.ScriptSHA256 {
			content = old.Content
		}
	}
	if content == "" {
		var err error
		content, err = resolveScriptContent(def.Script)
		if err != nil {
			slog.Warn("脚本应用安装目录生成失败", "app", def.Key, "err", err.Error())
			return
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		slog.Warn("脚本应用安装目录创建失败", "app", def.Key, "err", err.Error())
		return
	}
	digest, err := m.saveScriptSnapshot(def, content)
	if err != nil {
		slog.Warn("脚本快照校验失败", "app", def.Key, "err", err.Error())
		return
	}
	if force || !haveMeta {
		if err := writeScriptFile(filepath.Join(dir, "install.sh"), []byte(content), 0o700); err != nil {
			slog.Warn("脚本应用安装目录写入失败", "app", def.Key, "err", err.Error())
			return
		}
	}
	meta := ScriptMeta{
		Name: def.Key, Title: def.Name, Desc: def.Desc, Version: def.Version,
		Category: def.Category, Icon: def.Icon, Params: def.Params,
		Updated: time.Now().Format("2006-01-02 15:04"), Managed: true, Snapshot: digest,
	}
	raw, _ := json.Marshal(meta)
	if err := writeScriptFile(metaPath, raw, 0o600); err != nil {
		slog.Warn("脚本元数据写入失败", "app", def.Key, "err", err.Error())
	}
}

// maxScriptOutput 脚本输出字节上限（RUN-09 字节预算）：超限丢弃后续输出并打标记，
// 防异常/恶意脚本的无界输出撑爆内存（此前 strings.Builder 无界聚合）。
const maxScriptOutput = 8 << 20

// boundedBuilder 带字节上限的输出聚合：写满后丢弃后续内容（Write 始终返回成功，
// 不阻塞脚本执行），String 末尾追加截断标记。
type boundedBuilder struct {
	sb strings.Builder
}

func (b *boundedBuilder) Write(p []byte) (int, error) {
	if b.sb.Len() < maxScriptOutput {
		room := maxScriptOutput - b.sb.Len()
		if len(p) > room {
			p = p[:room]
		}
		b.sb.Write(p)
	}
	return len(p), nil
}

func (b *boundedBuilder) String() string {
	s := b.sb.String()
	if b.sb.Len() >= maxScriptOutput {
		s += "\n…[输出超过 8MB 已截断]"
	}
	return s
}

// CaptureRun 包装 cmd 运行并捕获合并输出（RUN-09：输出按字节预算截断）。
func CaptureRun(cmd *exec.Cmd, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	done := make(chan error, 1)
	cmd.WaitDelay = 2 * time.Second
	var buf boundedBuilder
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return []byte(buf.String()), err
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-done // Wait for output writers before reading/cleaning private temporary files.
		return []byte(buf.String()), fmt.Errorf("脚本执行超时（%s）", timeout)
	}
}

// ---- 三方脚本包 CRUD ----

// listCustomScripts 列出脚本包（仅目录式 <key>/{install.sh,meta.json}，即用户上传的包；
// 平铺 <实例名>.sh 是仓库脚本安装的执行快照，不在此展示）。
func (m *Module) listCustomScripts(c *gin.Context) {
	dir := m.scriptsDir()
	items := []gin.H{}
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			if !e.IsDir() || !scriptNameRe.MatchString(e.Name()) {
				continue
			}
			name := e.Name()
			m.migrateLegacyScript(name)
			pkgDir := m.scriptPkgDir(name)
			// 仓库源同步生成的托管脚本包不在「脚本管理」重复展示（商店清单里已有同名应用）
			if meta := readScriptMeta(pkgDir, name); meta.Managed {
				continue
			}
			content, err := os.ReadFile(filepath.Join(pkgDir, "install.sh"))
			if err != nil {
				continue
			}
			meta := readScriptMeta(pkgDir, name)
			head := string(content)
			if len(head) > 160 {
				head = head[:160]
			}
			items = append(items, gin.H{
				"name":     meta.Name,
				"title":    meta.Title,
				"desc":     meta.Desc,
				"version":  meta.Version,
				"category": meta.Category,
				"params":   meta.Params,
				"head":     strings.SplitN(head, "\n", 2)[0],
				"size":     len(content),
				"updated":  meta.Updated,
			})
		}
	}
	core.OK(c, items)
}

// saveCustomScript 新建/更新脚本包（元数据 + 内容）。
func (m *Module) saveCustomScript(c *gin.Context) {
	var req struct {
		Name     string  `json:"name" binding:"required"`
		Title    string  `json:"title"`
		Desc     string  `json:"desc"`
		Version  string  `json:"version"`
		Category string  `json:"category"`
		Icon     string  `json:"icon"`
		Params   []Param `json:"params"`
		Content  string  `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	name := strings.TrimSuffix(strings.TrimSpace(req.Name), ".sh")
	if !scriptNameRe.MatchString(name) {
		core.Err(c, 400, "脚本名仅允许小写字母数字_-（2-64 位）")
		return
	}
	if len(req.Content) > 1<<20 {
		core.Err(c, 400, "脚本内容超过 1MB 上限")
		return
	}
	if err := validateScriptParams(req.Params); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	dir := m.scriptPkgDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "install.sh"), []byte(req.Content), 0o700); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = name
	}
	meta := ScriptMeta{Name: name, Title: title, Desc: strings.TrimSpace(req.Desc), Version: strings.TrimSpace(req.Version), Category: strings.TrimSpace(req.Category), Icon: strings.TrimSpace(req.Icon), Params: req.Params, Updated: time.Now().Format("2006-01-02 15:04")}
	raw, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), raw, 0o600); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	// 旧版同名单文件日志一并清理
	_ = os.Remove(filepath.Join(m.scriptsDir(), name+".sh.log"))
	slog.Info("脚本包已保存", "name", name, "by", c.GetString("user"))
	core.OK(c, gin.H{"name": name})
}

// getCustomScript 读取脚本包（编辑回填：元数据 + 内容）。
func (m *Module) getCustomScript(c *gin.Context) {
	name := c.Param("name")
	if !scriptNameRe.MatchString(name) {
		core.Err(c, 400, "脚本名非法")
		return
	}
	m.migrateLegacyScript(name)
	dir := m.scriptPkgDir(name)
	content, err := os.ReadFile(filepath.Join(dir, "install.sh"))
	if err != nil {
		core.Err(c, 404, "脚本不存在")
		return
	}
	meta := readScriptMeta(dir, name)
	core.OK(c, gin.H{"name": meta.Name, "title": meta.Title, "desc": meta.Desc, "version": meta.Version, "category": meta.Category, "params": meta.Params, "content": string(content), "updated": meta.Updated})
}

// deleteCustomScript 删除脚本包（及其日志）。
func (m *Module) deleteCustomScript(c *gin.Context) {
	name := c.Param("name")
	if !scriptNameRe.MatchString(name) {
		core.Err(c, 400, "脚本名非法")
		return
	}
	_ = os.RemoveAll(m.scriptPkgDir(name))
	_ = os.Remove(filepath.Join(m.scriptsDir(), name+".sh"))
	_ = os.Remove(filepath.Join(m.scriptsDir(), name+".sh.log"))
	slog.Info("脚本包已删除", "name", name, "by", c.GetString("user"))
	core.OK(c, nil)
}

// runCustomScript 直接运行脚本包（登记为 script 类应用实例；商店统一安装走 POST /apps custom: 前缀）。
func (m *Module) runCustomScript(c *gin.Context) {
	name := c.Param("name")
	if !scriptNameRe.MatchString(name) {
		core.Err(c, 400, "脚本名非法")
		return
	}
	var req struct {
		Instance string            `json:"instance" binding:"required"`
		Params   map[string]string `json:"params"`
		// G5：防火墙自动放行改为可选（与 compose 安装一致）
		OpenFirewall bool `json:"open_firewall"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !nameRe.MatchString(req.Instance) {
		core.Err(c, 400, "实例名非法（小写字母数字短横线，3-40 位）")
		return
	}
	var count int64
	m.db.Model(&AppInst{}).Where("name = ?", req.Instance).Count(&count)
	if count > 0 {
		core.Err(c, 400, "同名实例已存在")
		return
	}
	content, err := m.scriptContent(name)
	if err != nil {
		core.Err(c, 404, err.Error())
		return
	}
	meta := readScriptMeta(m.scriptPkgDir(name), name)
	tpl := &Template{Key: "script:" + name, Name: name, Kind: "script", Script: content, Params: meta.Params}
	p := orParams(req.Params)
	status, info, err := m.installScript(tpl, req.Instance, p)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	row := AppInst{Name: req.Instance, AppKey: tpl.Key, Kind: "script"}
	row.LoginURL, row.LoginUser, row.LoginPass = info["URL"], info["USER"], info["PASS"]
	if req.OpenFirewall {
		if opened, tool := autoOpenAppPorts(tpl.Key, "script", p, info, ""); len(opened) > 0 {
			row.OpenPorts = strings.Join(opened, ",")
			status += "；已自动放行端口 " + strings.Join(opened, ", ") + "（" + tool + "）"
		}
	}
	if data, jerr := json.Marshal(p); jerr == nil {
		row.Params = string(data)
	}
	if err := m.db.Create(&row).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, gin.H{"app": appView(&row), "status": status})
}

// scriptLog 查看脚本运行日志。
func (m *Module) scriptLog(c *gin.Context) {
	name := c.Param("name")
	if !scriptNameRe.MatchString(name) {
		core.Err(c, 400, "脚本名非法")
		return
	}
	data, err := os.ReadFile(filepath.Join(m.scriptsDir(), name+".sh.log"))
	if err != nil {
		core.OK(c, gin.H{"log": ""})
		return
	}
	// Defense in depth for legacy marker-based logs (historical free-form leaked
	// secrets still require explicit operator-led log removal/credential rotation).
	core.OK(c, gin.H{"log": splitScriptOutput(data, parsePanelInfo(data), nil)})
}

// fetchScriptContent 代理拉取仓库托管脚本内容（面板侧请求避免浏览器跨域），
// 返回内容供上传对话框回填；仅 http(s)，上限 4MB。
func (m *Module) fetchScriptContent(c *gin.Context) {
	var req struct {
		URL string `json:"url" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	content, err := resolveScriptContent(req.URL)
	if err != nil {
		core.Err(c, 500, "拉取失败: "+err.Error())
		return
	}
	slog.Info("仓库脚本内容已获取", "url", req.URL, "by", c.GetString("user"))
	core.OK(c, gin.H{"content": content})
}

// registerScriptRoutes 注册脚本应用路由（挂到已有 apps 组）。
func (m *Module) registerScriptRoutes(g gin.IRouter) {
	g.POST("/scripts/fetch", m.fetchScriptContent)
	g.GET("/scripts", m.listCustomScripts)
	g.POST("/scripts", m.saveCustomScript)
	g.GET("/scripts/:name", m.getCustomScript)
	g.DELETE("/scripts/:name", m.deleteCustomScript)
	g.POST("/scripts/:name/run", m.runCustomScript)
	g.GET("/scripts/:name/log", m.scriptLog)
}
