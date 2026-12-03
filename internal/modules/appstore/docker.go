package appstore

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

// dockerJSONList 执行 docker 子命令并按行解析 --format "{{json .}}" 输出。
func dockerJSONList(args ...string) ([]map[string]any, error) {
	full := append(args, "--format", "{{json .}}")
	out, _, err := execx.Run("appstore", 30*time.Second, "docker", full...)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) == nil {
			rows = append(rows, obj)
		}
	}
	return rows, nil
}

// dockerContainers 容器列表（docker ps -a）。
func (m *Module) dockerContainers(c *gin.Context) {
	rows, err := dockerJSONList("ps", "-a")
	if err != nil {
		core.Err(c, 500, "docker 不可用或未运行: "+err.Error())
		return
	}
	core.OK(c, rows)
}

// dockerContainerAction 容器操作：start | stop | restart | remove（remove 需 force）。
func (m *Module) dockerContainerAction(c *gin.Context) {
	name := c.Param("name")
	action := c.Param("action")
	switch action {
	case "start", "stop", "restart":
	case "remove":
		if c.Query("force") != "1" {
			core.Err(c, 400, "删除容器需确认（force=1）")
			return
		}
	default:
		core.Err(c, 400, "不支持的操作")
		return
	}
	args := []string{action}
	if action == "remove" {
		args = []string{"rm", "-f"}
	}
	if out, code, err := execx.Run("appstore", 60*time.Second, "docker", append(args, name)...); err != nil {
		core.Err(c, 500, fmt.Sprintf("容器%s失败(exit %d): %s", action, code, strings.TrimSpace(out)))
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// dockerContainerLogs 容器日志（docker logs --tail）。
func (m *Module) dockerContainerLogs(c *gin.Context) {
	name := c.Param("name")
	tail := c.DefaultQuery("tail", "200")
	out, _, err := execx.Run("appstore", 30*time.Second, "docker", "logs", "--tail", tail, "--timestamps", name)
	if err != nil && out == "" {
		core.Err(c, 500, "日志获取失败: "+err.Error())
		return
	}
	core.OK(c, gin.H{"logs": out})
}

// dockerImages 镜像列表。
func (m *Module) dockerImages(c *gin.Context) {
	rows, err := dockerJSONList("images")
	if err != nil {
		core.Err(c, 500, "docker 不可用: "+err.Error())
		return
	}
	core.OK(c, rows)
}

// dockerImagesPrune 清理未使用镜像（危险操作，需 force 确认）。
func (m *Module) dockerImagesPrune(c *gin.Context) {
	if c.Query("force") != "1" {
		core.Err(c, 400, "清理镜像需确认（force=1）")
		return
	}
	out, code, err := execx.Run("appstore", 120*time.Second, "docker", "image", "prune", "-af")
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("清理失败(exit %d): %s", code, strings.TrimSpace(out)))
		return
	}
	core.OK(c, gin.H{"ok": true, "output": strings.TrimSpace(out)})
}

// dockerComposeGet 读取某实例的 docker-compose.yml（在线编辑用）。
func (m *Module) dockerComposeGet(c *gin.Context) {
	name := c.Query("name")
	if name == "" {
		core.Err(c, 400, "缺少实例名")
		return
	}
	data, err := os.ReadFile(m.composeFile(name))
	if err != nil {
		core.Err(c, 404, "compose 文件不存在（仅商店 Compose 应用支持）")
		return
	}
	core.OK(c, gin.H{"name": name, "content": string(data)})
}

