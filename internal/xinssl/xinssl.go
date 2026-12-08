// Package xinssl XinSSL 付费 SSL 证书 SDK v1.0（源自 xinssl-paid-ssl-sdk-v1.0.zip go/ 目录，
// 仅改包名内嵌编译；对接开放接口 /api/open/v1/paid，用账户余额购买商业 SSL）。
package xinssl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const Version = "1.0.0"

type APIError struct {
	Message    string
	Code       int
	HTTPStatus int
	Data       any
}

func (e *APIError) Error() string { return e.Message }

type Client struct {
	APIKey  string
	BaseURL string
	HTTP    *http.Client
}

func NewClient(apiKey, baseURL string) *Client {
	root := strings.TrimRight(baseURL, "/")
	switch {
	case strings.HasSuffix(root, "/api/open/v1/paid"):
	case strings.HasSuffix(root, "/api/open/v1"):
		root += "/paid"
	default:
		root += "/api/open/v1/paid"
	}
	return &Client{APIKey: apiKey, BaseURL: root, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) GetBalance() (any, error) { return c.json("GET", "/balance", nil, nil) }
func (c *Client) GetMeta() (any, error)    { return c.json("GET", "/meta", nil, nil) }

func (c *Client) ListProducts(query map[string]string) (any, error) {
	if query == nil {
		query = map[string]string{}
	}
	if _, ok := query["page"]; !ok {
		query["page"] = "1"
	}
	if _, ok := query["page_size"]; !ok {
		query["page_size"] = "20"
	}
	return c.json("GET", "/products", nil, query)
}

func (c *Client) GetProduct(productID int) (any, error) {
	return c.json("GET", fmt.Sprintf("/products/%d", productID), nil, nil)
}

func (c *Client) Quote(productID int, domains []string, months int) (any, error) {
	return c.json("POST", "/quote", map[string]any{
		"product_id": productID,
		"months":     months,
		"domains":    domains,
	}, nil)
}

func (c *Client) GetDomainEmails(domain string) (any, error) {
	return c.json("GET", "/domain-emails", nil, map[string]string{"domain": domain})
}

func (c *Client) CreateOrder(productID int, domains []string, validate string, months int, extra map[string]any) (any, error) {
	payload := map[string]any{
		"product_id": productID,
		"months":     months,
		"domains":    domains,
		"validate":   validate,
	}
	// CLOUD-04：extra 只能携带扩展字段（联系人/CSR 模式等），不得覆盖核心订单键——
	// 冲突直接拒绝，防止本地镜像记录覆盖前值而上游实际请求被改写。
	for k, v := range extra {
		if _, core := payload[k]; core {
			return nil, fmt.Errorf("下单扩展字段 %q 与核心订单字段冲突，已拒绝", k)
		}
		payload[k] = v
	}
	return c.json("POST", "/orders", payload, nil)
}

func (c *Client) ListOrders(page, pageSize int) (any, error) {
	return c.json("GET", "/orders", nil, map[string]string{
		"page":      fmt.Sprintf("%d", page),
		"page_size": fmt.Sprintf("%d", pageSize),
	})
}

func (c *Client) GetOrder(orderID string) (any, error) {
	return c.json("GET", "/orders/"+url.PathEscape(orderID), nil, nil)
}

func (c *Client) GetChallenge(orderID string) (any, error) {
	return c.json("GET", "/orders/"+url.PathEscape(orderID)+"/challenge", nil, nil)
}

func (c *Client) VerifyOrder(orderID string) (any, error) {
	return c.json("POST", "/orders/"+url.PathEscape(orderID)+"/verify", nil, nil)
}

func (c *Client) GetCertificate(orderID string) (any, error) {
	return c.json("GET", "/orders/"+url.PathEscape(orderID)+"/certificate", nil, nil)
}

func (c *Client) DownloadZip(orderID string) ([]byte, error) {
	_, body, err := c.request("GET", "/orders/"+url.PathEscape(orderID)+"/download", nil, nil)
	return body, err
}

func (c *Client) CancelOrder(orderID string) (any, error) {
	return c.json("POST", "/orders/"+url.PathEscape(orderID)+"/cancel", nil, nil)
}

func (c *Client) ChangeCheckWay(orderID, validate, emailSuffix, domain string) (any, error) {
	return c.json("POST", "/orders/"+url.PathEscape(orderID)+"/check-way", map[string]any{
		"validate":      validate,
		"email_suffix":  emailSuffix,
		"domain":        domain,
	}, nil)
}

func (c *Client) ResendEmail(orderID, emailSuffix string) (any, error) {
	payload := map[string]any{}
	if emailSuffix != "" {
		payload["email_suffix"] = emailSuffix
	}
	return c.json("POST", "/orders/"+url.PathEscape(orderID)+"/resend-email", payload, nil)
}

func (c *Client) json(method, path string, payload any, query map[string]string) (any, error) {
	_, raw, err := c.request(method, path, payload, query)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, &APIError{Message: "响应不是 JSON", Code: 500, HTTPStatus: 500}
	}
	code, _ := body["code"].(float64)
	if int(code) != 0 {
		msg, _ := body["message"].(string)
		if msg == "" {
			msg = "请求失败"
		}
		return nil, &APIError{Message: msg, Code: int(code), Data: body["data"]}
	}
	return body["data"], nil
}

func (c *Client) request(method, path string, payload any, query map[string]string) (int, []byte, error) {
	u := c.BaseURL + path
	if len(query) > 0 {
		q := url.Values{}
		for k, v := range query {
			if v != "" {
				q.Set(k, v)
			}
		}
		u += "?" + q.Encode()
	}
	var reader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "xinssl-paid-sdk-go/"+Version)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if resp.StatusCode >= 400 {
		var body map[string]any
		msg := resp.Status
		code := resp.StatusCode
		var data any
		if json.Unmarshal(raw, &body) == nil {
			switch d := body["detail"].(type) {
			case string:
				if d != "" {
					msg = d
				}
			case []any:
				// FastAPI 校验错误列表：loc 形如 ["body","domains",0]，拼接为可读信息
				var parts []string
				for _, item := range d {
					m, ok := item.(map[string]any)
					if !ok {
						parts = append(parts, fmt.Sprint(item))
						continue
					}
					loc := ""
					if l, ok := m["loc"].([]any); ok {
						var ls []string
						for _, x := range l {
							ls = append(ls, fmt.Sprint(x))
						}
						loc = strings.Join(ls, ".")
					}
					loc = strings.TrimPrefix(loc, "body.")
					m2, _ := m["msg"].(string)
					if loc != "" {
						parts = append(parts, loc+": "+m2)
					} else {
						parts = append(parts, m2)
					}
				}
				if len(parts) > 0 {
					msg = strings.Join(parts, "; ")
				}
			default:
				if v, ok := body["message"].(string); ok && v != "" {
					msg = v
				}
			}
			if v, ok := body["code"].(float64); ok {
				code = int(v)
			}
			data = body["data"]
		}
		return resp.StatusCode, raw, &APIError{Message: msg, Code: code, HTTPStatus: resp.StatusCode, Data: data}
	}
	return resp.StatusCode, raw, nil
}
