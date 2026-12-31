package dto

// AnalyzeProductCardRequest 是商品实拍图 VLM 一键识图填卡的请求载荷（仅接受 1-5 张托管资源键）。
type AnalyzeProductCardRequest struct {
	ImageStorageKeys []string `json:"imageStorageKeys"`
	ProductHint      string   `json:"productHint"`
	Model            string   `json:"model"`
}

// AnalyzeProductCardResponse 是商品实拍图 VLM 识图生成的结构化商品卡草稿。
type AnalyzeProductCardResponse struct {
	Name          string   `json:"name"`
	VisualAnchor  string   `json:"visualAnchor"`
	VerifiedSpecs string   `json:"verifiedSpecs"`
	SellingPoints []string `json:"sellingPoints"`
	AvoidClaims   string   `json:"avoidClaims"`
	Warnings      []string `json:"warnings"`
	Model         string   `json:"model"`
}