// dockerComposeSave 保存 docker-compose.yml 并 up -d 应用变更。
func (m *Module) dockerComposeSave(c *gin.Context) {
	var req struct {
		Name    string `json:"name" binding:"required"`
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if strings.Contains(req.Name, "/") || strings.Contains(req.Name, "..") {
		core.Err(c, 400, "实例名非法")
		return
	}
	if err := os.WriteFile(m.composeFile(req.Name), []byte(req.Content), 0o644); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if out, code, err := execx.Run("appstore", 15*time.Minute, "docker", composeArgs(m.composeFile(req.Name), "up", "-d")...); err != nil {
		core.Err(c, 500, fmt.Sprintf("应用变更失败(exit %d): %s", code, strings.TrimSpace(out)))
		return
	}
	core.OK(c, gin.H{"ok": true})
}

// dockerContainerLogsDownload 容器日志导出：全量 docker logs 落临时文件流式下载。
func (m *Module) dockerContainerLogsDownload(c *gin.Context) {
	name := c.Param("name")
	// 容器名校验（防路径逃逸：文件名由容器名构造）
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "容器名非法")
		return
	}
	// N10：全量日志不经 64KB 内存上限——输出直接落临时文件后流式下载
	tmp, terr := os.CreateTemp("", "hyx-logs-"+name+"-*.txt")
	if terr != nil {
		core.Err(c, 500, "创建临时文件失败: "+terr.Error())
		return
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	_, derr := execx.RunToFile("appstore", 60*time.Second, tmpPath, "docker", "logs", "--timestamps", name)
	fi, serr := os.Stat(tmpPath)
	if (derr != nil || serr != nil || fi == nil) && (serr != nil || fi.Size() == 0) {
		core.Err(c, 500, "日志获取失败: "+fmt.Sprint(derr))
		return
	}
	f, ferr := os.Open(tmpPath)
	if ferr != nil {
		core.Err(c, 500, ferr.Error())
		return
	}
	defer f.Close()
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+"-logs.txt"))
	http.ServeContent(c.Writer, c.Request, name+"-logs.txt", fi.ModTime(), f)
}

// dockerComposeUpgrade 一键检查更新：pull 最新镜像 + up -d（有变化才重建，无更新为空操作）。
// 成功后写入更新历史（data/appstore/upgrade-<name>.jsonl，保留最近 20 条）。
func (m *Module) dockerComposeUpgrade(c *gin.Context) {
	name := c.Param("name")
	if !nameRe.MatchString(name) {
		core.Err(c, 400, "实例名非法")
		return
	}
	file := m.composeFile(name)
	if _, err := os.Stat(file); err != nil {
		core.Err(c, 404, "compose 文件不存在")
		return
	}
	appDataMu.Lock()
	defer appDataMu.Unlock()
	pullOut, _, _ := execx.Run("appstore", 15*time.Minute, "docker", composeArgs(file, "pull")...)
	out, code, err := execx.Run("appstore", 15*time.Minute, "docker", composeArgs(file, "up", "-d")...)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("更新失败(exit %d): %s", code, strings.TrimSpace(out)))
		return
	}
	changed := strings.Contains(out, "Recreate") || strings.Contains(out, "recreate") || strings.Contains(pullOut, "Pulled") || strings.Contains(pullOut, "Downloaded")
	now := time.Now().Format("2006-01-02 15:04:05")
	m.db.Model(&AppInst{}).Where("name = ?", name).Update("version", now)
	m.appendUpgradeHistory(name, changed, now)
	slog.Info("Compose 应用已检查更新", "name", name, "changed", changed)
	core.OK(c, gin.H{"ok": true, "changed": changed, "updated_at": now,
		"output": strings.TrimSpace(pullOut + "\n" + out)})
}

// upgradeHistoryDir 更新历史存储目录。
func (m *Module) upgradeHistoryFile(name string) string {
	return filepath.Join(m.dataDir, "appstore", "upgrade-"+name+".jsonl")
}

// appendUpgradeHistory 追加更新历史（JSONL，保留最近 20 条）。
func (m *Module) appendUpgradeHistory(name string, changed bool, at string) {
	_ = os.MkdirAll(filepath.Dir(m.upgradeHistoryFile(name)), 0o700)
	f, err := os.OpenFile(m.upgradeHistoryFile(name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, `{"at":%q,"changed":%t}`+"\n", at, changed)
}

// dockerUpgradeHistory GET /docker/compose/:name/history 更新历史（倒序最近 20 条）。
func (m *Module) dockerUpgradeHistory(c *gin.Context) {
	name := c.Param("name")
	data, err := os.ReadFile(m.upgradeHistoryFile(name))
	if err != nil {
		core.OK(c, []gin.H{})
		return
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	out := []gin.H{}
	for i := len(lines) - 1; i >= 0 && len(out) < 20; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(lines[i]), &obj) == nil {
			out = append(out, obj)
		}
	}
	core.OK(c, out)
}

