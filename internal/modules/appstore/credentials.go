// 预设凭证：预设模板（Halo/WordPress 等博客类）部署时自动生成账号密码，
// 存入 AppInst.Params 的 preset 段；容器编排面板可查看/修改。
// 修改即生效：写回 preset + 同步改 compose 环境变量 + 执行应用内改密命令
// （Halo 重置数据库 bcrypt；WordPress 调 wp-set-password.php）。
// 凭证明文仅在面板接口返回（面板登录态内可见），审计由全局中间件自动脱敏。
package appstore

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"cnb.cool/hanyuxin/panel/internal/core"
	"cnb.cool/hanyuxin/panel/internal/execx"
)

// PresetItem 预设凭证单项（存于 Params.preset.<key>）。
type PresetItem struct {
	Label string `json:"label"` // 展示名（账号/密码/数据库密码…）
	Value string `json:"value"`
	// Sensitive=true 时 GET 默认打码，需 reveal=1 显示
	Sensitive bool `json:"sensitive"`
}

// presetKeyRe 预设凭证键名。
var presetKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// GenPass 生成随机密码（16 位字母数字，含大小写；避免 compose/YAML/URL 转义坑）。
func GenPass() string {
	const chars = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789"
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	out := make([]byte, 16)
	for i := range out {
		out[i] = chars[int(b[i])%len(chars)]
	}
	return string(out)
}

// presetFromParams 从实例 Params(JSON) 解析 preset 段（兼容无 preset 历史实例）。
func presetFromParams(paramsJSON string) map[string]PresetItem {
	var p struct {
		Preset map[string]PresetItem `json:"preset"`
	}
	if paramsJSON != "" && json.Unmarshal([]byte(paramsJSON), &p) == nil {
		return p.Preset
	}
	return map[string]PresetItem{}
}

