package dto

type OfficialAssetType string

const (
	OfficialAssetTypeText  OfficialAssetType = "text"
	OfficialAssetTypeImage OfficialAssetType = "image"
)

// OfficialAsset 管理端公开素材库。
type OfficialAsset struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Type        OfficialAssetType `json:"type"`
	CoverURL    string            `json:"coverUrl"`
	Tags        []string          `json:"tags"`
	Category    string            `json:"category"`
	Description string            `json:"description"`
	Content     string            `json:"content,omitempty"`
	URL         string            `json:"url,omitempty"`
	CreatedAt   string            `json:"createdAt"`
	UpdatedAt   string            `json:"updatedAt"`
}

// OfficialAssetList 公开素材分页结果。
type OfficialAssetList struct {
	Items      []OfficialAsset `json:"items"`
	Tags       []string        `json:"tags"`
	Categories []string        `json:"categories"`
	Total      int             `json:"total"`
}