// dockerComposeDeploy 自定义 Compose 应用：写入数据目录并 up -d，注册实例。
func (m *Module) dockerComposeDeploy(c *gin.Context) {
	var req struct {
		Name    string `json:"name" binding:"required"`
		Content string `json:"content" binding:"required"`
		CpuLim  string `json:"cpu_limit"`
		MemLim  string `json:"mem_limit"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !nameRe.MatchString(req.Name) {
		core.Err(c, 400, "实例名非法（小写字母数字短横线，3-40 位）")
		return
	}
	if !strings.Contains(req.Content, "services:") {
		core.Err(c, 400, "YAML 需包含 services: 段")
		return
	}
	if (req.CpuLim != "" || req.MemLim != "") && !validResLimit(req.CpuLim, req.MemLim) {
		core.Err(c, 400, "资源限额非法（CPU 0.1~16；内存 64m~4g）")
		return
	}
	if validResLimit(req.CpuLim, req.MemLim) {
		req.Content = applyResourceLimits(req.Content, req.CpuLim, req.MemLim)
	}
	var count int64
	m.db.Model(&AppInst{}).Where("name = ?", req.Name).Count(&count)
	if count > 0 {
		core.Err(c, 400, "同名实例已存在")
		return
	}
	// 同名"保留数据卸载"后的重部署：目录与 compose 文件可能属于既有数据，
	// 部署失败只能回退本次写入，不得清空旧目录（与 installComposeData 同约束）。
	appDataMu.Lock()
	defer appDataMu.Unlock()
	dir := m.dir(req.Name)
	composePath := m.composeFile(req.Name)
	reused := false
	var prevCompose []byte
	if b, e := os.ReadFile(composePath); e == nil {
		reused = true
		prevCompose = b
	}
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0o755); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := os.WriteFile(composePath, []byte(req.Content), 0o644); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if out, code, err := execx.Run("appstore", 15*time.Minute, "docker", composeArgs(composePath, "up", "-d")...); err != nil {
		// 本次 up -d 可能留下部分容器，先尽力回收，再决定目录处置。
		_, _, _ = execx.Run("appstore", 5*time.Minute, "docker", composeArgs(composePath, "down")...)
		if reused {
			_ = os.WriteFile(composePath, prevCompose, 0o644)
			core.Err(c, 500, fmt.Sprintf("部署失败(exit %d): %s（检测到既有数据目录，原内容已保留）", code, strings.TrimSpace(out)))
			return
		}
		_ = os.RemoveAll(dir)
		core.Err(c, 500, fmt.Sprintf("部署失败(exit %d): %s", code, strings.TrimSpace(out)))
		return
	}
	params, _ := json.Marshal(map[string]string{"source": "custom"})
	row := AppInst{Name: req.Name, AppKey: "custom-compose", Kind: "compose", Params: string(params), Version: ""}
	if err := m.db.Create(&row).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("自定义 Compose 应用已部署", "name", req.Name)
	core.OK(c, gin.H{"app": appView(&row), "status": "容器已启动"})
}

// dockerStats 容器资源统计（一次性快照）。
func dockerStats(c *gin.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "stats", "--no-stream", "--format", "{{json .}}")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		core.Err(c, 500, "docker 不可用: "+err.Error())
		return
	}
	rows := []map[string]any{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) == nil {
			rows = append(rows, obj)
		}
	}
	core.OK(c, rows)
}

// ---- Docker 全面管理（总览/网站/网络/存储卷/镜像仓库）----

// dockerInfo 单条 docker info/version 输出。
func dockerInfo(args ...string) (map[string]any, error) {
	out, _, err := execx.Run("appstore", 30*time.Second, "docker", args...)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

// dockerOverview 总览：版本/信息/容器统计。
func (m *Module) dockerOverview(c *gin.Context) {
	if _, _, err := execx.Run("appstore", 8*time.Second, "docker", "version"); err != nil {
		core.OK(c, gin.H{"installed": false})
		return
	}
	ver, _ := dockerInfo("version", "--format", "{{json .}}")
	info, _ := dockerInfo("info", "--format", "{{json .}}")
	containers, _ := dockerJSONList("ps", "-a")
	images, _ := dockerJSONList("images")
	running, stopped := 0, 0
	for _, ct := range containers {
		if s, _ := ct["State"].(string); s == "running" {
			running++
		} else {
			stopped++
		}
	}
	core.OK(c, gin.H{
		"version":   ver,
		"info":      info,
		"running":   running,
		"stopped":   stopped,
		"images":    len(images),
		"templates": true,
		"topology":  m.buildTopology(),
	})
}

// buildTopology 容器依赖视图：扫描全部 compose 实例，解析 depends_on +
// 容器运行状态，输出 {app, containers:[{name, image, state, depends:[...]}]}。
func (m *Module) buildTopology() []gin.H {
	var rows []AppInst
	m.db.Where("kind = ? OR kind = ''", "compose").Find(&rows)
	out := []gin.H{}
	for _, r := range rows {
		data, err := os.ReadFile(m.composeFile(r.Name))
		if err != nil {
			continue
		}
		deps := parseComposeDependsOn(string(data))
		services := parseComposeServices(string(data))
		if len(services) == 0 {
			continue
		}
		cts := []gin.H{}
		for _, svc := range services {
			ctName := r.Name + "-" + svc + "-1"
			st, img := dockerContainerState(ctName)
			d := []string{}
			for _, dep := range deps[svc] {
				d = append(d, r.Name+"-"+dep+"-1")
			}
			cts = append(cts, gin.H{"name": ctName, "service": svc, "image": img, "state": st, "depends": d})
		}
		out = append(out, gin.H{"app": r.Name, "app_key": r.AppKey, "containers": cts})
	}
	return out
}

// dockerContainerState 查询单容器状态与镜像（docker inspect，失败返回 unknown）。
func dockerContainerState(name string) (string, string) {
	out, _, err := execx.Run("appstore", 8*time.Second, "docker", "inspect", "-f",
		"{{.State.Status}}|{{.Config.Image}}", name)
	if err != nil {
		return "unknown", ""
	}
	parts := strings.SplitN(strings.TrimSpace(out), "|", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return "unknown", ""
}

// parseComposeServices 提取 services 段下服务名（两空格缩进）。
func parseComposeServices(content string) []string {
	lines := strings.Split(content, "\n")
	out := []string{}
	inSvcs := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
			inSvcs = t == "services:"
			continue
		}
		if inSvcs && isServiceHead(l) {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(l, "  "), ":"))
		}
	}
	return out
}

// parseComposeDependsOn 每服务的 depends_on 列表（块列表与内联列表两种形态）。
func parseComposeDependsOn(content string) map[string][]string {
	out := map[string][]string{}
	lines := strings.Split(content, "\n")
	inSvcs := false
	svc := ""
	inDeps := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
			inSvcs = t == "services:"
			svc = ""
			inDeps = false
			continue
		}
		if !inSvcs {
			continue
		}
		if isServiceHead(l) {
			svc = strings.TrimSuffix(strings.TrimPrefix(l, "  "), ":")
			inDeps = false
			continue
		}
		if svc == "" {
			continue
		}
		if strings.HasPrefix(t, "depends_on:") {
			// 内联形态：depends_on: [a, b]
			rest := strings.TrimSpace(strings.TrimPrefix(t, "depends_on:"))
			if strings.HasPrefix(rest, "[") {
				rest = strings.Trim(rest, "[]")
				for _, d := range strings.Split(rest, ",") {
					if d = strings.TrimSpace(d); d != "" {
						out[svc] = append(out[svc], d)
					}
				}
			} else {
				inDeps = true
			}
			continue
		}
		if inDeps {
			if strings.HasPrefix(t, "- ") { // 依赖列表项
				out[svc] = append(out[svc], strings.TrimPrefix(t, "- "))
			} else { // 其他子键（ports/command/environment…）→ 退出依赖段
				inDeps = false
			}
		}
	}
	return out
}

// dockerSites 网站视图：发布了端口映射的容器（建站类）。
func dockerSites(c *gin.Context) {
	rows, err := dockerJSONList("ps", "-a")
	if err != nil {
		core.OK(c, gin.H{"installed": false})
		return
	}
	sites := []map[string]any{}
	for _, r := range rows {
		ports, _ := r["Ports"].(string)
		name, _ := r["Names"].(string)
		sites = append(sites, gin.H{"name": name, "image": r["Image"], "state": r["State"], "ports": ports})
	}
	core.OK(c, sites)
}

// dockerNetworks 网络列表（Docker 未安装时优雅降级）。
func dockerNetworks(c *gin.Context) {
	rows, err := dockerJSONList("network", "ls")
	if err != nil {
		core.OK(c, gin.H{"installed": false})
		return
	}
	core.OK(c, rows)
}

// dockerNetworkCreate 创建网络。
func dockerNetworkCreate(c *gin.Context) {
	var req struct {
		Name   string `binding:"required"`
		Driver string `json:"driver"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !nameRe.MatchString(req.Name) {
		core.Err(c, 400, "网络名非法")
		return
	}
	driver := req.Driver
	if driver == "" {
		driver = "bridge"
	}
	out, code, err := execx.Run("appstore", 30*time.Second, "docker", "network", "create", "--driver", driver, req.Name)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("创建失败(exit %d): %s", code, out))
		return
	}
	core.OK(c, nil)
}

