package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type CanvasLibrarySummary struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Revision     int64            `json:"revision"`
	CreatedAt    string           `json:"createdAt"`
	UpdatedAt    string           `json:"updatedAt"`
	NodeCount    int              `json:"nodeCount"`
	PreviewNodes []map[string]any `json:"previewNodes"`
}

type CanvasLibraryPage struct {
	Projects []CanvasLibrarySummary `json:"projects"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"pageSize"`
	Total    int64                  `json:"total"`
	HasMore  bool                   `json:"hasMore"`
}

func CurrentUserCanvasProjectsPage(ctx context.Context, page, pageSize int, search, sort string) (CanvasLibraryPage, error) {
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return CanvasLibraryPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if page > 1000000 {
		return CanvasLibraryPage{}, kernel.NewAppError(http.StatusBadRequest, "页码超出范围")
	}
	if pageSize < 1 {
		pageSize = 40
	}
	if pageSize > 50 {
		pageSize = 50
	}
	projects, total, err := repository.ListUserCanvasProjectsPage(ownerKey, page, pageSize, search, sort)
	if err != nil {
		return CanvasLibraryPage{}, err
	}
	result := CanvasLibraryPage{
		Projects: make([]CanvasLibrarySummary, 0, len(projects)),
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  int64(page)*int64(pageSize) < total,
	}
	for _, project := range projects {
		result.Projects = append(result.Projects, canvasLibrarySummary(project))
	}
	return result, nil
}

func CurrentUserCanvasProject(ctx context.Context, canvasID string) (json.RawMessage, model.CanvasProject, error) {
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return nil, model.CanvasProject{}, err
	}
	project, found, err := repository.FindUserCanvasProject(ownerKey, strings.TrimSpace(canvasID))
	if err != nil {
		return nil, model.CanvasProject{}, err
	}
	if !found || project.DeletedAt != "" {
		return nil, model.CanvasProject{}, kernel.NewAppError(http.StatusNotFound, "画布不存在")
	}
	payload, err := canvasProjectPayload(project)
	if err != nil {
		return nil, model.CanvasProject{}, err
	}
	return payload, project, nil
}

func DeleteCurrentUserCanvasProject(ctx context.Context, canvasID string) error {
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return err
	}
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return kernel.NewAppError(http.StatusBadRequest, "画布项目参数无效")
	}
	if err := deleteCanvasProjectsClearingLeases(ownerKey, []string{canvasID}, canvasDeletedAt()); err != nil {
		return err
	}
	CanvasRealtimeChanged(ownerKey, canvasID)
	return nil
}

func canvasLibrarySummary(project model.CanvasProject) CanvasLibrarySummary {
	var document struct {
		Title string           `json:"title"`
		Nodes []map[string]any `json:"nodes"`
	}
	_ = json.Unmarshal([]byte(project.ProjectData), &document)
	preview := make([]map[string]any, 0, 4)
	for _, node := range document.Nodes {
		if len(preview) == 4 {
			break
		}
		nodeType, _ := node["type"].(string)
		if nodeType != "image" && nodeType != "video" && nodeType != "panorama" {
			continue
		}
		item := map[string]any{"position": map[string]int{"x": 0, "y": 0}}
		for _, key := range []string{"id", "type", "title"} {
			if value, ok := node[key].(string); ok {
				item[key] = truncateCanvasRunes(value, 256)
			}
		}
		for _, key := range []string{"width", "height"} {
			if value, ok := node[key].(float64); ok {
				item[key] = value
			}
		}
		metadata := map[string]any{}
		if original, ok := node["metadata"].(map[string]any); ok {
			if key, ok := original["storageKey"].(string); ok && len(key) <= 512 {
				metadata["storageKey"] = key
			}
		}
		item["metadata"] = metadata
		preview = append(preview, item)
	}
	revision := project.Revision
	if revision < 1 {
		revision = 1
	}
	return CanvasLibrarySummary{
		ID:           project.ID,
		Title:        document.Title,
		Revision:     revision,
		CreatedAt:    project.CreatedAt,
		UpdatedAt:    project.UpdatedAt,
		NodeCount:    len(document.Nodes),
		PreviewNodes: preview,
	}
}

func truncateCanvasRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

func canvasDeletedAt() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
