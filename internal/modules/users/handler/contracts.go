package users

import (
	json "encoding/json"
)

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。
type OfficialAssetList struct {
	Items      []OfficialAsset `json:"items"`
	Tags       []string        `json:"tags"`
	Categories []string        `json:"categories"`
	Total      int             `json:"total"`
}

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

type OfficialAssetType string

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

type AssetFolder struct {
	ID        string `json:"id"`
	UserID    string `json:"userId"`
	Name      string `json:"name"`
	NameKey   string `json:"-"`
	Position  int    `json:"position"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type AssetPageFilter struct {
	Kind          string
	Category      string
	FolderID      *string
	Uncategorized bool
	Status        string
	Query         string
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
