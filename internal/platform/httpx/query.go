package httpx

import (
	kernel "mfncanvas/internal/platform/kernel"
	"net/http"
	"strconv"
)

// ParseQuery 解析列表接口通用查询参数（分页、关键词、时间范围与筛选条件）。
func ParseQuery(r *http.Request) kernel.Query {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	return kernel.Query{
		Keyword:  q.Get("keyword"),
		Date:     q.Get("date"),
		Tags:     q["tag"],
		Category: q.Get("category"),
		Type:     q.Get("type"),
		Scene:    q.Get("scene"),
		Status:   q.Get("status"),
		Provider: q.Get("provider"),
		Method:   q.Get("method"),
		Result:   q.Get("result"),
		Page:     page,
		PageSize: pageSize,
	}
}