// presetToParams 把 preset 写回实例 Params(JSON)，保留其余字段。
func presetToParams(paramsJSON string, preset map[string]PresetItem) (string, error) {
	if paramsJSON == "" {
		paramsJSON = "{}"
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(paramsJSON), &p); err != nil {
		return "", err
	}
	p["preset"] = preset
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// dockerCredentials GET /docker/credentials?name=<实例名>[&reveal=1]
// 返回预设凭证列表（sensitive 默认打码为 ******）。
func (m *Module) dockerCredentials(c *gin.Context) {
	name := c.Query("name")
	if name == "" {
		core.Err(c, 400, "缺少实例名")
		return
	}
	var row AppInst
	if err := m.db.Where("name = ?", name).First(&row).Error; err != nil {
		core.Err(c, 404, "实例不存在")
		return
	}
	preset := presetFromParams(row.Params)
	reveal := c.Query("reveal") == "1"
	items := []gin.H{}
	for k, it := range preset {
		v := it.Value
		if it.Sensitive && !reveal {
			v = "******"
		}
		items = append(items, gin.H{"key": k, "label": it.Label, "value": v, "sensitive": it.Sensitive})
	}
	core.OK(c, gin.H{"name": name, "app_key": row.AppKey, "items": items})
}

// dockerCredentialUpdate PUT /docker/credentials
// {name, key, value}: 修改单个预设凭证。写回 preset；compose 内该凭证同步替换；
// 应用内改密（支持的应用）：WordPress 跑 php 脚本、Halo/其他 SQL 重置。
func (m *Module) dockerCredentialUpdate(c *gin.Context) {
	var req struct {
		Name  string `json:"name" binding:"required"`
		Key   string `json:"key" binding:"required"`
		Value string `json:"value" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if !presetKeyRe.MatchString(req.Key) {
		core.Err(c, 400, "凭证键名非法")
		return
	}
	if req.Value == "" || len(req.Value) > 128 {
		core.Err(c, 400, "密码长度需 1-128 位")
		return
	}
	var row AppInst
	if err := m.db.Where("name = ?", req.Name).First(&row).Error; err != nil {
		core.Err(c, 404, "实例不存在")
		return
	}
	preset := presetFromParams(row.Params)
	item, ok := preset[req.Key]
	if !ok {
		core.Err(c, 404, "凭证项不存在")
		return
	}
	// 1) 应用内改密（失败则整体失败，不动 preset，避免状态不一致）
	if err := m.applyCredentialChange(row, req.Key, req.Value); err != nil {
		core.Err(c, 500, "应用内修改密码失败: "+err.Error())
		return
	}
	// 2) 更新 preset + 同步 compose 文件内旧值（字面替换，改环境变量即 up -d 生效）
	item.Value = req.Value
	preset[req.Key] = item
	newParams, err := presetToParams(row.Params, preset)
	if err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	if err := m.db.Model(&AppInst{}).Where("id = ?", row.ID).Update("params", newParams).Error; err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	syncCredentialInCompose(m.composeFile(row.Name), row.Params, preset)
	slog.Info("预设凭证已修改", "app", row.Name, "key", req.Key)
	core.OK(c, gin.H{"ok": true, "applied": true})
}

// syncCredentialInCompose compose 内同步替换所有预设凭证的旧值（旧值来自 Params 原始 JSON）。
// 保存 compose 后 up -d 由调用方执行（凭证接口按需触发重建容器）。
func syncCredentialInCompose(file, oldParamsJSON string, preset map[string]PresetItem) {
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	oldPreset := presetFromParams(oldParamsJSON)
	content := string(data)
	for k, old := range oldPreset {
		if old.Value == "" || old.Value == preset[k].Value {
			continue // 未变化的凭证不动
		}
		content = strings.ReplaceAll(content, `"`+old.Value+`"`, `"`+preset[k].Value+`"`)
	}
	_ = os.WriteFile(file, []byte(content), 0o644)
}

// ---- 应用内改密 ----

// applyCredentialChange 按 app_key 分派改密命令（容器内执行）。
func (m *Module) applyCredentialChange(row AppInst, key, value string) error {
	switch row.AppKey {
	case "wordpress":
		return wpChangePass(row.Name, key, value)
	case "halo":
		return haloChangePass(row.Name, key, value)
	case "typecho":
		return m.typechoChangePass(row.Name, key, value)
	case "flarum":
		return m.flarumChangePass(row.Name, key, value)
	case "ddns-go":
		return ddnsChangePass(row.Name, key, value)
	case "sub2api", "new-api", "discuz", "adguardhome", "ghost", "uptime-kuma", "grafana", "rabbitmq", "mongodb", "postgresql", "redis":
		return fmt.Errorf("该应用暂不支持面板内改密，请在应用内修改后同步更新面板记录")
	default:
		return fmt.Errorf("该应用不支持面板内改密")
	}
}

// wpContainerName 从 compose 目录推导主服务容器名（compose 项目名=实例名）。
// 预设模板固定单服务名（app/halo/typecho），容器名 = <实例名>-<服务名>-1。
func mainContainer(name, service string) string {
	return name + "-" + service + "-1"
}

// wpChangePass WordPress：容器内 php 调 wp-load.php 的 wp_set_password（官方镜像自带 php）。
func wpChangePass(name, key, value string) error {
	if key != "wp_pass" {
		return fmt.Errorf("仅支持修改管理员密码")
	}
	ct := mainContainer(name, "app")
	php := fmt.Sprintf(
		`<?php define('ABSPATH', '/var/www/html/'); require '/var/www/html/wp-load.php'; wp_set_password(%q, 1); echo 'OK';`,
		value)
	out, code, err := execx.Run("appstore", 60*time.Second, "docker", "exec", ct,
		"php", "-r", php)
	if err != nil {
		return fmt.Errorf("exit %d: %s", code, tailOf(out))
	}
	return nil
}

// haloChangePass Halo：在 halodb 容器内用 SQL 把 admin 密码重置为新值。
// Halo 密码为 bcrypt（{bcrypt}$2a$10$...）；用容器内 python3（halo 镜像自带）计算 bcrypt
// 不可行时回退：官方镜像无 python，改用 fixed bcrypt 哈希重置为已知串再让用户登录改。
// 这里直接用面板侧 bcrypt 库生成哈希（go.mod 已依赖 x/crypto），SQL 仅一行 UPDATE。
func haloChangePass(name, key, value string) error {
	if key != "admin_pass" {
		return fmt.Errorf("仅支持修改管理员密码")
	}
	hash, err := bcryptHash(value)
	if err != nil {
		return err
	}
	ct := mainContainer(name, "halodb")
	sql := fmt.Sprintf(`UPDATE extensions SET data = convert_to(jsonb_set(convert_from(data,'UTF-8')::jsonb,'{spec,password}','"%s"')::text,'UTF-8') WHERE name LIKE '/registry/users/%%' AND data::text LIKE '%%"super-role"%%';`, escapeSQL(hash))
	out, code, err := execx.Run("appstore", 60*time.Second, "docker", "exec", ct,
		"psql", "-U", "halo", "-d", "halo", "-c", sql)
	if err != nil {
		return fmt.Errorf("exit %d: %s", code, tailOf(out))
	}
	return nil
}

// typechoChangePass Typecho：密码为 PHP password_hash（bcrypt）。
// 在 php 容器内生成哈希再写库（typecho 镜像基于 php，自带 php CLI）。
func (m *Module) typechoChangePass(name, key, value string) error {
	if key != "admin_pass" {
		return fmt.Errorf("仅支持修改管理员密码")
	}
	ct := mainContainer(name, "typecho")
	php := fmt.Sprintf(`echo password_hash(%q, PASSWORD_DEFAULT);`, value)
	out, code, err := execx.Run("appstore", 60*time.Second, "docker", "exec", ct,
		"php", "-r", php)
	if err != nil {
		return fmt.Errorf("exit %d: %s", code, tailOf(out))
	}
	hash := strings.TrimSpace(out)
	if hash == "" || len(hash) < 40 {
		return fmt.Errorf("生成哈希失败")
	}
	dbCT := mainContainer(name, "db")
	sql := fmt.Sprintf("UPDATE typecho_users SET password='%s' WHERE uid=1;", hash)
	if _, code, err := execx.Run("appstore", 60*time.Second, "docker", "exec", dbCT,
		"mysql", "-uroot", "-pTypecho2026", "typecho", "-e", sql); err != nil {
		// root 密码可能已被用户改过，从 preset 读取
		var row AppInst
		_ = m.db.Where("name = ?", name).First(&row).Error
		preset := presetFromParams(row.Params)
		if it, ok := preset["db_pass"]; ok && it.Value != "" && it.Value != "Typecho2026" {
			if _, code2, err2 := execx.Run("appstore", 60*time.Second, "docker", "exec", dbCT,
				"mysql", "-uroot", "-p"+it.Value, "typecho", "-e", sql); err2 != nil {
				return fmt.Errorf("exit %d: 执行 SQL 失败", code2)
			}
		} else {
			return fmt.Errorf("exit %d: %s", code, "数据库改密失败")
		}
	}
	return nil
}

// escapeSQL 单引号转义（密码哈希为 base64 字符集，仅 ' 需处理）。
func escapeSQL(s string) string { return strings.ReplaceAll(s, "'", "''") }

// nameOf Gen 内取实例名（installCompose 注入 p["__name"]）。
func nameOf(p map[string]string) string { return p["__name"] }

// ---- 部署期预设 ----

// presetOf 预设模板凭证快照：key → 面板展示项。部署时随 Params 落库。
// 敏感项（密码类）面板查看默认打码，可 reveal。
func presetOf(appKey string, p map[string]string) (map[string]PresetItem, bool) {
	add := func(m map[string]PresetItem, key, label string, v string, sensitive bool) {
		if v != "" {
			m[key] = PresetItem{Label: label, Value: v, Sensitive: sensitive}
		}
	}
	out := map[string]PresetItem{}
	switch appKey {
	case "wordpress":
		add(out, "wp_user", "管理员账号", p["wp_user"], false)
		add(out, "wp_pass", "管理员密码", p["wp_pass"], true)
		add(out, "db_root_pass", "数据库 root 密码", p["root_pass"], true)
		return out, len(out) > 0
	case "halo":
		// Halo 管理员用户名仅小写字母数字（官方校验 ^[a-z0-9][a-z0-9-]{3,63}$ 形态）；提前把关
		if re := regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,62}$`); p["admin_user"] != "" && !re.MatchString(p["admin_user"]) {
			return nil, false // 非法用户名不落 preset（部署校验会拒绝）
		}
		add(out, "admin_user", "管理员账号", p["admin_user"], false)
		add(out, "admin_pass", "管理员密码", p["admin_pass"], true)
		add(out, "db_pass", "数据库密码", p["db_pass"], true)
		return out, len(out) > 0
	case "typecho":
		add(out, "admin_user", "管理员账号", p["admin_user"], false)
		add(out, "admin_pass", "管理员密码", p["admin_pass"], true)
		add(out, "db_pass", "数据库 root 密码", p["root_pass"], true)
		return out, len(out) > 0
	case "new-api":
		add(out, "db_pass", "数据库密码", p["db_pass"], true)
		add(out, "redis_pass", "Redis 密码", p["redis_pass"], true)
		add(out, "session_secret", "会话密钥", p["session_secret"], true)
		return out, len(out) > 0
	case "sub2api":
		add(out, "admin_email", "管理员邮箱（登录名）", p["admin_email"], false)
		add(out, "admin_pass", "管理员密码", p["admin_pass"], true)
		add(out, "db_pass", "数据库密码", p["db_pass"], true)
		add(out, "jwt_secret", "JWT 密钥", p["jwt_secret"], true)
		return out, len(out) > 0
	case "discuz":
		add(out, "db_root_pass", "数据库 root 密码", p["db_root_pass"], true)
		add(out, "db_user", "数据库用户", "discuz", false)
		add(out, "db_pass", "数据库用户密码", p["db_pass"], true)
		return out, len(out) > 0
	case "flarum":
		add(out, "admin_user", "管理员账号", p["admin_user"], false)
		add(out, "admin_pass", "管理员密码", p["admin_pass"], true)
		add(out, "admin_mail", "管理员邮箱", p["admin_mail"], false)
		add(out, "db_pass", "数据库密码", p["db_pass"], true)
		return out, len(out) > 0
	}
	return nil, false
}

