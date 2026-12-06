// products.go 上游查询接口：余额、产品目录、询价（返回官方金额 + 加价后售价）、域名验证邮箱。
package paidcert

import (
	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

func (m *Module) balance(c *gin.Context) {
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.GetBalance()
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

func (m *Module) products(c *gin.Context) {
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	query := map[string]string{}
	for _, k := range []string{"page", "page_size", "audit_type", "brand_key", "keyword"} {
		if v := c.Query(k); v != "" {
			query[k] = v
		}
	}
	// 上游限制 page_size ≤ 50（超出返回 422），这里统一钳制
	if ps, err := atoi64(query["page_size"]); err != 0 || ps <= 0 || ps > 50 {
		query["page_size"] = "50"
	}
	data, err := cl.ListProducts(query)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}

type quoteReq struct {
	ProductID int      `json:"product_id" binding:"required"`
	Domains   []string `json:"domains" binding:"required"`
	Months    int      `json:"months"`
}

// quote POST /paidcert/quote：上游询价。返回中同时给出官方金额（参考基准）与
// 售价（官方价 + 服务费 PriceMarkup），quote 字段保留上游原始数据供前端对比展示。
func (m *Module) quote(c *gin.Context) {
	var req quoteReq
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Months <= 0 {
		req.Months = 12
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.Quote(req.ProductID, req.Domains, req.Months)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	dm, _ := data.(map[string]any)
	official := asString(dm, "amount", "total", "price", "total_price", "pay")
	core.OK(c, gin.H{
		"quote":           data,
		"official_amount": official,
		"sale_amount":     salePriceOf(official),
		"markup":          PriceMarkup,
		"currency":        "CNY",
	})
}

func (m *Module) domainEmails(c *gin.Context) {
	domain := c.Query("domain")
	if domain == "" {
		core.Err(c, 400, "缺少 domain 参数")
		return
	}
	cl, err := m.client()
	if err != nil {
		core.Err(c, 400, err.Error())
		return
	}
	data, err := cl.GetDomainEmails(domain)
	if err != nil {
		core.Err(c, 500, apiErrMsg(err))
		return
	}
	core.OK(c, data)
}