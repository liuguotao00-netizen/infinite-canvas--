package service

import (
	gorm "gorm.io/gorm"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	"time"
)

const (
	ToolScopePublic = "public"
	ToolScopeFav    = "favorites"
	ToolScopeCustom = "custom"
	ToolMaxPageSize = 80
)

// 风格 / 特效 / 运镜 / 九宫格目录类型。当前不灌入内置数据，接功能时用 ListCanvasTools + UpsertBuiltinTools。
func IsValidToolType(value string) bool {
	switch value {
	case "style", "motion", "nine_grid", "effect":
		return true
	default:
		return false
	}
}

type ToolListRequest struct {
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	Scope    string `json:"scope"`
	Type     string `json:"type"`
	Tag      string `json:"tag"`
	Search   string `json:"search"`
}

type ToolSummary struct {
	ID        int64     `json:"id"`
	Type      string    `json:"type"`
	LabelEn   string    `json:"labelEn"`
	Label     string    `json:"label"`
	Desc      string    `json:"desc"`
	Tag       string    `json:"tag"`
	Cover     string    `json:"cover"`
	Ratio     string    `json:"ratio"`
	MediaURL  string    `json:"mediaUrl"`
	Source    string    `json:"source"`
	Favorited bool      `json:"favorited"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ToolItem struct {
	ToolSummary
	Prompt    string   `json:"prompt"`
	ExtraInfo []string `json:"extraInfo"`
}

type ToolList struct {
	Tools      []ToolSummary `json:"tools"`
	TotalCount int64         `json:"totalCount"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	HasMore    bool          `json:"hasMore"`
}

func EnsureBuiltinTools(store *gorm.DB) error {
	return adminrepository.NewStore(store).ClearBuiltinTools()
}

func BuildToolSummary(tool admindto.Tool, favorited bool) ToolSummary {
	return ToolSummary{
		ID: tool.ID, Type: tool.Type, LabelEn: tool.LabelEn, Label: tool.Label, Desc: tool.Desc, Tag: tool.Tag,
		Cover: tool.Cover, Ratio: tool.Ratio, MediaURL: tool.MediaURL, Source: tool.Source, Favorited: favorited,
		CreatedAt: tool.CreatedAt, UpdatedAt: tool.UpdatedAt,
	}
}
