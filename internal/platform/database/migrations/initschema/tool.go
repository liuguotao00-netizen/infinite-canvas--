package initschema

import "time"

type Tool struct {
	ID            int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	Type          string    `json:"type" gorm:"size:24;index"`
	LabelEn       string    `json:"labelEn" gorm:"size:120;index"`
	Label         string    `json:"label" gorm:"size:120"`
	Desc          string    `json:"desc" gorm:"size:500"`
	Tag           string    `json:"tag" gorm:"size:64;index"`
	Cover         string    `json:"cover" gorm:"size:500"`
	ExtraInfoJSON string    `json:"-" gorm:"type:text"`
	Prompt        string    `json:"prompt" gorm:"type:text"`
	Ratio         string    `json:"ratio" gorm:"size:32"`
	MediaURL      string    `json:"mediaUrl" gorm:"size:500"`
	OwnerID       string    `json:"ownerId" gorm:"size:64;index"`
	Source        string    `json:"source" gorm:"size:16;index"`
	Enabled       bool      `json:"enabled" gorm:"index"`
	Visibility    string    `json:"visibility" gorm:"size:16;index"`
	SortWeight    int       `json:"sortWeight" gorm:"index"`
	CreatedAt     time.Time `json:"createdAt" gorm:"index"`
	UpdatedAt     time.Time `json:"updatedAt" gorm:"index"`
}

type ToolFavorite struct {
	ID        int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID    string    `json:"userId" gorm:"size:64;index;uniqueIndex:idx_tool_favorite_user_tool,priority:1"`
	ToolID    int64     `json:"toolId" gorm:"index;uniqueIndex:idx_tool_favorite_user_tool,priority:2"`
	CreatedAt time.Time `json:"createdAt" gorm:"index"`
}
