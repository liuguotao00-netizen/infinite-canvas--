package service

import (
	"encoding/json"
	"errors"
	"io"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	"mfncanvas/internal/platform/kernel"
	"strings"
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

	title, nodeCount, thumbnailURL := ExtractCanvasProjectSummaryFields(string(raw))
	return canvasmodel.CanvasProject{
		OwnerKey:     strings.TrimSpace(userID),
		ID:           metadata.ID,
		ProjectData:  string(raw),
		Title:        title,
		NodeCount:    nodeCount,
		ThumbnailURL: thumbnailURL,
		CreatedAt:    metadata.CreatedAt,
		UpdatedAt:    metadata.UpdatedAt,
	}, nil
}

// ExtractCanvasProjectSummaryFields 从画布 JSON 文档提取列表展示与筛选排序所需的标量列：
// title（截断至 200 rune）、nodeCount 与首个媒体节点缩略图标识。
func ExtractCanvasProjectSummaryFields(projectData string) (title string, nodeCount int, thumbnailURL string) {
	if strings.TrimSpace(projectData) == "" {
		return "", 0, ""
	}
	var doc struct {
		Title string           `json:"title"`
		Nodes []map[string]any `json:"nodes"`
	}
	if json.Unmarshal([]byte(projectData), &doc) != nil {
		return "", 0, ""
	}
	title = truncateCanvasRunes(strings.TrimSpace(doc.Title), 200)
	nodeCount = len(doc.Nodes)
	for _, node := range doc.Nodes {
		nodeType, _ := node["type"].(string)
		if nodeType != "image" && nodeType != "video" && nodeType != "panorama" {
			continue
		}
		meta, _ := node["metadata"].(map[string]any)
		if meta == nil {
			continue
		}
		for _, key := range []string{"storageKey", "previewContent", "content"} {
			if raw, ok := meta[key].(string); ok {
				trimmed := strings.TrimSpace(raw)
				if trimmed != "" && !strings.HasPrefix(trimmed, "data:") && len(trimmed) <= 512 {
					thumbnailURL = trimmed
					return title, nodeCount, thumbnailURL
				}
			}
		}
	}
	return title, nodeCount, thumbnailURL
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
