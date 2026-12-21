// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package billing

type okResponse struct {
	OK bool `json:"ok"`
}

type disabledResponse struct {
	Disabled bool `json:"disabled"`
}