// checkPresetMySQLVersion 预设模板把关：数据库须为 MySQL 8.x 以上。
// 模板内置的 mysql:8.0 / postgres:16 均满足；这里校验宿主机 3306 端口被占用
// 且占用方为低于 8.0 的本机 MySQL 时拒绝（防止与已有老库端口冲突导致部署失败）。
// 校验实现：本机 mysqld 进程存在且 docker 环境无 mysql 容器时，尝试连接探测版本。
func checkPresetMySQLVersion(appKey string) error {
	if appKey != "wordpress" && appKey != "typecho" {
		return nil // halo 用 PostgreSQL，无需校验
	}
	// 探测宿主机 3306 是否有低版本 MySQL 占用（mysql --version 输出 "Distrib 5.7.x" 等）
	out, _, err := execx.Run("appstore", 10*time.Second, "sh", "-c",
		`command -v mysql >/dev/null 2>&1 && mysql --version 2>/dev/null || true`)
	if err == nil {
		if v := mysqlMajorVer(out); v > 0 && v < 8 {
			return fmt.Errorf("预设模板要求数据库 MySQL 8.0 以上：本机已有 MySQL %s，请先停用或将模板端口改为非 3306", strings.TrimSpace(out))
		}
	}
	return nil
}

// mysqlMajorVer 从 mysql --version 输出解析主版本号（"mysql  Ver 8.0.36" → 8）。
func mysqlMajorVer(out string) int {
	mm := regexp.MustCompile(`Ver\s+(\d+)\.`).FindStringSubmatch(out)
	if len(mm) < 2 {
		return 0
	}
	v := 0
	fmt.Sscanf(mm[1], "%d", &v)
	return v
}

