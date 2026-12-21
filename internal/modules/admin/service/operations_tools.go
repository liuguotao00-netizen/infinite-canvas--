package service

import (
	adminrepo "mfncanvas/internal/modules/admin/repository"

	gorm "gorm.io/gorm"

	adminrepository "mfncanvas/internal/modules/admin/repository"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

func ListCanvasTools(store *gorm.DB, userID string, req ToolListRequest) (*ToolList, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if req.Scope == "" {
		req.Scope = ToolScopePublic
	}
	if req.Scope != ToolScopePublic && req.Scope != ToolScopeFav && req.Scope != ToolScopeCustom {
		return nil, kernel.BadRequest("不支持的范围")
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	if req.PageSize > ToolMaxPageSize {
		req.PageSize = ToolMaxPageSize
	}
	if req.Type != "" {
		if !IsValidToolType(req.Type) {
			return nil, kernel.BadRequest("不支持的工具类型")
		}
	}
	items, total, err := adminrepository.NewStore(store).ListTools(userID, adminrepo.ToolListFilter{
		Page: req.Page, PageSize: req.PageSize, Scope: req.Scope, Type: strings.TrimSpace(req.Type), Tag: strings.TrimSpace(req.Tag), Search: strings.TrimSpace(req.Search),
	})
	if err != nil {
		return nil, err
	}
	tools := make([]ToolSummary, 0, len(items))
	for _, item := range items {
		tools = append(tools, BuildToolSummary(item.Tool, item.Favorited))
	}
	return &ToolList{Tools: tools, TotalCount: total, Page: req.Page, PageSize: req.PageSize, HasMore: int64(req.Page*req.PageSize) < total}, nil
}

func CanvasToolDetail(store *gorm.DB, userID string, toolID int64) (*ToolItem, error) {
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	tool, err := adminrepository.NewStore(store).ToolForUser(userID, toolID)
	if err != nil {
		return nil, err
	}
	summary := BuildToolSummary(tool, false)
	return &ToolItem{ToolSummary: summary, Prompt: tool.Prompt, ExtraInfo: adminrepo.ToolExtraInfo(tool.ExtraInfoJSON)}, nil
}

func SetCanvasToolFavorite(store *gorm.DB, userID string, toolID int64, favorite bool) (*ToolItem, error) {
	if _, err := adminrepository.NewStore(store).ToolForUser(userID, toolID); err != nil {
		return nil, err
	}
	if favorite {
		if err := adminrepository.NewStore(store).AddToolFavorite(userID, toolID); err != nil {
			return nil, err
		}
	} else if err := adminrepository.NewStore(store).RemoveToolFavorite(userID, toolID); err != nil {
		return nil, err
	}
	return CanvasToolDetail(store, userID, toolID)
}
