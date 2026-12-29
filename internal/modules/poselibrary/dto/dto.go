// Package dto 定义 poselibrary 模块的纯对外与跨层传输契约（零 gorm 标签）。
package dto

import (
	"io"
	"time"
)

const (
	// SourceAIPoseGalleryZH 是 anhao/ai-pose-gallery-zh 原始 JSON 导入后的来源键。
	SourceAIPoseGalleryZH = "ai-pose-gallery-zh"
	// SourceCustom 是管理员在后台逐张上传的自建姿势来源键。
	SourceCustom = "custom"
	// PackFormatYingce 是兼容影策通用姿势包格式标识。
	PackFormatYingce = "yingce-pose-library"
	// PackFormatGeneric 是通用姿势包格式标识。
	PackFormatGeneric = "pose-library"

	// StatusPending 表示已导入待同步图片。
	StatusPending = "pending"
	// StatusReady 表示原图与缩略图已落入对象存储且可供展示。
	StatusReady = "ready"
	// StatusFailed 表示最近一次图片同步失败。
	StatusFailed = "failed"

	// FileVariantThumb 表示读取缩略图变体。
	FileVariantThumb = "thumb"
	// FileVariantImage 表示读取原图变体。
	FileVariantImage = "image"
)

// SourceView 是姿势来源对外视图。
type SourceView struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Attribution string `json:"attribution"`
	Homepage    string `json:"homepage"`
	BaseURL     string `json:"baseUrl"`
}

// FacetCount 表示筛选维度的选项及命中姿势组数。
type FacetCount struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// CatalogQuery 是普通用户浏览姿势目录的筛选参数。
type CatalogQuery struct {
	Keyword  string
	System   string
	Category string
	Angle    string
	Page     int
	PageSize int
}

// CatalogItem 是姿势卡片内的单个视角条目。
type CatalogItem struct {
	ID      string `json:"id"`
	Angle   string `json:"angle"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Version int64  `json:"version"`
}

// CatalogPose 是普通用户侧的一张姿势卡片（隐藏来源署名）。
type CatalogPose struct {
	Key      string        `json:"key"`
	Code     string        `json:"code"`
	Name     string        `json:"name"`
	System   string        `json:"system"`
	Category string        `json:"category"`
	Items    []CatalogItem `json:"items"`
}

// CatalogFacets 是三层逐级收窄筛选计数。
type CatalogFacets struct {
	Systems    []FacetCount `json:"systems"`
	Categories []FacetCount `json:"categories"`
	Angles     []FacetCount `json:"angles"`
}

// CatalogPage 是 GET /api/v1/pose-library 响应体。
type CatalogPage struct {
	Poses    []CatalogPose `json:"poses"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
	Facets   CatalogFacets `json:"facets"`
}

// ItemFileData 是 GET /api/v1/pose-library/items/:id/file 的二进制载荷。
type ItemFileData struct {
	Data          []byte
	Body          io.ReadCloser
	ContentLength int64
	MimeType      string
	ETag          string
	NotModified   bool
}

// CopyRequest 是 POST /api/v1/pose-library/copy 请求体。
type CopyRequest struct {
	ItemIDs []string `json:"itemIds"`
}

