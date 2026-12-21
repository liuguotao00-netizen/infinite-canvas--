package initschema

type OfficialAssetType string

const (
	OfficialAssetTypeText  OfficialAssetType = "text"
	OfficialAssetTypeImage OfficialAssetType = "image"
)

// OfficialAsset 管理端公开素材库。
type OfficialAsset struct {
	ID          string            `json:"id" gorm:"primaryKey"`
	Title       string            `json:"title" gorm:"size:191"`
	Type        OfficialAssetType `json:"type" gorm:"size:32"`
	CoverURL    string            `json:"coverUrl"`
	Tags        []string          `json:"tags" gorm:"serializer:json"`
	Category    string            `json:"category" gorm:"size:191"`
	Description string            `json:"description"`
	Content     string            `json:"content,omitempty"`
	URL         string            `json:"url,omitempty"`
	CreatedAt   string            `json:"createdAt" gorm:"size:64"`
	UpdatedAt   string            `json:"updatedAt" gorm:"size:64"`
}

func (OfficialAsset) TableName() string { return "official_assets" }

// OfficialAssetList 公开素材分页结果。
type OfficialAssetList struct {
	Items      []OfficialAsset `json:"items"`
	Tags       []string        `json:"tags"`
	Categories []string        `json:"categories"`
	Total      int             `json:"total"`
}
