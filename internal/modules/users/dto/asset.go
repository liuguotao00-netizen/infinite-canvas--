package dto

import "encoding/json"

const (
	AssetStatusConfirmed = "confirmed"
	AssetStatusArchived  = "archived"
	AssetIDMaxLength     = 80
)

// Asset 用户素材目录行。完整客户端 Asset 在 Payload。
type Asset struct {
	ID        string   `json:"id"`
	UserID    string   `json:"userId"`
	FolderID  string   `json:"folderId,omitempty"`
	Kind      string   `json:"kind"`
	Title     string   `json:"title"`
	CoverURL  string   `json:"coverUrl"`
	Category  string   `json:"category"`
	Status    string   `json:"status"`
	Tags      []string `json:"tags"`
	Payload   string   `json:"payload"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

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
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	Name      string `json:"name"`
	NameKey   string `json:"-"`
	Position  int    `json:"position"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}
