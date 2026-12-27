package model

// Asset 用户素材目录行。完整客户端 Asset 在 Payload。
type Asset struct {
	ID        string   `json:"id" gorm:"primaryKey;size:80"`
	UserID    string   `json:"userId" gorm:"index:idx_assets_user_updated,priority:1;size:64"`
	FolderID  string   `json:"folderId,omitempty" gorm:"index;size:64"`
	Kind      string   `json:"kind" gorm:"size:32;index"`
	Title     string   `json:"title" gorm:"size:191"`
	CoverURL  string   `json:"coverUrl"`
	Category  string   `json:"category" gorm:"size:191;index"`
	Status    string   `json:"status" gorm:"size:24;index"`
	Tags      []string `json:"tags" gorm:"serializer:json"`
	Payload   string   `json:"payload" gorm:"type:text"`
	CreatedAt string   `json:"createdAt" gorm:"size:64"`
	UpdatedAt string   `json:"updatedAt" gorm:"size:64;index:idx_assets_user_updated,priority:2"`
}

// AssetFolder 用户素材库一层自定义文件夹。
type AssetFolder struct {
	ID        string `json:"id" gorm:"primaryKey;size:64"`
	UserID    string `json:"userId" gorm:"size:64;uniqueIndex:idx_asset_folders_user_name,priority:1"`
	Name      string `json:"name" gorm:"size:80"`
	NameKey   string `json:"-" gorm:"size:80;uniqueIndex:idx_asset_folders_user_name,priority:2"`
	Position  int    `json:"position" gorm:"index"`
	CreatedAt string `json:"createdAt" gorm:"size:64"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}
