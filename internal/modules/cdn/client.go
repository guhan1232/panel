// 恒枢云 SCDN 开放 API 客户端（https://www.hscsdn.cn/api/index.html）。
// 约定：Bearer 认证；响应先判 ok 再判状态码（部分业务失败仍回 200）；
// 写操作检查 ignored_fields（字段名拼错时仍 200 ok，仅此处可发现）；
// 429/502/503/504 指数退避重试（500 最多一次），400/401/403/404 不重试。
package cdn

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const apiBase = "https://cdn.treeidc.cn"

// Client hscdn API 客户端。
type Client struct {
	key string
	hc  *http.Client
}

func NewClient(key string) *Client {
	return &Client{key: strings.TrimSpace(key), hc: &http.Client{Timeout: 30 * time.Second}}
}

// call 单次请求。返回值 status 为 HTTP 状态码（网络错误为 0）；
// ok:false 或非 JSON 响应时 err 非 nil（此时 data 可能为 nil）。
func (c *Client) call(method, path string, body any) (data map[string]any, status int, err error) {
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, apiBase+path, buf)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, res.StatusCode, err
	}
	var d map[string]any
	if jerr := json.Unmarshal(raw, &d); jerr != nil {
		return nil, res.StatusCode, fmt.Errorf("响应解析失败(HTTP %d): %s", res.StatusCode, truncate(string(raw), 200))
	}
	if ok, _ := d["ok"].(bool); !ok {
		return d, res.StatusCode, fmt.Errorf("HTTP %d: %s", res.StatusCode, str(d["message"], "未知错误"))
	}
	return d, res.StatusCode, nil
}

// Call 带重试的请求（CLOUD-09：按操作幂等性分类，避免非幂等创建被重放）：
//   - 429/503：明确未受理（限流/过载），全部方法可安全重试；
//   - 500：仅幂等方法（GET/DELETE 语义幂等）且仅首次；
//   - 502/504（网关类「结果未知」）：仅 GET 重试——POST 重放可能在上游已成功的
//     情况下重复创建（CDN 站点），DELETE 虽幂等但失败时结果未知，同样仅 GET。
//     非幂等方法的这类错误直接返回，由调用方按绑定表先查后建幂等处理。
func (c *Client) Call(method, path string, body any) (map[string]any, error) {
	backoff := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	idempotent := method == http.MethodGet
	for attempt := 0; ; attempt++ {
		d, status, err := c.call(method, path, body)
		retryable := status == 429 || status == 503 ||
			(idempotent && (status == 502 || status == 504 || status == 500))
		if !retryable || attempt >= len(backoff) {
			return d, err
		}
		time.Sleep(backoff[attempt])
	}
}

// Me GET /api/me：校验密钥，返回账号信息。
func (c *Client) Me() (map[string]any, error) {
	d, err := c.Call("GET", "/api/me", nil)
	if err != nil {
		return nil, err
	}
	u, _ := d["user"].(map[string]any)
	return u, nil
}

// Packages GET /api/me/packages：已购套餐（原始对象透传，前端展示名称/流量/到期）。
func (c *Client) Packages() ([]any, error) {
	d, err := c.Call("GET", "/api/me/packages", nil)
	if err != nil {
		return nil, err
	}
	list, _ := d["packages"].([]any)
	return list, nil
}

// CreateSite POST /api/sites：创建 CDN 站点，返回站点对象（id/cname）与 ignored_fields。
// 注意：该接口不幂等，重试前应先查站点列表确认（本模块按绑定表幂等跳过）。
func (c *Client) CreateSite(payload map[string]any) (site map[string]any, ignored []string, err error) {
	d, err := c.Call("POST", "/api/sites", payload)
	if err != nil {
		return nil, nil, err
	}
	s, _ := d["site"].(map[string]any)
	return s, ignoreFields(d), nil
}

// UpdateSite POST /api/sites/{id}/update：增量更新（如绑定 cert_id）。
func (c *Client) UpdateSite(id int64, payload map[string]any) (ignored []string, err error) {
	d, err := c.Call("POST", fmt.Sprintf("/api/sites/%d/update", id), payload)
	if err != nil {
		return nil, err
	}
	return ignoreFields(d), nil
}

// DeleteSite DELETE /api/sites/{id}：删除 CDN 站点（不可撤销）。
func (c *Client) DeleteSite(id int64) error {
	_, err := c.Call("DELETE", fmt.Sprintf("/api/sites/%d", id), nil)
	return err
}

// SiteDetail GET /api/sites/{id}：站点详情（删除前读取绑定的证书 ID）。
func (c *Client) SiteDetail(id int64) (map[string]any, error) {
	d, err := c.Call("GET", fmt.Sprintf("/api/sites/%d", id), nil)
	if err != nil {
		return nil, err
	}
	s, _ := d["site"].(map[string]any)
	return s, nil
}

// DeleteCert DELETE /api/certs/{id}：删除证书（文档未列出该端点，实测可用；
// 删站点前先清证书，避免账户残留孤儿证书）。
func (c *Client) DeleteCert(id int64) error {
	_, err := c.Call("DELETE", fmt.Sprintf("/api/certs/%d", id), nil)
	return err
}

// UploadCert POST /api/certs/upload：按域名幂等上传证书（同域名原地替换，站点绑定不变）。
// 新建时会自动绑定域名被覆盖的未绑证书站点。
func (c *Client) UploadCert(domain, certPEM, keyPEM string) (int64, error) {
	d, err := c.Call("POST", "/api/certs/upload", map[string]any{
		"domain": domain, "cert_pem": certPEM, "key_pem": keyPEM, "name": domain,
	})
	if err != nil {
		return 0, err
	}
	return toInt64(d["id"]), nil
}

// RefreshCache POST /api/cache/refresh：urls 必须是换行分隔的字符串（不能传数组）。
func (c *Client) RefreshCache(urls []string) error {
	joined := strings.Join(urls, "\n")
	if strings.TrimSpace(joined) == "" {
		return fmt.Errorf("URL不能为空")
	}
	_, err := c.Call("POST", "/api/cache/refresh", map[string]any{"urls": joined})
	return err
}

// ---- 辅助 ----

// ignoreFields 提取响应中的 ignored_fields（字段名写错的唯一提示）。
func ignoreFields(d map[string]any) []string {
	arr, _ := d["ignored_fields"].([]any)
	if len(arr) == 0 {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s := str(v, ""); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func str(v any, def string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return def
}

// toInt64 兼容数字（json 解码为 float64）与字符串数字（上传证书响应的 id 为字符串）。
func toInt64(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	}
	return 0
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
