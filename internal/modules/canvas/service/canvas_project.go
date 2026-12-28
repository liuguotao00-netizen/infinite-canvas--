package service

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"mfncanvas/internal/platform/kernel"
)

type canvasProjectMetadata struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

func CanvasProjectFromRaw(
	userID string,
	raw json.RawMessage,
) (canvasmodel.CanvasProject, error) {
	var metadata canvasProjectMetadata
	if len(raw) == 0 || json.Unmarshal(raw, &metadata) != nil {
		return canvasmodel.CanvasProject{}, errors.New("画布项目数据无效")
	}

	metadata.ID = strings.TrimSpace(metadata.ID)
	metadata.CreatedAt = strings.TrimSpace(metadata.CreatedAt)
	metadata.UpdatedAt = strings.TrimSpace(metadata.UpdatedAt)
	if metadata.ID == "" || metadata.CreatedAt == "" ||
		metadata.UpdatedAt == "" {
		return canvasmodel.CanvasProject{}, errors.New("画布项目数据无效")
	}

	summary := document.ExtractCanvasProjectSummary(string(raw))
	return canvasmodel.CanvasProject{
		OwnerKey:              strings.TrimSpace(userID),
		ID:                    metadata.ID,
		ProjectData:           string(raw),
		Title:                 summary.Title,
		NodeCount:             summary.NodeCount,
		ThumbnailURL:          summary.ThumbnailURL,
		PreviewThumbnailsJSON: summary.PreviewThumbnailsJSON,
		CreatedAt:             metadata.CreatedAt,
		UpdatedAt:             metadata.UpdatedAt,
	}, nil
}

// CanvasProjectFromParsed 直接基于内存节点切片与序列化后的 JSON 原文构造画布行记录（零二次反序列化）。
func CanvasProjectFromParsed(
	ownerKey, id, createdAt, updatedAt, title string,
	nodes []map[string]any,
	raw json.RawMessage,
) (canvasmodel.CanvasProject, error) {
	id = strings.TrimSpace(id)
	createdAt = strings.TrimSpace(createdAt)
	updatedAt = strings.TrimSpace(updatedAt)
	if id == "" || createdAt == "" || updatedAt == "" || len(raw) == 0 {
		return canvasmodel.CanvasProject{}, errors.New("画布项目数据无效")
	}
	summary := document.ExtractCanvasProjectSummaryFromNodes(title, nodes)
	return canvasmodel.CanvasProject{
		OwnerKey:              strings.TrimSpace(ownerKey),
		ID:                    id,
		ProjectData:           string(raw),
		Title:                 summary.Title,
		NodeCount:             summary.NodeCount,
		ThumbnailURL:          summary.ThumbnailURL,
		PreviewThumbnailsJSON: summary.PreviewThumbnailsJSON,
		CreatedAt:             createdAt,
		UpdatedAt:             updatedAt,
	}, nil
}

// ExtractCanvasProjectSummaryFields 从画布 JSON 文档提取列表展示与筛选排序所需的标量列：
// 统一委托 document.ExtractCanvasProjectSummary，保持单一权威实现。
func ExtractCanvasProjectSummaryFields(projectData string) (title string, nodeCount int, thumbnailURL string) {
	summary := document.ExtractCanvasProjectSummary(projectData)
	return summary.Title, summary.NodeCount, summary.ThumbnailURL
}

func CanvasProjectData(
	projects []canvasmodel.CanvasProject,
) []json.RawMessage {
	result := make([]json.RawMessage, 0, len(projects))
	for _, project := range projects {
		raw, err := CanvasProjectPayload(project)
		if err != nil || len(raw) == 0 {
			continue
		}
		result = append(result, raw)
	}
	return result
}

// canvasProjectPayload 行元数据为准的投影。客户端 beforeValue 必须对同一份投影校验。
func CanvasProjectPayload(project canvasmodel.CanvasProject) (json.RawMessage, error) {
	metadata := []struct {
		key   string
		value any
	}{
		{key: "id", value: project.ID},
		{key: "revision", value: project.Revision},
		{key: "createdAt", value: project.CreatedAt},
		{key: "updatedAt", value: project.UpdatedAt},
	}
	replacements := make(map[string]json.RawMessage, len(metadata))
	for _, item := range metadata {
		encoded, err := json.Marshal(item.value)
		if err != nil {
			return nil, err
		}
		replacements[item.key] = encoded
	}

	decoder := json.NewDecoder(strings.NewReader(project.ProjectData))
	opening, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if opening != json.Delim('{') {
		return nil, kernel.BadRequest("画布数据格式错误")
	}

	result := make([]byte, 0, len(project.ProjectData)+128)
	result = append(result, '{')
	written := make(map[string]struct{}, len(replacements))
	first := true
	appendField := func(key string, value json.RawMessage) error {
		if !first {
			result = append(result, ',')
		}
		first = false
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return err
		}
		result = append(result, encodedKey...)
		result = append(result, ':')
		result = append(result, value...)
		return nil
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, kernel.BadRequest("画布数据格式错误")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if replacement, exists := replacements[key]; exists {
			if _, duplicate := written[key]; duplicate {
				continue
			}
			value = replacement
			written[key] = struct{}{}
		}
		if err := appendField(key, value); err != nil {
			return nil, err
		}
	}
	closing, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if closing != json.Delim('}') {
		return nil, kernel.BadRequest("画布数据格式错误")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, kernel.BadRequest("画布数据格式错误")
		}
		return nil, err
	}
	for _, item := range metadata {
		if _, exists := written[item.key]; exists {
			continue
		}
		if err := appendField(item.key, replacements[item.key]); err != nil {
			return nil, err
		}
	}
	result = append(result, '}')
	return json.RawMessage(result), nil
}
