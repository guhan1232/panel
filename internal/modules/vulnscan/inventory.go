// inventory.go —— 设备组件盘点（全部只读：/etc/os-release、execx 白名单命令、跨模块表投影）。
// 盘点结果分两类用途：OSV 确定性匹配（仅带生态的系统包）+ AI 分析（精选摘要）。
package vulnscan

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

// component 一个被盘点出的组件。
type component struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`               // system_pkg|docker_image|runtime|app|kernel|service|library|panel
	Version   string `json:"version"`
	Ecosystem string `json:"ecosystem,omitempty"` // OSV 生态串（仅 system_pkg 且发行版受支持时）
}

// osInfo 发行版信息与 OSV 生态映射结果。
type osInfo struct {
	ID        string // debian / ubuntu / alpine / rhel / rocky / ...
	VersionID string
	Pretty    string // 人类可读名（PRETTY_NAME）
	Ecosystem string // OSV 生态串；空 = OSV 未覆盖该发行版（交给 AI）
}

// parseOsRelease 解析 /etc/os-release 并映射 OSV 生态。
func parseOsRelease() *osInfo {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return nil
	}
	defer f.Close()
	info := &osInfo{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		v := strings.Trim(kv[1], `"'`)
		switch kv[0] {
		case "ID":
			info.ID = strings.ToLower(v)
		case "VERSION_ID":
			info.VersionID = v
		case "PRETTY_NAME":
			info.Pretty = v
		}
	}
	if info.ID == "" {
		return nil
	}
	info.Ecosystem = osvEcosystem(info.ID, info.VersionID)
	return info
}

// osvEcosystem 发行版 → OSV 生态串（均带版本限定；未覆盖发行版返回空串）。
func osvEcosystem(id, ver string) string {
	major := func(v string) string { return strings.Split(v, ".")[0] }
	switch id {
	case "debian":
		if ver == "" {
			return ""
		}
		return "Debian:" + major(ver)
	case "ubuntu":
		if ver == "" {
			return ""
		}
		if strings.HasSuffix(ver, ".04") { // x.04 为 LTS 版（OSV 生态串要求 :LTS 后缀）
			return "Ubuntu:" + ver + ":LTS"
		}
		return "Ubuntu:" + ver
	case "alpine":
		if ver == "" {
			return ""
		}
		// Alpine VERSION_ID 形如 3.19.1，OSV 生态串取主.次（Alpine:v3.19）
		parts := strings.Split(ver, ".")
		if len(parts) >= 2 {
			return "Alpine:v" + parts[0] + "." + parts[1]
		}
		return "Alpine:v" + ver
	case "rhel":
		return "Red Hat"
	case "rocky":
		if ver == "" {
			return ""
		}
		return "Rocky Linux:" + major(ver)
	case "almalinux":
		if ver == "" {
			return ""
		}
		return "AlmaLinux:" + major(ver)
	}
	return ""
}

var (
	sshVerRe   = regexp.MustCompile(`OpenSSH_([0-9][0-9A-Za-z.]*)`)
	glibcVerRe = regexp.MustCompile(`([0-9]+\.[0-9]+)\s*$`)
	dockerVerRe = regexp.MustCompile(`Docker version ([0-9][0-9A-Za-z.\-]*)`)
)

// fileExists 仅用于选择包管理器/工具探测方式，不做安全判断。
func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// collect 盘点设备组件清单（每项失败静默跳过，盘点永不为整体失败的根因）。
func (m *Module) collect() ([]component, *osInfo) {
	comps := []component{}
	info := parseOsRelease()

	add := func(name, kind, ver string) {
		ver = strings.TrimSpace(ver)
		if ver == "" {
			return
		}
		comps = append(comps, component{Name: name, Kind: kind, Version: ver})
	}

	// 核心组件
	if out, _, err := execx.Run("vulnscan", 5*time.Second, "uname", "-r"); err == nil {
		add("Linux 内核", "kernel", out)
	}
	if out, _, err := execx.Run("vulnscan", 5*time.Second, "ssh", "-V"); err == nil {
		if mm := sshVerRe.FindStringSubmatch(out); mm != nil {
			add("OpenSSH", "service", mm[1])
		}
	}
	if out, _, err := execx.Run("vulnscan", 5*time.Second, "ldd", "--version"); err == nil {
		if mm := glibcVerRe.FindStringSubmatch(strings.TrimSpace(firstLine(out))); mm != nil {
			add("glibc", "library", mm[1])
		}
	}

	// 系统包（dpkg / rpm，全量原始版本号——与 OSV 数据版本格式一致）
	if fileExists("/usr/bin/dpkg-query") {
		m.collectDpkg(&comps)
	} else if fileExists("/usr/bin/rpm") || fileExists("/bin/rpm") {
		m.collectRpm(&comps)
	}

	// Docker 引擎与镜像
	if fileExists("/usr/bin/docker") {
		if out, _, err := execx.Run("vulnscan", 10*time.Second, "docker", "--version"); err == nil {
			if mm := dockerVerRe.FindStringSubmatch(out); mm != nil {
				add("Docker 引擎", "service", mm[1])
			}
		}
		m.collectDockerImages(&comps)
	}

	// 面板安装的应用与运行时（跨模块只读投影，直接查同库表）
	m.collectAppsAndRuntimes(&comps)

	// 面板自身
	add("寒语馨面板", "panel", core.Version)
	if info != nil {
		comps = append(comps, component{Name: "操作系统", Kind: "service", Version: info.Pretty})
	}
	return comps, info
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// collectDpkg dpkg 系统包清单（过滤出已安装状态的行；原始版本号含发行版修订号）。
func (m *Module) collectDpkg(comps *[]component) {
	// Status-Abbrev 形如 "ii "（ii = 已安装已配置）；\t \n 为 dpkg 格式转义，须原样传递。
	// N10：清单输出可达数 MB，走 RunToFile 落盘解析，不经执行层 64KB 截断。
	tmp, err := os.CreateTemp("", "hyx-dpkg-*.txt")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	if _, err := execx.RunToFile("vulnscan", 120*time.Second, tmpPath, "dpkg-query",
		"-W", "-f=${db:Status-Abbrev}\\t${Package}\\t${Version}\\n"); err != nil {
		return
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		return
	}
	defer f.Close()
	eco := ""
	if info := parseOsRelease(); info != nil {
		eco = info.Ecosystem
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "ii") {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
			continue
		}
		*comps = append(*comps, component{Name: parts[1], Kind: "system_pkg", Version: parts[2], Ecosystem: eco})
	}
}

