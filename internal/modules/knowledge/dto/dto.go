// Package dto 定义 knowledge 模块对外及跨模块契约，严禁包含 gorm tag。
package dto

import "time"

const (
	ScopeSystem = "system"
	ScopeUser   = "user"

	SourceTypeBuiltin = "builtin"
	SourceTypeManual  = "manual"

	StatusActive   = "active"
	StatusDisabled = "disabled"

	ReviewApproved = "approved"
	ReviewPending  = "pending"
	ReviewRejected = "rejected"

	TrustUserPrivate       = "user_private"
	TrustFirstParty        = "first_party"
	TrustReviewedCommunity = "reviewed_community"
	TrustOfficialTaxonomy  = "official_taxonomy"
	TrustCommunity         = "community"

	PresetAuto            = "auto"
	PresetEcommerceMain   = "ecommerce_main"
	PresetEcommerceDetail = "ecommerce_detail"
	PresetShortDrama      = "short_drama"
)

// SourceItem 是知识源/用户知识集的对外视图。
type SourceItem struct {
	ID             string     `json:"id"`
	Scope          string     `json:"scope"`
	OwnerUserID    string     `json:"ownerUserId,omitempty"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	Domain         string     `json:"domain"`
	SourceType     string     `json:"sourceType"`
	RepoURL        string     `json:"repoUrl,omitempty"`
	Repository     string     `json:"repository,omitempty"`
	CommitRef      string     `json:"commitRef,omitempty"`
	License        string     `json:"license,omitempty"`
	LicenseText    string     `json:"licenseText,omitempty"`
	Version        string     `json:"version,omitempty"`
	Status         string     `json:"status"`
	ErrorMessage   string     `json:"errorMessage,omitempty"`
	LastSyncedAt   *time.Time `json:"lastSyncedAt,omitempty"`
	DuplicateCount int        `json:"duplicateCount"`
	EntryCount     int64      `json:"entryCount"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// EntryItem 是单条知识规范或事实卡片的对外视图。
type EntryItem struct {
	ID              string     `json:"id"`
	SourceID        string     `json:"sourceId"`
	SourceName      string     `json:"sourceName,omitempty"`
	Scope           string     `json:"scope"`
	KnowledgeDomain string     `json:"knowledgeDomain"`
	EntryType       string     `json:"entryType"`
	Title           string     `json:"title"`
	Summary         string     `json:"summary"`
	Guidance        string     `json:"guidance"`
	ContentJSON     string     `json:"contentJson,omitempty"`
	Category        string     `json:"category"`
	Platforms       []string   `json:"platforms"`
	Tags            []string   `json:"tags"`
	Languages       []string   `json:"languages"`
	SourceURL       string     `json:"sourceUrl,omitempty"`
	SourceCommit    string     `json:"sourceCommit,omitempty"`
	License         string     `json:"license,omitempty"`
	Version         string     `json:"version,omitempty"`
	VerifiedAt      *time.Time `json:"verifiedAt,omitempty"`
	ValidUntil      *time.Time `json:"validUntil,omitempty"`
	TrustLevel      string     `json:"trustLevel"`
	ReviewStatus    string     `json:"reviewStatus"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// UserSourcesResponse 返回系统知识库可用态及用户私有知识库列表。
type UserSourcesResponse struct {
	SystemAvailable bool         `json:"systemAvailable"`
	SystemCount     int64        `json:"systemCount"`
	Items           []SourceItem `json:"items"`
}

// CreateUserSourceRequest 创建用户私有知识集请求。
type CreateUserSourceRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
}

// UpdateUserSourceRequest 更新用户私有知识集请求。
type UpdateUserSourceRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Domain      *string `json:"domain,omitempty"`
	Status      *string `json:"status,omitempty"`
}

// CreateUserEntryRequest 创建单条或批量拆条私有知识卡片请求。
type CreateUserEntryRequest struct {
	Title        string   `json:"title"`
	Content      string   `json:"content"`
	MarkdownText string   `json:"markdownText"`
	Tags         []string `json:"tags"`
	Platforms    []string `json:"platforms"`
}

// UpdateUserEntryRequest 更新单条私有知识卡片请求。
type UpdateUserEntryRequest struct {
	Title     *string   `json:"title,omitempty"`
	Content   *string   `json:"content,omitempty"`
	Tags      *[]string `json:"tags,omitempty"`
	Platforms *[]string `json:"platforms,omitempty"`
}

// SearchInput 是 Agent / 业务侧检索知识库的统一输入。
type SearchInput struct {
	UserID             string
	Query              string
	Domain             string
	Category           string
	Platform           string
	Preset             string
	AutoSystem         bool
	PinnedSourceIDs    []string
	MentionedSourceIDs []string
	ExplicitSourceIDs  []string
	Limit              int
}

// SearchHit 是返回给 Agent 模型的裁剪后知识命中项。
type SearchHit struct {
	ID              string   `json:"id"`
	SourceID        string   `json:"sourceId"`
	SourceName      string   `json:"sourceName"`
	Scope           string   `json:"scope"`
	KnowledgeDomain string   `json:"knowledgeDomain,omitempty"`
	DomainLabel     string   `json:"domainLabel"`
	EntryType       string   `json:"entryType"`
	Title           string   `json:"title"`
	Guidance        string   `json:"guidance"`
	Summary         string   `json:"summary"`
	Category        string   `json:"category,omitempty"`
	Platforms       []string `json:"platforms,omitempty"`
	TrustLevel      string   `json:"trustLevel"`
	Score           int      `json:"score"`
}

// EvidenceItem 是返回给前端对话轻轨渲染的精简溯源对象。
type EvidenceItem struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Scope           string `json:"scope"`
	SourceName      string `json:"sourceName"`
	KnowledgeDomain string `json:"knowledgeDomain,omitempty"`
	DomainLabel     string `json:"domainLabel"`
	EntryType       string `json:"entryType"`
	Summary         string `json:"summary"`
	TrustLevel      string `json:"trustLevel"`
}

// SearchResult 是知识检索的统一返回。
type SearchResult struct {
	Hits     []SearchHit    `json:"hits"`
	Evidence []EvidenceItem `json:"evidence"`
	Total    int            `json:"total"`
}

// AdminStatsResponse 是管理后台知识库治理概览数据。
type AdminStatsResponse struct {
	SourceCount       int64            `json:"sourceCount"`
	EntryCount        int64            `json:"entryCount"`
	ApprovedCount     int64            `json:"approvedCount"`
	PendingCount      int64            `json:"pendingCount"`
	RejectedCount     int64            `json:"rejectedCount"`
	ExpiredCount      int64            `json:"expiredCount"`
	LastSyncDuplicate int64            `json:"lastSyncDuplicateCount"`
	CategoryCoverage  map[string]int64 `json:"categoryCoverage"`
	DomainCoverage    map[string]int64 `json:"domainCoverage"`
	Sources           []SourceItem     `json:"sources"`
}

// AdminEntryPageRequest 是管理后台分页查询条目筛选条件。
type AdminEntryPageRequest struct {
	Keyword      string
	Domain       string
	ReviewStatus string
	SourceID     string
	ExpiredOnly  bool
	Page         int
	Limit        int
}

// AdminEntryPageResponse 是管理后台条目分页结果。
type AdminEntryPageResponse struct {
	Items []EntryItem `json:"items"`
	Total int64       `json:"total"`
	Page  int         `json:"page"`
	Limit int         `json:"limit"`
}

// AdminCreateEntryRequest 管理端新建系统知识条目。
type AdminCreateEntryRequest struct {
	SourceID        string     `json:"sourceId"`
	KnowledgeDomain string     `json:"knowledgeDomain"`
	EntryType       string     `json:"entryType"`
	Title           string     `json:"title"`
	Guidance        string     `json:"guidance"`
	Category        string     `json:"category"`
	Platforms       []string   `json:"platforms"`
	Tags            []string   `json:"tags"`
	Languages       []string   `json:"languages"`
	SourceURL       string     `json:"sourceUrl"`
	TrustLevel      string     `json:"trustLevel"`
	ReviewStatus    string     `json:"reviewStatus"`
	ValidUntil      *time.Time `json:"validUntil,omitempty"`
}

// AdminUpdateEntryRequest 管理端编辑系统知识条目。
type AdminUpdateEntryRequest struct {
	KnowledgeDomain *string    `json:"knowledgeDomain,omitempty"`
	EntryType       *string    `json:"entryType,omitempty"`
	Title           *string    `json:"title,omitempty"`
	Guidance        *string    `json:"guidance,omitempty"`
	Category        *string    `json:"category,omitempty"`
	Platforms       *[]string  `json:"platforms,omitempty"`
	Tags            *[]string  `json:"tags,omitempty"`
	Languages       *[]string  `json:"languages,omitempty"`
	SourceURL       *string    `json:"sourceUrl,omitempty"`
	TrustLevel      *string    `json:"trustLevel,omitempty"`
	ReviewStatus    *string    `json:"reviewStatus,omitempty"`
	ValidUntil      *time.Time `json:"validUntil,omitempty"`
	ClearValidUntil bool       `json:"clearValidUntil,omitempty"`
}

// AdminReviewEntryRequest 审核条目请求。
type AdminReviewEntryRequest struct {
	ReviewStatus string `json:"reviewStatus"`
}

// AdminToggleSourceRequest 启停知识源请求。
type AdminToggleSourceRequest struct {
	Enabled bool `json:"enabled"`
}

// BootstrapSummary 记录内置离线知识包引导或重同步结果。
type BootstrapSummary struct {
	BundleHash      string `json:"bundleHash"`
	SourcesInserted int64  `json:"sourcesInserted"`
	SourcesUpdated  int64  `json:"sourcesUpdated"`
	EntriesInserted int64  `json:"entriesInserted"`
	EntriesUpdated  int64  `json:"entriesUpdated"`
	Skipped         bool   `json:"skipped"`
}

// CategoryNode 是管理端行业品类树单个节点视图。
type CategoryNode struct {
	ID          string `json:"id"`
	ParentID    string `json:"parentId"`
	RootID      string `json:"rootId"`
	Name        string `json:"name"`
	NameEn      string `json:"nameEn"`
	Path        string `json:"path"`
	PathEn      string `json:"pathEn"`
	Depth       int    `json:"depth"`
	Children    int    `json:"children"`
	Descendants int    `json:"descendants"`
}

// CategoryPlaybook 是行业或细分品类祖先的视觉创作方法视图。
type CategoryPlaybook struct {
	ID         string `json:"id"`
	Group      string `json:"group"`
	DesignKey  string `json:"designKey"`
	Scene      string `json:"scene"`
	Focus      string `json:"focus"`
	Typography string `json:"typography"`
	Layout     string `json:"layout"`
	Story      string `json:"story"`
}

// CategoryMatch 是行业品类树单行浏览结果。
type CategoryMatch struct {
	Node             CategoryNode     `json:"node"`
	Confidence       string           `json:"confidence,omitempty"`
	MethodAncestorID string           `json:"methodAncestorId"`
	MethodScope      string           `json:"methodScope"`
	Group            string           `json:"group"`
	Playbook         CategoryPlaybook `json:"playbook"`
}

// CategorySourceMeta 是行业品类树上游版本元数据。
type CategorySourceMeta struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	URL     string `json:"url"`
	License string `json:"license"`
	Nodes   int    `json:"nodes"`
	Roots   int    `json:"roots"`
	Leaves  int    `json:"leaves"`
	Level2  int    `json:"level2"`
}

// CategoryCoverage 是行业品类覆盖率摘要。
type CategoryCoverage struct {
	Source               CategorySourceMeta `json:"source"`
	IndustryMethods      int                `json:"industryMethods"`
	SpecializedAncestors int                `json:"specializedAncestors"`
	CoverageBoundary     string             `json:"coverageBoundary"`
}

// AdminCategoryPageRequest 是管理端行业品类浏览与搜索参数。
type AdminCategoryPageRequest struct {
	Parent string
	Query  string
	Page   int
	Limit  int
}

// AdminCategoryPageResponse 是管理端行业品类分页结果。
type AdminCategoryPageResponse struct {
	Nodes    []CategoryMatch  `json:"nodes"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	Limit    int              `json:"limit"`
	Lineage  []CategoryNode   `json:"lineage"`
	Coverage CategoryCoverage `json:"coverage"`
}

// StylePresetItem 是前台可视化风格色板单条投影（从活跃系统知识条目单源生成）。
type StylePresetItem struct {
	Key     string   `json:"key"`
	Group   string   `json:"group"`
	Label   string   `json:"label"`
	Palette []string `json:"palette"`
	Summary string   `json:"summary"`
	EntryID string   `json:"entryId"`
}

// AdminImportEntriesRequest 管理端离线批量导入 JSON 或 Markdown 知识包请求。
type AdminImportEntriesRequest struct {
	SourceID            string `json:"sourceId"`
	SourceName          string `json:"sourceName"`
	Format              string `json:"format"` // json | markdown
	Content             string `json:"content"`
	DefaultDomain       string `json:"defaultDomain"`
	DefaultEntryType    string `json:"defaultEntryType"`
	DefaultCategory     string `json:"defaultCategory"`
	DefaultReviewStatus string `json:"defaultReviewStatus"`
}

// AdminImportEntriesResponse 管理端离线批量导入结果明细。
type AdminImportEntriesResponse struct {
	SourceID   string   `json:"sourceId"`
	SourceName string   `json:"sourceName"`
	Imported   int      `json:"imported"`
	Duplicates int      `json:"duplicates"`
	Skipped    int      `json:"skipped"`
	Errors     []string `json:"errors,omitempty"`
}