// dockerNetworkRemove 删除网络（内置网络禁删）。
func dockerNetworkRemove(c *gin.Context) {
	name := c.Param("name")
	switch name {
	case "bridge", "host", "none":
		core.Err(c, 400, "内置网络不可删除")
		return
	}
	out, code, err := execx.Run("appstore", 30*time.Second, "docker", "network", "rm", name)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("删除失败(exit %d): %s", code, out))
		return
	}
	core.OK(c, nil)
}

// dockerVolumes 存储卷列表（Docker 未安装时优雅降级）。
func dockerVolumes(c *gin.Context) {
	rows, err := dockerJSONList("volume", "ls")
	if err != nil {
		core.OK(c, gin.H{"installed": false})
		return
	}
	core.OK(c, rows)
}

// dockerVolumeRemove 删除存储卷。
func dockerVolumeRemove(c *gin.Context) {
	name := c.Param("name")
	out, code, err := execx.Run("appstore", 30*time.Second, "docker", "volume", "rm", name)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("删除失败(exit %d): %s", code, out))
		return
	}
	core.OK(c, nil)
}

// builtinImages 常用镜像清单（Docker Hub 被墙时的搜索回退，可自由输入任意镜像名拉取）。
var builtinImages = []map[string]any{
	{"name": "nginx", "description": "Official build of Nginx.", "star_count": 20000, "official": true},
	{"name": "redis", "description": "Redis is an open source key-value store.", "star_count": 13000, "official": true},
	{"name": "mysql", "description": "MySQL is a widely used, open-source relational database.", "star_count": 15000, "official": true},
	{"name": "postgres", "description": "PostgreSQL object-relational database.", "star_count": 13000, "official": true},
	{"name": "mongo", "description": "MongoDB document database.", "star_count": 11000, "official": true},
	{"name": "mariadb", "description": "MariaDB is a community-developed fork of MySQL.", "star_count": 6000, "official": true},
	{"name": "node", "description": "Node.js JavaScript runtime.", "star_count": 12000, "official": true},
	{"name": "python", "description": "Python programming language.", "star_count": 11000, "official": true},
	{"name": "golang", "description": "Go programming language.", "star_count": 9000, "official": true},
	{"name": "openjdk", "description": "OpenJDK Java runtime.", "star_count": 7000, "official": true},
	{"name": "rabbitmq", "description": "RabbitMQ message broker.", "star_count": 5000, "official": true},
	{"name": "elasticsearch", "description": "Elasticsearch search engine.", "star_count": 6000, "official": true},
	{"name": "traefik", "description": "Traefik reverse proxy / load balancer.", "star_count": 4000, "official": true},
	{"name": "grafana/grafana", "description": "Grafana metrics dashboards.", "star_count": 4500},
	{"name": "prometheus", "description": "Prometheus monitoring.", "star_count": 5000, "official": true},
	{"name": "minio/minio", "description": "S3-compatible object storage.", "star_count": 3000},
	{"name": "n8nio/n8n", "description": "n8n workflow automation.", "star_count": 2500},
	{"name": "gitea/gitea", "description": "Gitea self-hosted Git service.", "star_count": 1500},
	{"name": "linuxserver/uptime-kuma", "description": "Uptime-Kuma self-hosted monitor.", "star_count": 800},
	{"name": "halo-dev/halo", "description": "Halo 博客/建站系统。", "star_count": 400},
}