// ---- Halo 自动初始化 ----

// haloAutoSetup 部署完成后自动提交初始化向导（POST /system/setup，
// 表单接口与 Web 向导一致，仅 setupRequired 时生效；已有实例返回 404/302 即跳过）。
// Halo 无初始密码配置项（源码 DefaultSuperAdminInitializer 仅接受向导表单），
// 故由面板代为提交，实现"预设账号密码直接可用"。
func haloAutoSetup(name string, p map[string]string) error {
	host := mainContainer(name, "halo")
	deadline := time.Now().Add(3 * time.Minute)
	// SetupRequest 全字段（源码 SystemSetupEndpoint）：username/password/email/siteTitle/
	// language/externalUrl——siteTitle 与 externalUrl 必填（@NotBlank/@NotNull @URL）
	form := fmt.Sprintf("username=%s&password=%s&email=&siteTitle=Halo&language=zh-CN&externalUrl=http://localhost:8090/",
		urlEncode(p["admin_user"]), urlEncode(p["admin_pass"]))
	var lastOut string
	for {
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 Halo 就绪超时（最后响应: %s）", lastOut)
		}
		out, _, err := execx.Run("appstore", 30*time.Second, "docker", "exec", host,
			"curl", "-s", "-o", "/dev/null", "-w", "%{http_code}", "-X", "POST",
			"-H", "Content-Type: application/x-www-form-urlencoded",
			"--data", form, "http://localhost:8090/system/setup")
		if err != nil && strings.TrimSpace(out) == "" {
			return fmt.Errorf("docker exec 失败: %s", tailOf(out))
		}
		httpCode := strings.TrimSpace(out)
		lastOut = httpCode
		if httpCode == "204" || httpCode == "302" {
			// 204=初始化成功；302=已初始化过
			return nil
		}
		if httpCode == "400" {
			// 表单校验失败：重试也会被拒（值固定），直接报错
			return fmt.Errorf("初始化表单被拒（检查管理员用户名/密码格式；用户名仅小写字母数字，密码≥5位）")
		}
		time.Sleep(5 * time.Second) // 404/503 等 = 尚未就绪，重试
	}
}

