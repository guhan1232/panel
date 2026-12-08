package auth

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// SameOriginGuard 跨站防护（写方法）：浏览器发起的写请求必须携带与面板同站的
// Origin 或 Referer。以「请求目标 Host 头」为基准比对——无论面板以自定义域名、
// HTTP 还是 HTTPS 访问（Origin 均与目标 Host 一致即同站），三种访问形态天然覆盖。
//   - Origin/Referer 存在但 host 不一致：403 拒绝（跨站 CSRF 主防线，与
//     SameSite=Lax Cookie 双层防护）；
//   - 两者都缺失：非浏览器客户端（APP/curl/桌面版自动化），放行不影响既有用法；
//   - GET/HEAD/OPTIONS：无 CSRF 写入风险，不校验。
func (s *Service) SameOriginGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
		default:
			c.Next()
			return
		}
		host := c.Request.Host
		if origin := c.Request.Header.Get("Origin"); origin != "" {
			if !sameHost(origin, host) {
				slog.Warn("跨站写请求已拒绝", "method", c.Request.Method, "path", c.Request.URL.Path,
					"host", host, "origin", origin, "ip", c.ClientIP())
				core.Err(c, http.StatusForbidden, "跨站请求已拒绝：Origin 与面板访问地址不一致")
				c.Abort()
				return
			}
			c.Next()
			return
		}
		if ref := c.Request.Header.Get("Referer"); ref != "" {
			if !sameHost(ref, host) {
				slog.Warn("跨站写请求已拒绝（Referer）", "method", c.Request.Method, "path", c.Request.URL.Path,
					"host", host, "referer", ref, "ip", c.ClientIP())
				core.Err(c, http.StatusForbidden, "跨站请求已拒绝：Referer 与面板访问地址不一致")
				c.Abort()
				return
			}
		}
		// Origin/Referer 都缺失：非浏览器客户端，放行
		c.Next()
	}
}

// sameHost 判断 URL 的 host（含端口）是否与请求 Host 一致（忽略大小写）。
// 「null」等无 host 的 Origin 一律视为不同站。
func sameHost(rawURL, host string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}