// CopiedResourceView 是复制生成的个人资源摘要。
type CopiedResourceView struct {
	ID         string `json:"id"`
	StorageKey string `json:"storageKey"`
	URL        string `json:"url"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Size       int64  `json:"size"`
	MimeType   string `json:"mimeType"`
}

// CopiedItemView 是复制后的单条姿势结果。
type CopiedItemView struct {
	ItemID   string             `json:"itemId"`
	Name     string             `json:"name"`
	Angle    string             `json:"angle"`
	Resource CopiedResourceView `json:"resource"`
}

// CopyResponse 是 POST /api/v1/pose-library/copy 响应体。
type CopyResponse struct {
	Items []CopiedItemView `json:"items"`
}

// AdminQuery 是管理端列表筛选参数。
type AdminQuery struct {
	Keyword   string
	SourceKey string
	System    string
	Status    string
	Page      int
	PageSize  int
}

// Stats 是管理端姿势库汇总统计。
type Stats struct {
	Total   int64 `json:"total"`
	Ready   int64 `json:"ready"`
	Pending int64 `json:"pending"`
	Failed  int64 `json:"failed"`
	Enabled int64 `json:"enabled"`
}

// SystemSummary 是管理端按来源+体系维度的统计摘要。
type SystemSummary struct {
	SourceKey string `json:"sourceKey"`
	System    string `json:"system"`
	Total     int64  `json:"total"`
	Ready     int64  `json:"ready"`
	Pending   int64  `json:"pending"`
	Failed    int64  `json:"failed"`
	Enabled   int64  `json:"enabled"`
}

// AdminItem 是管理端单条姿势条目详情。
type AdminItem struct {
	ID           string     `json:"id"`
	SourceKey    string     `json:"sourceKey"`
	ItemKey      string     `json:"itemKey"`
	GroupKey     string     `json:"groupKey"`
	Code         string     `json:"code"`
	System       string     `json:"system"`
	Category     string     `json:"category"`
	Name         string     `json:"name"`
	Angle        string     `json:"angle"`
	Keywords     string     `json:"keywords"`
	SortOrder    int        `json:"sortOrder"`
	Enabled      bool       `json:"enabled"`
	Status       string     `json:"status"`
	ErrorMessage string     `json:"errorMessage"`
	Width        int        `json:"width"`
	Height       int        `json:"height"`
	MimeType     string     `json:"mimeType"`
	SizeBytes    int64      `json:"sizeBytes"`
	Version      int64      `json:"version"`
	SyncedAt     *time.Time `json:"syncedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// AdminPage 是 GET /api/admin/pose-library 响应体。
type AdminPage struct {
	Items    []AdminItem     `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
	Stats    Stats           `json:"stats"`
	Sources  []SourceView    `json:"sources"`
	Systems  []SystemSummary `json:"systems"`
}

// CreateItemRequest 是管理端单张上传自建姿势图的入参。
type CreateItemRequest struct {
	Name     string
	System   string
	Category string
	Angle    string
	Code     string
	Keywords string
	GroupKey string
	Data     []byte
}

// UpdateItemRequest 是 PATCH /api/admin/pose-library/items/:id 请求体。
type UpdateItemRequest struct {
	Name     *string `json:"name"`
	System   *string `json:"system"`
	Category *string `json:"category"`
	Angle    *string `json:"angle"`
	Code     *string `json:"code"`
	Keywords *string `json:"keywords"`
	Enabled  *bool   `json:"enabled"`
}

// BulkRequest 是 POST /api/admin/pose-library/bulk 请求体。
type BulkRequest struct {
	Action    string `json:"action"`
	SourceKey string `json:"sourceKey"`
	System    string `json:"system"`
}

// BulkResult 是 POST /api/admin/pose-library/bulk 响应体。
type BulkResult struct {
	Affected int64 `json:"affected"`
}

// ImportPreviewRequest 是 POST /api/admin/pose-library/import/preview 请求体。
type ImportPreviewRequest struct {
	Data    string `json:"data"`
	BaseURL string `json:"baseUrl"`
}

// PreviewSystem 是预览结果中的单个体系统计。
type PreviewSystem struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ImportPreviewResult 是 POST /api/admin/pose-library/import/preview 响应体。
type ImportPreviewResult struct {
	Format  string          `json:"format"`
	Source  SourceView      `json:"source"`
	Total   int             `json:"total"`
	Systems []PreviewSystem `json:"systems"`
	Invalid []string        `json:"invalid,omitempty"`
}

// ImportRequest 是 POST /api/admin/pose-library/import 请求体。
type ImportRequest struct {
	Data    string   `json:"data"`
	BaseURL string   `json:"baseUrl"`
	Systems []string `json:"systems"`
}

// ImportSystem 是导入结果中的单个体系统计。
type ImportSystem struct {
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Imported bool   `json:"imported"`
}

// ImportResult 是 POST /api/admin/pose-library/import 响应体。
type ImportResult struct {
	Source  SourceView     `json:"source"`
	Format  string         `json:"format"`
	Total   int            `json:"total"`
	Created int            `json:"created"`
	Updated int            `json:"updated"`
	Skipped int            `json:"skipped"`
	Invalid []string       `json:"invalid,omitempty"`
	Systems []ImportSystem `json:"systems"`
}

// SyncRequest 是 POST /api/admin/pose-library/sync 请求体。
type SyncRequest struct {
	Limit       int  `json:"limit"`
	RetryFailed bool `json:"retryFailed"`
}

// SyncFailure 是同步失败单条原因摘要。
type SyncFailure struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Message string `json:"message"`
}

// SyncResult 是 POST /api/admin/pose-library/sync 响应体。
type SyncResult struct {
	Processed int           `json:"processed"`
	Succeeded int           `json:"succeeded"`
	Failed    int           `json:"failed"`
	Failures  []SyncFailure `json:"failures,omitempty"`
	Stats     Stats         `json:"stats"`
}
