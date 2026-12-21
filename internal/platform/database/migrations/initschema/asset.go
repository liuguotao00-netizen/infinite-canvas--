package initschema

import "encoding/json"

const (
	AssetStatusConfirmed = "confirmed"
	AssetStatusArchived  = "archived"
	AssetIDMaxLength     = 80
)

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

func (Asset) TableName() string { return "assets" }

// AssetRevision snapshot 用的素材版本戳，不含 payload。
type AssetRevision struct {
	ID        string `json:"id"`
	UpdatedAt string `json:"updatedAt"`
}

type AssetPage struct {
	Assets         []json.RawMessage `json:"assets"`
	KindCounts     map[string]int64  `json:"kindCounts"`
	CategoryCounts map[string]int64  `json:"categoryCounts"`
	FolderCounts   map[string]int64  `json:"folderCounts"`
	Page           int               `json:"page"`
	PageSize       int               `json:"pageSize"`
	Total          int64             `json:"total"`
	HasMore        bool              `json:"hasMore"`
}

type AssetPageFilter struct {
	Kind          string
	Category      string
	FolderID      *string
	Uncategorized bool
	Status        string
	Query         string
}

type AssetFacetRow struct {
	Key   string
	Count int64
}

type AssetSummary struct {
	ID        string `json:"id"`
	FolderID  string `json:"folderId,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Category  string `json:"category,omitempty"`
	Status    string `json:"status,omitempty"`
	Title     string `json:"title"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// AssetFolder 用户素材库一层自定义文件夹。
type AssetFolder struct {
	ID        string `json:"id" gorm:"primaryKey;size:64"`
	UserID    string `json:"userId" gorm:"index;size:64;uniqueIndex:idx_asset_folders_user_name,priority:1"`
	Name      string `json:"name" gorm:"size:80"`
	NameKey   string `json:"-" gorm:"size:80;uniqueIndex:idx_asset_folders_user_name,priority:2"`
	Position  int    `json:"position" gorm:"index"`
	CreatedAt string `json:"createdAt" gorm:"size:64"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}

func (AssetFolder) TableName() string { return "asset_folders" }
