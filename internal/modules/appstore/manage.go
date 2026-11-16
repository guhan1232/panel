// 容器深度管理：一键反代（容器行→proxy 站点）、容器挂载映射、网络成员、卷挂载详情。
package appstore

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
	"cnb.cool/hanyuxin/panel/internal/modules/website"
)

// dockerContainerPorts 解析容器已发布的宿主端口列表（TCP 优先，升序）。
func dockerContainerPorts(name string) ([]int, error) {
	out, _, err := execx.Run("appstore", 15*time.Second, "docker", "inspect", name)
	if err != nil {
		return nil, err
	}
	var arr []map[string]any
	if json.Unmarshal([]byte(out), &arr) != nil || len(arr) == 0 {
		return nil, fmt.Errorf("inspect 解析失败")
	}
	ns, _ := arr[0]["NetworkSettings"].(map[string]any)
	if ns == nil {
		return nil, fmt.Errorf("无网络配置")
	}
	np, _ := ns["Ports"].(map[string]any)
	ports := []int{}
	seen := map[int]bool{}
	for cp, bindings := range np {
		if !strings.Contains(cp, "tcp") {
			continue
		}
		bl, _ := bindings.([]any)
		for _, b := range bl {
			bm, _ := b.(map[string]any)
			if bm == nil {
				continue
			}
			n, e := strconv.Atoi(fmt.Sprint(bm["HostPort"]))
			if e != nil || n <= 0 || seen[n] {
				continue
			}
			seen[n] = true
			ports = append(ports, n)
		}
	}
	return ports, nil
}

// containerReverseProxyPreview GET /docker/containers/:name/reverse-proxy/preview
// 返回容器已发布端口与建议 upstream（第一个 TCP 端口）。
func (m *Module) containerReverseProxyPreview(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "容器名非法")
		return
	}
	ports, err := dockerContainerPorts(name)
	if err != nil {
		core.Err(c, 500, "获取端口失败: "+err.Error())
		return
	}
	suggest := ""
	if len(ports) > 0 {
		suggest = fmt.Sprintf("http://127.0.0.1:%d", ports[0])
	}
	core.OK(c, gin.H{"ports": ports, "upstream": suggest})
}