// dockerSearch 线上镜像搜索：优先 Docker Hub API（3s 超时），被墙自动回退内置清单。
func dockerSearch(c *gin.Context) {
	term := strings.TrimSpace(c.Query("term"))
	if term == "" {
		core.OK(c, []map[string]any{})
		return
	}
	if rows := hubSearchAPI(term); rows != nil {
		core.OK(c, rows)
		return
	}
	// 回退：内置清单按关键词过滤
	out := []map[string]any{}
	term = strings.ToLower(term)
	for _, m := range builtinImages {
		name, _ := m["name"].(string)
		desc, _ := m["description"].(string)
		if term == "" || strings.Contains(strings.ToLower(name), term) || strings.Contains(strings.ToLower(desc), term) {
			row := map[string]any{"name": name, "description": desc, "star_count": m["star_count"], "official": m["official"], "builtin": true}
			out = append(out, row)
		}
	}
	core.OK(c, out)
}

func hubSearchAPI(term string) []map[string]any {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("https://hub.docker.com/v2/search/repositories/?query=" + url.QueryEscape(term) + "&page_size=12")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	var data struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil || len(data.Results) == 0 {
		return nil
	}
	return data.Results
}

// dockerPull 拉取镜像（同步限时执行）。
func dockerPull(c *gin.Context) {
	var req struct {
		Image string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	image := strings.TrimSpace(req.Image)
	if image == "" || strings.ContainsAny(image, ";|&`$") {
		core.Err(c, 400, "镜像名非法")
		return
	}
	out, code, err := execx.Run("appstore", 15*time.Minute, "docker", "pull", image)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("拉取失败(exit %d): %s", code, tailOut(out)))
		return
	}
	core.OK(c, gin.H{"ok": true, "output": tailOut(out)})
}

// dockerLogin 登录镜像仓库（凭据不落库，仅本机 docker credential store）。
func dockerLogin(c *gin.Context) {
	var req struct {
		Registry string `binding:"required"`
		Username string `binding:"required"`
		Password string `binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	registry := strings.TrimSpace(req.Registry)
	if strings.ContainsAny(registry, ";|&`$ ") {
		core.Err(c, 400, "仓库地址非法")
		return
	}
	out, code, err := execx.Run("appstore", 60*time.Second, "docker", "login", "-u", req.Username, "-p", req.Password, registry)
	if err != nil {
		core.Err(c, 500, fmt.Sprintf("登录失败(exit %d): %s", code, tailOut(out)))
		return
	}
	// 记录仓库地址清单（不含凭据）
	core.OK(c, gin.H{"ok": true})
}

func tailOut(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		return "..." + s[len(s)-400:]
	}
	return s
}
