// Compose 高级参数注入：重启策略 / host 网络模式。
// 对面板生成的标准两空格缩进 YAML 逐服务处理；非标准缩进原样返回。
package appstore

import "strings"

// applyRestartPolicy 将每个服务的 restart 行替换为指定策略（always/unless-stopped/on-failure:3/no）。
// 无 restart 行的服务追加。
func applyRestartPolicy(content, policy string) string {
	if policy == "" {
		return content
	}
	lines := strings.Split(content, "\n")
	var out []string
	sawService := false
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") && trimmed != "" && trimmed != "services:" {
			sawService = false // 离开 services 段（到顶层键）
		}
		if trimmed == "services:" {
			sawService = false
		}
		// 两空格缩进的服务头
		if inServices(lines, l) && isServiceHead(l) {
			sawService = true
		}
		// restart 行覆盖
		if sawService && strings.HasPrefix(strings.TrimSpace(l), "restart:") {
			out = append(out, "    restart: "+policy)
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// inServices 判断行是否处于 services: 段（从行起点向前找最近的顶层键）。
func inServices(lines []string, line string) bool {
	idx := -1
	for i, l := range lines {
		if l == line {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	for i := idx - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if !strings.HasPrefix(lines[i], " ") && !strings.HasPrefix(lines[i], "\t") {
			return l == "services:"
		}
	}
	return false
}

// isServiceHead 两空格缩进 + "name:" 形态。
func isServiceHead(line string) bool {
	if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
		return false
	}
	t := strings.TrimPrefix(line, "  ")
	return t != "" && !strings.Contains(t, " ") && strings.HasSuffix(t, ":")
}

// applyHostNetwork 将每个服务的 ports 段注释化并加 network_mode: host（host 模式下端口映射无意义）。
// 谨慎：仅对 services 段内的服务生效。
func applyHostNetwork(content string) string {
	lines := strings.Split(content, "\n")
	var out []string
	inServices := false
	svcDepth := 0  // 0=顶层 1=服务内 2=服务子键内
	portsBlock := false // N9：仅 ports 段内的列表项需要注释（host 模式下端口映射无意义）
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
			inServices = t == "services:"
			svcDepth = 0
			portsBlock = false
			out = append(out, l)
			continue
		}
		if inServices && svcDepth <= 1 && isServiceHead(l) {
			svcDepth = 1
			portsBlock = false
			out = append(out, l, "    network_mode: host")
			continue
		}
		if inServices && svcDepth == 1 && t != "" {
			// 服务子键（volumes:/environment:/ports: 等与 ports: 同级）切换列表项归属；
			// N9：旧逻辑把服务下所有 "- " 行都注释，volumes/environment 子项被误注释，
			// 数据落进匿名卷，容器重建后丢失
			indent := len(l) - len(strings.TrimLeft(l, " \t"))
			if indent <= 4 {
				portsBlock = strings.HasPrefix(t, "ports:")
			}
		}
		if inServices && svcDepth == 1 && (strings.HasPrefix(t, "ports:") || (portsBlock && strings.HasPrefix(t, "- "))) {
			out = append(out, "# " + l + " # host 模式下端口映射已忽略")
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