// collectRpm rpm 系统包清单（VERSION-RELEASE 原始串；N10：输出落盘解析，不经 64KB 截断）。
func (m *Module) collectRpm(comps *[]component) {
	tmp, err := os.CreateTemp("", "hyx-rpm-*.txt")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	if _, err := execx.RunToFile("vulnscan", 120*time.Second, tmpPath, "rpm", "-qa",
		"--qf", "%{NAME}\\t%{VERSION}-%{RELEASE}\\n"); err != nil {
		return
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		return
	}
	defer f.Close()
	eco := ""
	if info := parseOsRelease(); info != nil {
		eco = info.Ecosystem
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		parts := strings.SplitN(sc.Text(), "\t", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" || parts[1] == "(none)" {
			continue
		}
		*comps = append(*comps, component{Name: parts[0], Kind: "system_pkg", Version: parts[1], Ecosystem: eco})
	}
}

// collectDockerImages 镜像清单（name:tag 形式；跳过悬空镜像）。
func (m *Module) collectDockerImages(comps *[]component) {
	out, _, err := execx.Run("vulnscan", 30*time.Second, "docker", "images", "--format", "{{json .}}")
	if err != nil {
		return
	}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		row := map[string]any{}
		if json.Unmarshal([]byte(line), &row) != nil {
			continue
		}
		repo, _ := row["Repository"].(string)
		tag, _ := row["Tag"].(string)
		if repo == "" || repo == "<none>" {
			continue
		}
		if tag == "" || tag == "<none>" {
			continue
		}
		*comps = append(*comps, component{Name: repo, Kind: "docker_image", Version: tag})
	}
}

// 跨模块只读投影：与 appstore.AppInst / runtime.RuntimeInst 同表同列，仅取漏洞判定所需字段。
type appInstRow struct {
	Name    string
	AppKey  string
	Kind    string
	Version string
}

func (appInstRow) TableName() string { return "app_insts" }

type runtimeInstRow struct {
	Lang    string
	Version string
}

func (runtimeInstRow) TableName() string { return "runtime_insts" }

func (m *Module) collectAppsAndRuntimes(comps *[]component) {
	var apps []appInstRow
	if err := m.db.Select("name, app_key, kind, version").Find(&apps).Error; err == nil {
		for _, a := range apps {
			if a.Version == "" {
				continue
			}
			*comps = append(*comps, component{
				Name: fmt.Sprintf("%s (%s)", a.Name, a.AppKey), Kind: "app", Version: a.Version})
		}
	}
	var rts []runtimeInstRow
	if err := m.db.Select("lang, version").Find(&rts).Error; err == nil {
		for _, r := range rts {
			if r.Version == "" {
				continue
			}
			*comps = append(*comps, component{
				Name: "运行时 " + r.Lang, Kind: "runtime", Version: r.Version})
		}
	}
}

// notablePkgRe 参与 AI 分析的系统包精选（网络面/核心组件；全量包清单会撑爆上下文）。
var notablePkgRe = regexp.MustCompile(`(?i)^(openssl|openssh(-client|-server|-keyring)?|curl|wget|sudo|bash|glibc|libc6|systemd(-[a-z]+)?|dbus|polkit|logrotate|rsyslog|cron|crontabs|nginx|apache2|httpd|mysql|mariadb(-server|-client)?|redis(-server)?|postgresql(-[0-9]+)?|php[0-9.]*(|-cli|-fpm|-common)|node|nodejs|git|docker(-ce|-io)?|containerd|podman|tar|xz|gzip|bzip2|zlib1g|libxml2|sqlite3|bind9|dnsmasq|cups|samba|vsftpd|postfix|dovecot|tcpdump|ca-certificates|linux-image.*|linux-base|openvpn|iptables|nftables|fail2ban|libcurl[0-9]*|libssl[0-9.]*|python3(\.[0-9]+)?|perl|ruby|bind-utils|openssl-libs|sudo-ldap)$`)

// notableForAI 精选参与 AI 分析的组件：全部非系统包 + 命中精选清单的系统包（限量）。
func notableForAI(comps []component, limit int) []component {
	out := []component{}
	for _, c := range comps {
		if c.Kind == "system_pkg" {
			if !notablePkgRe.MatchString(strings.ToLower(c.Name)) {
				continue
			}
		}
		out = append(out, c)
		if len(out) >= limit {
			break
		}
	}
	return out
}