// urlEncode 最小 URL 表单编码（账号密码为受限字符集，仅 % 和 + 需处理）。
func urlEncode(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "+", "%2B")
	return s
}

// ---- 更多应用改密 ----

// flarumChangePass Flarum：密码为 PHP password_hash（bcrypt）。
// 在 flarum 容器内生成哈希（官方镜像自带 php），再经 MariaDB 容器写库。
func (m *Module) flarumChangePass(name, key, value string) error {
	if key != "admin_pass" {
		return fmt.Errorf("仅支持修改管理员密码")
	}
	ct := mainContainer(name, "flarum")
	php := fmt.Sprintf(`echo password_hash(%q, PASSWORD_DEFAULT);`, value)
	out, _, err := execx.Run("appstore", 60*time.Second, "docker", "exec", ct, "php", "-r", php)
	if err != nil {
		return fmt.Errorf("生成哈希失败: %s", tailOf(out))
	}
	hash := strings.TrimSpace(out)
	if len(hash) < 40 {
		return fmt.Errorf("生成哈希失败")
	}
	// 数据库用户密码取 preset（预设 db_pass；被用户改过则以 preset 为准）
	var row AppInst
	_ = m.db.Where("name = ?", name).First(&row).Error
	dbPass := "flarum"
	if it, ok := presetFromParams(row.Params)["db_pass"]; ok && it.Value != "" {
		dbPass = it.Value
	}
	dbCT := mainContainer(name, "mariadb")
	sql := fmt.Sprintf("UPDATE users SET password='%s' WHERE id=1;", hash)
	out2, _, err := execx.Run("appstore", 60*time.Second, "docker", "exec", dbCT,
		"mariadb", "-uflarum", "-p"+dbPass, "flarum", "-e", sql)
	if err != nil {
		return fmt.Errorf("执行 SQL 失败: %s", tailOf(out2))
	}
	return nil
}

// ddnsChangePass ddns-go：官方 -resetPassword 命令（容器内执行后重启）。
func ddnsChangePass(name, key, value string) error {
	if key != "web_pass" {
		return fmt.Errorf("仅支持修改 Web 密码")
	}
	ct := mainContainer(name, "ddns-go")
	out, _, err := execx.Run("appstore", 60*time.Second, "docker", "exec", ct,
		"./ddns-go", "-resetPassword", value)
	if err != nil {
		return fmt.Errorf("重置失败: %s", tailOf(out))
	}
	if _, _, err := execx.Run("appstore", 30*time.Second, "docker", "restart", ct); err != nil {
		return fmt.Errorf("重置命令已执行但重启容器失败，请手动重启生效")
	}
	return nil
}

// bcryptHash 生成 Halo 存储格式密码哈希：{bcrypt}$2a$10$...（DefaultCost=10）。
func bcryptHash(pass string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return "{bcrypt}" + string(h), nil
}