// containerReverseProxy POST /docker/containers/:name/reverse-proxy
// {domain, port?}: 为容器创建反代站点（website.CreateProxySite）。
// port 省略时取容器第一个已发布 TCP 端口。
func (m *Module) containerReverseProxy(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "容器名非法")
		return
	}
	var req struct {
		Domain string `json:"domain" binding:"required"`
		Port   int    `json:"port"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	domain := strings.TrimSpace(strings.ToLower(req.Domain))
	if domain == "" || strings.ContainsAny(domain, "/\\ \"';") {
		core.Err(c, 400, "域名非法")
		return
	}
	// 容器须在运行
	out, _, err := execx.Run("appstore", 10*time.Second, "docker", "inspect", "-f", "{{.State.Running}}", name)
	if err != nil || strings.TrimSpace(out) != "true" {
		core.Err(c, 400, "容器未运行，仅运行中的容器可反代")
		return
	}
	ports, err := dockerContainerPorts(name)
	if err != nil {
		core.Err(c, 500, "获取端口失败: "+err.Error())
		return
	}
	if len(ports) == 0 {
		core.Err(c, 400, "容器未发布任何端口（host 网络容器请手动指定宿主端口）")
		return
	}
	port := req.Port
	if port <= 0 {
		port = ports[0]
	}
	valid := false
	for _, p := range ports {
		if p == port {
			valid = true
			break
		}
	}
	if !valid {
		core.Err(c, 400, fmt.Sprintf("端口 %d 不在该容器发布列表内（可用: %v）", port, ports))
		return
	}
	// 站点名：容器名去 compose 后缀（-xxx-1）再保证合法
	siteName := strings.ToLower(name)
	if i := strings.LastIndex(siteName, "-1"); i == len(siteName)-2 {
		siteName = siteName[:i]
	}
	siteName = strings.ReplaceAll(siteName, "_", "-")
	upstream := fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := website.CreateProxySite(m.db, m.dataDir, siteName, domain, upstream); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	slog.Info("容器一键反代", "container", name, "site", siteName, "upstream", upstream, "domain", domain)
	core.OK(c, gin.H{"ok": true, "site": siteName, "upstream": upstream, "message": fmt.Sprintf("已创建反代站点 %s → %s（域名 %s）", siteName, upstream, domain)})
}

// containerMounts GET /docker/containers/:name/mounts
// 容器挂载映射列表（bind/volume/named volume）。
func (m *Module) containerMounts(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "容器名非法")
		return
	}
	out, _, err := execx.Run("appstore", 15*time.Second, "docker", "inspect", "-f",
		`{{range .Mounts}}{{.Type}}|{{.Source}}|{{.Destination}}|{{.Name}}{{"\n"}}{{end}}`, name)
	if err != nil {
		core.Err(c, 500, "获取挂载失败: "+err.Error())
		return
	}
	items := []gin.H{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		p := strings.SplitN(line, "|", 4)
		if len(p) < 3 {
			continue
		}
		items = append(items, gin.H{
			"type":         p[0],
			"source":       p[1],
			"destination":  p[2],
			"volume_name":  p[3],
		})
	}
	core.OK(c, items)
}

// dockerNetworkMembers GET /docker/networks/:name/members
// 网络成员容器列表（Name/IP/容器 ID）。
func dockerNetworkMembers(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "网络名非法")
		return
	}
	out, _, err := execx.Run("appstore", 15*time.Second, "docker", "network", "inspect", "-f",
		`{{range $k, $v := .Containers}}{{$v.Name}}|{{$v.IPv4Address}}{{"\n"}}{{end}}`, name)
	if err != nil {
		core.Err(c, 500, "获取网络成员失败: "+err.Error())
		return
	}
	items := []gin.H{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		p := strings.SplitN(line, "|", 2)
		ip := ""
		if len(p) == 2 {
			ip = strings.TrimSpace(p[1])
		}
		items = append(items, gin.H{"name": p[0], "ip": ip})
	}
	core.OK(c, items)
}

// dockerContainerDetail GET /docker/containers/:name/detail
// 容器详情（宝塔式字段：编排/名称/ID/镜像/运行时间/创建时间/启动时间/端口/IP）。
func (m *Module) dockerContainerDetail(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "容器名非法")
		return
	}
	out, _, err := execx.Run("appstore", 15*time.Second, "docker", "inspect", name)
	if err != nil {
		core.Err(c, 404, "容器不存在")
		return
	}
	var arr []map[string]any
	if json.Unmarshal([]byte(out), &arr) != nil || len(arr) == 0 {
		core.Err(c, 500, "解析失败")
		return
	}
	v := arr[0]
	state, _ := v["State"].(map[string]any)
	cfg, _ := v["Config"].(map[string]any)
	ns, _ := v["NetworkSettings"].(map[string]any)
	id, _ := v["Id"].(string)
	created, _ := v["Created"].(string)
	// 编排归属：compose 项目标签
	labels, _ := cfg["Labels"].(map[string]any)
	project := ""
	if labels != nil {
		if p, ok := labels["com.docker.compose.project"].(string); ok {
			project = p
		}
	}
	// 端口映射（宿主→容器）
	ports := []gin.H{}
	if np, ok := ns["Ports"].(map[string]any); ok {
		for cp, bindings := range np {
			bl, _ := bindings.([]any)
			for _, b := range bl {
				bm, _ := b.(map[string]any)
				if bm == nil {
					continue
				}
				hostIP, _ := bm["HostIp"].(string)
				hostPort, _ := bm["HostPort"].(string)
				ports = append(ports, gin.H{"host_ip": hostIP, "host_port": hostPort, "container_port": cp})
			}
		}
	}
	// IP（首个非 host 网络）
	ip, ip6 := "", ""
	if nets, ok := ns["Networks"].(map[string]any); ok {
		for _, n := range nets {
			nm, _ := n.(map[string]any)
			if nm == nil {
				continue
			}
			if s, ok := nm["IPAddress"].(string); ok && s != "" && ip == "" {
				ip = s
			}
			if s, ok := nm["GlobalIPv6Address"].(string); ok && s != "" && ip6 == "" {
				ip6 = s
			}
		}
	}
	statusStr := ""
	if st, ok := state["Status"].(string); ok {
		statusStr = st
	}
	startedAt, _ := state["StartedAt"].(string)
	finishedAt, _ := state["FinishedAt"].(string)
	core.OK(c, gin.H{
		"name":         name,
		"id":           id,
		"image":        cfg["Image"],
		"status":       statusStr,
		"created":      created,
		"started_at":   startedAt,
		"finished_at":  finishedAt,
		"project":      project,
		"ports":        ports,
		"ip":           ip,
		"ip6":          ip6,
		"restart_policy": func() any { rp, _ := cfg["RestartPolicy"].(map[string]any); if rp != nil { return rp["Name"] }; return "" }(),
	})
}

// dockerContainerStatsOne GET /docker/containers/:name/stats
// 单容器资源快照（docker stats --no-stream 该容器一行）。
func dockerContainerStatsOne(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "容器名非法")
		return
	}
	out, _, err := execx.Run("appstore", 25*time.Second, "docker", "stats", "--no-stream", "--format", "{{json .}}", name)
	if err != nil {
		core.Err(c, 500, "docker 不可用: "+err.Error())
		return
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "{") {
			var obj map[string]any
			if json.Unmarshal([]byte(line), &obj) == nil {
				core.OK(c, obj)
				return
			}
		}
	}
	core.OK(c, gin.H{})
}

// dockerVolumeDetail GET /docker/volumes/:name/detail
// 卷详情：挂载点/驱动/占用容器列表（docker ps -a 全量 mounts 匹配）。
func (m *Module) dockerVolumeDetail(c *gin.Context) {
	name := c.Param("name")
	if name == "" || strings.ContainsAny(name, `/\ "';$`) {
		core.Err(c, 400, "卷名非法")
		return
	}
	out, _, err := execx.Run("appstore", 15*time.Second, "docker", "volume", "inspect", name)
	if err != nil {
		core.Err(c, 404, "卷不存在")
		return
	}
	var arr []map[string]any
	if json.Unmarshal([]byte(out), &arr) != nil || len(arr) == 0 {
		core.Err(c, 500, "解析失败")
		return
	}
	v := arr[0]
	mountpoint, _ := v["Mountpoint"].(string)
	driver, _ := v["Driver"].(string)
	// 占用容器：逐容器 inspect mounts 匹配卷名
	ctOut, _, _ := execx.Run("appstore", 20*time.Second, "docker", "ps", "-a", "--format", "{{.Names}}")
	containers := []string{}
	for _, ct := range strings.Split(ctOut, "\n") {
		ct = strings.TrimSpace(ct)
		if ct == "" {
			continue
		}
		mOut, _, mErr := execx.Run("appstore", 10*time.Second, "docker", "inspect", "-f",
			`{{range .Mounts}}{{.Name}}{{"\n"}}{{end}}`, ct)
		if mErr != nil {
			continue
		}
		for _, mn := range strings.Split(mOut, "\n") {
			if strings.TrimSpace(mn) == name {
				containers = append(containers, ct)
				break
			}
		}
	}
	core.OK(c, gin.H{"name": name, "driver": driver, "mountpoint": mountpoint, "containers": containers})
}
