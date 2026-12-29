// Package model 持有 knowledge 模块的持久化 GORM 实体，严禁跨模块导入。
package model

import "time"

// KnowledgeSource 表示系统内置知识源或用户私有知识集。
type KnowledgeSource struct {
	ID             string     `gorm:"column:id;type:text;primaryKey"`
	Scope          string     `gorm:"column:scope;type:text;not null;default:'system';index:idx_knowledge_sources_scope_owner,priority:1"`
	OwnerUserID    string     `gorm:"column:owner_user_id;type:text;not null;default:'';index:idx_knowledge_sources_scope_owner,priority:2"`
	Name           string     `gorm:"column:name;type:text;not null"`
	Description    string     `gorm:"column:description;type:text;not null;default:''"`
	Domain         string     `gorm:"column:domain;type:text;not null;default:'general'"`
	SourceType     string     `gorm:"column:source_type;type:text;not null;default:'manual'"`
	RepoURL        string     `gorm:"column:repo_url;type:text;not null;default:''"`
	Repository     string     `gorm:"column:repository;type:text;not null;default:''"`
	CommitRef      string     `gorm:"column:commit_ref;type:text;not null;default:''"`
	License        string     `gorm:"column:license;type:text;not null;default:''"`
	LicenseText    string     `gorm:"column:license_text;type:text;not null;default:''"`
	Version        string     `gorm:"column:version;type:text;not null;default:''"`
	Status         string     `gorm:"column:status;type:text;not null;default:'active';index:idx_knowledge_sources_scope_owner,priority:3"`
	BundleHash     string     `gorm:"column:bundle_hash;type:text;not null;default:''"`
	ErrorMessage   string     `gorm:"column:error_message;type:text;not null;default:''"`
	LastSyncedAt   *time.Time `gorm:"column:last_synced_at;type:timestamptz"`
	DuplicateCount int        `gorm:"column:duplicate_count;type:integer;not null;default:0"`
	CreatedAt      time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt      time.Time  `gorm:"column:updated_at;type:timestamptz;not null"`
}

func (KnowledgeSource) TableName() string { return "knowledge_sources" }

// KnowledgeEntry 表示单条结构化知识规范或事实卡片。
type KnowledgeEntry struct {
	ID              string     `gorm:"column:id;type:text;primaryKey"`
	SourceID        string     `gorm:"column:source_id;type:text;not null;index:idx_knowledge_entries_source,priority:1"`
	Scope           string     `gorm:"column:scope;type:text;not null;default:'system';uniqueIndex:uq_knowledge_entries_scope_owner_hash,priority:1;index:idx_knowledge_entries_retrieval,priority:1;index:idx_knowledge_entries_domain,priority:1,where:knowledge_domain <> ''"`
	OwnerUserID     string     `gorm:"column:owner_user_id;type:text;not null;default:'';uniqueIndex:uq_knowledge_entries_scope_owner_hash,priority:2;index:idx_knowledge_entries_retrieval,priority:2"`
	KnowledgeDomain string     `gorm:"column:knowledge_domain;type:text;not null;default:'';index:idx_knowledge_entries_domain,priority:2,where:knowledge_domain <> ''"`
	EntryType       string     `gorm:"column:entry_type;type:text;not null;default:'general';index:idx_knowledge_entries_retrieval,priority:5"`
	Title           string     `gorm:"column:title;type:text;not null"`
	Summary         string     `gorm:"column:summary;type:text;not null;default:''"`
	ContentJSON     string     `gorm:"column:content_json;type:text;not null;default:'{}'"`
	Category        string     `gorm:"column:category;type:text;not null;default:'general';index:idx_knowledge_entries_retrieval,priority:4"`
	PlatformsJSON   string     `gorm:"column:platforms_json;type:text;not null;default:'[]'"`
	TagsJSON        string     `gorm:"column:tags_json;type:text;not null;default:'[]'"`
	LanguagesJSON   string     `gorm:"column:languages_json;type:text;not null;default:'[]'"`
	RegionsJSON     string     `gorm:"column:regions_json;type:text;not null;default:'[]'"`
	StylesJSON      string     `gorm:"column:styles_json;type:text;not null;default:'[]'"`
	ImageTypesJSON  string     `gorm:"column:image_types_json;type:text;not null;default:'[]'"`
	SourceURL       string     `gorm:"column:source_url;type:text;not null;default:''"`
	SourceCommit    string     `gorm:"column:source_commit;type:text;not null;default:''"`
	License         string     `gorm:"column:license;type:text;not null;default:''"`
	Version         string     `gorm:"column:version;type:text;not null;default:''"`
	VerifiedAt      *time.Time `gorm:"column:verified_at;type:timestamptz"`
	ValidUntil      *time.Time `gorm:"column:valid_until;type:timestamptz;index:idx_knowledge_entries_valid_until,where:valid_until IS NOT NULL"`
	TrustLevel      string     `gorm:"column:trust_level;type:text;not null;default:'first_party'"`
	ReviewStatus    string     `gorm:"column:review_status;type:text;not null;default:'approved';index:idx_knowledge_entries_retrieval,priority:3"`
	DedupHash       string     `gorm:"column:dedup_hash;type:text;not null;uniqueIndex:uq_knowledge_entries_scope_owner_hash,priority:3"`
	CreatedAt       time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;type:timestamptz;not null;index:idx_knowledge_entries_source,priority:2"`
}

func (KnowledgeEntry) TableName() string { return "knowledge_entries" }

// Models 返回 knowledge 模块全部持久化模型（共 2 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&KnowledgeSource{},
		&KnowledgeEntry{},
	}
}
