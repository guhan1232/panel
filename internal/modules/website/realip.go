package website

import (
	"log/slog"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// realipSet POST /sites/:id/realip：站点级「客户端真实 IP」配置（CDN 透传）。
//
// 站点经 CDN 回源后，Nginx 看到的 $remote_addr 是 CDN 回源 IP；配置后 realip
// 模块按信任网段从指定请求头（如 X-Forwarded-For）还原真实访客 IP，访问日志、
// 流量统计与反代透传给上游的 IP 均为真实值。每站点独立配置（header 为空 =
// 关闭该站点功能），保存走 saveSite 全链路（快照→nginx -t→reload→DB 提交，
// 失败回滚）。与站点编辑 API 字段互不干扰（update 白名单不含 RealIP 字段）。
func (m *Module) realipSet(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Header string `json:"header"` // 客户端真实 IP 请求头；空 = 关闭
		From   string `json:"from"`   // 信任网段（空格/换行分隔）；空 = 信任所有来源
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	req.Header = strings.TrimSpace(req.Header)
	nginxLifecycleMu.Lock()
	defer nginxLifecycleMu.Unlock()
	var s Site
	if err := m.db.First(&s, id).Error; err != nil {
		core.Err(c, 404, "站点不存在")
		return
	}
	s.RealIPHeader = req.Header
	s.RealIPFrom = strings.Join(splitDomains(req.From), " ")
	if err := m.validate(&s); err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	if err := m.saveSite(&s, false); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	slog.Info("站点客户端真实 IP（CDN 透传）配置已更新", "site", s.Name,
		"header", s.RealIPHeader, "from", s.RealIPFrom, "by", c.GetString("user"))
	core.OK(c, gin.H{"real_ip_header": s.RealIPHeader, "real_ip_from": s.RealIPFrom})
}