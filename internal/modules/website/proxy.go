// 容器反代 helper：供 Docker 模块跨包调用（appstore→website 单向依赖）。
// 以 proxy 类型站点复用既有 genConf/校验/nginx reload 链路。
package website

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// CreateProxySite 创建反代站点（容器一键反代入口）。
// name: 站点标识（小写域名式）；domains: 空格分隔域名；upstream: http(s)://host:port。
// 幂等：同名站点已存在时报错（面板层提示去网站模块管理）。
func CreateProxySite(db *gorm.DB, dataDir, name, domains, upstream string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("站点标识非法（小写字母/数字/点/短横线，2-64 位）")
	}
	if upstream == "" || (!strings.HasPrefix(upstream, "http://") && !strings.HasPrefix(upstream, "https://") && !strings.HasPrefix(upstream, "unix:")) {
		return fmt.Errorf("反代目标需以 http:// https:// 或 unix: 开头")
	}
	if splitDomains(domains) == nil {
		return fmt.Errorf("至少填写一个域名")
	}
	var count int64
	db.Model(&Site{}).Where("name = ?", name).Count(&count)
	if count > 0 {
		return fmt.Errorf("同名站点已存在（%s），可在「网站」模块管理", name)
	}
	m := New(db, dataDir)
	s := Site{
		Name:     name,
		Type:     "proxy",
		Upstream: upstream,
		Domains:  domains,
		SubType:  "proxy",
		Enabled:  true,
	}
	if err := m.validate(&s); err != nil {
		return err
	}
	if err := db.Create(&s).Error; err != nil {
		return err
	}
	if err := writeConfWithCheck(confPath(s.Name, true), genConf(&s)); err != nil {
		db.Delete(&s)
		return err
	}
	if out, err := reloadNginx(); err != nil {
		return fmt.Errorf("站点已创建，但 %s %s", out, err.Error())
	}
	openWebPorts()
	slog.Info("容器反代站点已创建", "site", name, "upstream", upstream, "at", time.Now().Format("15:04:05"))
	return nil
}

// ensure core import used (core.OK 由 HTTP 层处理，这里仅 slog)
var _ = core.OK
