// Compose 资源限额注入：部署/升级时对 compose YAML 的每个服务注入 mem_limit/cpus。
// 仅处理 services 段内的两空格缩进服务块（面板生成/编辑的模板均为标准两空格缩进）；
// 非标准缩进的 YAML 原样返回（不解析不注入，保持安全默认）。
package appstore

import (
	"regexp"
	"strings"
)

var serviceHeadRe = regexp.MustCompile(`(?m)^  ([a-zA-Z][a-zA-Z0-9_-]*):$`)

// applyResourceLimits 对 compose YAML 每个 services 下的服务注入 mem_limit/cpus。
// cpu 形如 "0.5"；mem 形如 "512m"/"1g"（已校验格式）。
func applyResourceLimits(content, cpu, mem string) string {
	if cpu == "" && mem == "" {
		return content
	}
	// 定位 services: 段范围（到首个同级顶层键或 EOF）
	lines := strings.Split(content, "\n")
	svcStart, svcEnd := -1, len(lines)
	for i, l := range lines {
		if l == "services:" {
			svcStart = i + 1
			break
		}
	}
	if svcStart < 0 {
		return content
	}
	for i := svcStart; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if l != "" && !strings.HasPrefix(lines[i], " ") && !strings.HasPrefix(lines[i], "\t") {
			svcEnd = i // 下一个顶层键
			break
		}
	}
	inj := ""
	if mem != "" {
		inj += "    mem_limit: " + mem + "\n"
	}
	if cpu != "" {
		inj += "    cpus: " + cpu + "\n"
	}
	// 服务头行（两空格缩进）后注入；已在 block 内的服务只插一次
	var out []string
	for i := 0; i < len(lines); i++ {
		out = append(out, lines[i])
		if i < svcStart || i >= svcEnd {
			continue
		}
		if serviceHeadRe.MatchString(lines[i]) {
			out = append(out, strings.TrimRight(inj, "\n"))
		}
	}
	return strings.Join(out, "\n")
}

// validResLimit 校验限额参数：cpu 0.1~16（一位小数）；mem 64m/128m/256m/512m/1g/2g/4g。
func validResLimit(cpu, mem string) bool {
	if cpu != "" {
		ok, _ := regexp.MatchString(`^(0\.[1-9]|[1-9](\.\d)?|1[0-5](\.\d)?|16)$`, cpu)
		if !ok {
			return false
		}
	}
	if mem != "" {
		ok, _ := regexp.MatchString(`^(64m|128m|256m|512m|1g|2g|4g)$`, mem)
		if !ok {
			return false
		}
	}
	return cpu != "" || mem != ""
}
