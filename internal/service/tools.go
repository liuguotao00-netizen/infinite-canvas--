package service

import (
	"strings"
	"time"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	toolScopePublic   = "public"
	toolScopeFav      = "favorites"
	toolScopeCustom   = "custom"
	toolMaxPageSize   = 80
)

// 风格 / 特效 / 运镜 / 九宫格目录类型。当前不灌入内置数据，接功能时用 ListCanvasTools + UpsertBuiltinTools。
var validToolTypes = map[string]struct{}{
	"style": {}, "motion": {}, "nine_grid": {}, "effect": {},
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

func EnsureBuiltinTools() error {
	return repository.ClearBuiltinTools()
}

func ListCanvasTools(userID string, req ToolListRequest) (*ToolList, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if req.Scope == "" {
		req.Scope = toolScopePublic
	}
	if req.Scope != toolScopePublic && req.Scope != toolScopeFav && req.Scope != toolScopeCustom {
		return nil, kernel.BadAuthRequest("不支持的范围")
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	if req.PageSize > toolMaxPageSize {
		req.PageSize = toolMaxPageSize
	}
	if req.Type != "" {
		if _, ok := validToolTypes[req.Type]; !ok {
			return nil, kernel.BadAuthRequest("不支持的工具类型")
		}
	}
	items, total, err := repository.ListTools(userID, repository.ToolListFilter{
		Page: req.Page, PageSize: req.PageSize, Scope: req.Scope, Type: strings.TrimSpace(req.Type), Tag: strings.TrimSpace(req.Tag), Search: strings.TrimSpace(req.Search),
	})
	if err != nil {
		return nil, err
	}
	tools := make([]ToolSummary, 0, len(items))
	for _, item := range items {
		tools = append(tools, toolSummary(item.Tool, item.Favorited))
	}
	return &ToolList{Tools: tools, TotalCount: total, Page: req.Page, PageSize: req.PageSize, HasMore: int64(req.Page*req.PageSize) < total}, nil
}

func CanvasToolDetail(userID string, toolID int64) (*ToolItem, error) {
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	tool, err := repository.ToolForUser(userID, toolID)
	if err != nil {
		return nil, err
	}
	summary := toolSummary(tool, false)
	return &ToolItem{ToolSummary: summary, Prompt: tool.Prompt, ExtraInfo: repository.ToolExtraInfo(tool.ExtraInfoJSON)}, nil
}

func SetCanvasToolFavorite(userID string, toolID int64, favorite bool) (*ToolItem, error) {
	if _, err := repository.ToolForUser(userID, toolID); err != nil {
		return nil, err
	}
	if favorite {
		if err := repository.AddToolFavorite(userID, toolID); err != nil {
			return nil, err
		}
	} else if err := repository.RemoveToolFavorite(userID, toolID); err != nil {
		return nil, err
	}
	return CanvasToolDetail(userID, toolID)
}

func toolSummary(tool model.Tool, favorited bool) ToolSummary {
	return ToolSummary{
		ID: tool.ID, Type: tool.Type, LabelEn: tool.LabelEn, Label: tool.Label, Desc: tool.Desc, Tag: tool.Tag,
		Cover: tool.Cover, Ratio: tool.Ratio, MediaURL: tool.MediaURL, Source: tool.Source, Favorited: favorited,
		CreatedAt: tool.CreatedAt, UpdatedAt: tool.UpdatedAt,
	}
}
