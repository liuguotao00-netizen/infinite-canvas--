// Package model 持有 poselibrary 模块的持久化 GORM 实体，严禁跨模块导入。
package model

import "time"

// PoseLibrarySource 表示姿势参考图库的来源元数据（如 ai-pose-gallery-zh、通用姿势包或站点自建 custom）。
type PoseLibrarySource struct {
	ID          string    `gorm:"column:id;type:varchar(64);primaryKey"`
	SourceKey   string    `gorm:"column:source_key;type:varchar(64);not null;uniqueIndex:ux_pose_library_sources_key"`
	Name        string    `gorm:"column:name;type:varchar(200);not null"`
	Attribution string    `gorm:"column:attribution;type:text;not null;default:''"`
	Homepage    string    `gorm:"column:homepage;type:text;not null;default:''"`
	BaseURL     string    `gorm:"column:base_url;type:text;not null;default:''"`
	CreatedAt   time.Time `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt   time.Time `gorm:"column:updated_at;type:timestamptz;not null"`
}

func (PoseLibrarySource) TableName() string { return "pose_library_sources" }

// PoseLibraryItem 表示单条姿势参考图条目（同 group_key 下的多个视角合并为一张用户侧姿势卡片）。
type PoseLibraryItem struct {
	ID              string     `gorm:"column:id;type:varchar(64);primaryKey"`
	SourceKey       string     `gorm:"column:source_key;type:varchar(64);not null;uniqueIndex:ux_pose_library_items_source_item,priority:1"`
	ItemKey         string     `gorm:"column:item_key;type:varchar(128);not null;uniqueIndex:ux_pose_library_items_source_item,priority:2"`
	GroupKey        string     `gorm:"column:group_key;type:varchar(128);not null;index:idx_pose_library_items_visible,priority:5;index:idx_pose_library_items_group,priority:1"`
	Code            string     `gorm:"column:code;type:varchar(64);not null;default:''"`
	SystemName      string     `gorm:"column:system_name;type:varchar(120);not null;index:idx_pose_library_items_visible,priority:3"`
	Category        string     `gorm:"column:category;type:varchar(120);not null;default:'';index:idx_pose_library_items_visible,priority:4"`
	Name            string     `gorm:"column:name;type:varchar(200);not null"`
	Angle           string     `gorm:"column:angle;type:varchar(40);not null;default:'正面'"`
	Keywords        string     `gorm:"column:keywords;type:text;not null;default:''"`
	SortOrder       int        `gorm:"column:sort_order;type:integer;not null;default:0;index:idx_pose_library_items_group,priority:2"`
	Enabled         bool       `gorm:"column:enabled;type:boolean;not null;default:true;index:idx_pose_library_items_visible,priority:1"`
	Status          string     `gorm:"column:status;type:varchar(24);not null;default:'pending';index:idx_pose_library_items_visible,priority:2;index:idx_pose_library_items_status,priority:1"`
	ErrorMessage    string     `gorm:"column:error_message;type:text;not null;default:''"`
	SourceImageURL  string     `gorm:"column:source_image_url;type:text;not null;default:''"`
	SourceThumbURL  string     `gorm:"column:source_thumb_url;type:text;not null;default:''"`
	ImageStorageKey string     `gorm:"column:image_storage_key;type:varchar(255);not null;default:''"`
	ThumbStorageKey string     `gorm:"column:thumb_storage_key;type:varchar(255);not null;default:''"`
	Width           int        `gorm:"column:width;type:integer;not null;default:0"`
	Height          int        `gorm:"column:height;type:integer;not null;default:0"`
	MimeType        string     `gorm:"column:mime_type;type:varchar(80);not null;default:''"`
	SizeBytes       int64      `gorm:"column:size_bytes;type:bigint;not null;default:0"`
	SyncedAt        *time.Time `gorm:"column:synced_at;type:timestamptz"`
	CreatedAt       time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;type:timestamptz;not null;index:idx_pose_library_items_status,priority:2"`
}

func (PoseLibraryItem) TableName() string { return "pose_library_items" }

// Models 返回 poselibrary 模块全部持久化模型（共 2 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&PoseLibrarySource{},
		&PoseLibraryItem{},
	}
}
