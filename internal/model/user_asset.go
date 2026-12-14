package model

// UserAsset 用户素材行存储。
type UserAsset struct {
	ID        string   `json:"id" gorm:"primaryKey"`
	UserID    string   `json:"userId" gorm:"index:idx_user_assets_user_updated,priority:1;size:64"`
	Kind      string   `json:"kind" gorm:"size:32"`
	Title     string   `json:"title" gorm:"size:191"`
	CoverURL  string   `json:"coverUrl"`
	Category  string   `json:"category" gorm:"size:191"`
	Tags      []string `json:"tags" gorm:"serializer:json"`
	Payload   string   `json:"payload" gorm:"type:text"`
	CreatedAt string   `json:"createdAt" gorm:"size:64"`
	UpdatedAt string   `json:"updatedAt" gorm:"size:64;index:idx_user_assets_user_updated,priority:2"`
}

type UserAssetList struct {
	Items []UserAsset `json:"items"`
	Total int         `json:"total"`
}
