package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"mfncanvas/internal/model"
)

func clientAssetPayload(asset model.Asset) json.RawMessage {
	raw := strings.TrimSpace(asset.Payload)
	if raw == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload == nil {
		return json.RawMessage(raw)
	}
	if asset.ID != "" {
		payload["id"] = asset.ID
		payload["kind"] = asset.Kind
		payload["title"] = asset.Title
		if asset.Category != "" {
			payload["category"] = asset.Category
		}
		status := strings.TrimSpace(asset.Status)
		if status == "" {
			status = model.AssetStatusConfirmed
		}
		payload["status"] = status
		if asset.FolderID != "" {
			payload["folderId"] = asset.FolderID
		} else {
			delete(payload, "folderId")
		}
	}
	if _, ok := payload["coverUrl"]; !ok {
		payload["coverUrl"] = asset.CoverURL
	}
	if _, ok := payload["tags"]; !ok {
		if asset.Tags == nil {
			payload["tags"] = []string{}
		} else {
			payload["tags"] = asset.Tags
		}
	}
	if _, ok := payload["createdAt"]; !ok {
		payload["createdAt"] = asset.CreatedAt
	}
	if _, ok := payload["updatedAt"]; !ok {
		payload["updatedAt"] = asset.UpdatedAt
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return json.RawMessage(raw)
	}
	return encoded
}

func clientAssetListPayload(asset model.Asset) json.RawMessage {
	raw := clientAssetPayload(asset)
	if len(raw) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return raw
	}
	if metadata, ok := payload["metadata"].(map[string]any); ok {
		for key := range metadata {
			if key != "projectName" && key != "projectIds" && key != "canvasId" && key != "generationEffectKey" {
				delete(metadata, key)
			}
		}
		if len(metadata) == 0 {
			delete(payload, "metadata")
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return encoded
}

func userAssetFromJSON(userID string, raw json.RawMessage) (model.Asset, error) {
	if len(raw) > 4<<20 {
		return model.Asset{}, errors.New("素材数据超过 4MB，请先把媒体文件保存到资源存储")
	}
	if containsInlineMediaDataURL(raw) {
		return model.Asset{}, errors.New("素材数据包含内嵌媒体，请先上传到资源存储")
	}
	var payload struct {
		ID        string   `json:"id"`
		FolderID  string   `json:"folderId"`
		Kind      string   `json:"kind"`
		Category  string   `json:"category"`
		Status    string   `json:"status"`
		Title     string   `json:"title"`
		CoverURL  string   `json:"coverUrl"`
		Tags      []string `json:"tags"`
		CreatedAt string   `json:"createdAt"`
		UpdatedAt string   `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return model.Asset{}, errors.New("素材数据格式错误")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	id := strings.TrimSpace(payload.ID)
	if id == "" {
		id = newID("ua")
	}
	if utf8.RuneCountInString(id) > model.AssetIDMaxLength {
		return model.Asset{}, errors.New("素材 ID 不能超过 80 个字符")
	}
	kind := strings.TrimSpace(payload.Kind)
	if kind != "text" && kind != "image" && kind != "video" && kind != "audio" {
		return model.Asset{}, errors.New("不支持的素材类型")
	}
	status := strings.TrimSpace(payload.Status)
	if status == "" {
		status = model.AssetStatusConfirmed
	}
	if status != model.AssetStatusConfirmed && status != model.AssetStatusArchived && status != "draft" && status != "review" {
		return model.Asset{}, errors.New("素材 status 无效")
	}
	createdAt := strings.TrimSpace(payload.CreatedAt)
	if createdAt == "" {
		createdAt = now
	}
	updatedAt := strings.TrimSpace(payload.UpdatedAt)
	if updatedAt == "" {
		updatedAt = createdAt
	}
	encoded, err := json.Marshal(mustPayloadMap(raw, id, kind, payload.Title, payload.FolderID, payload.Category, status, createdAt, updatedAt))
	if err != nil {
		return model.Asset{}, err
	}
	return model.Asset{
		ID: id, UserID: userID, FolderID: strings.TrimSpace(payload.FolderID), Kind: kind,
		Title: truncateRunes(strings.TrimSpace(payload.Title), 191), CoverURL: payload.CoverURL,
		Category: truncateRunes(payload.Category, 191), Status: status, Tags: payload.Tags,
		Payload: string(encoded), CreatedAt: createdAt, UpdatedAt: updatedAt,
	}, nil
}

func mustPayloadMap(raw json.RawMessage, id, kind, title, folderID, category, status, createdAt, updatedAt string) map[string]any {
	payload := map[string]any{}
	_ = json.Unmarshal(raw, &payload)
	if payload == nil {
		payload = map[string]any{}
	}
	payload["id"] = id
	payload["kind"] = kind
	payload["title"] = strings.TrimSpace(title)
	payload["status"] = status
	payload["createdAt"] = createdAt
	payload["updatedAt"] = updatedAt
	if strings.TrimSpace(folderID) == "" {
		delete(payload, "folderId")
	} else {
		payload["folderId"] = strings.TrimSpace(folderID)
	}
	if strings.TrimSpace(category) != "" {
		payload["category"] = strings.TrimSpace(category)
	}
	return payload
}

func containsInlineMediaDataURL(raw json.RawMessage) bool {
	var payload any
	if json.Unmarshal(raw, &payload) != nil {
		return false
	}
	return walkInlineMedia(payload)
}

func walkInlineMedia(value any) bool {
	switch item := value.(type) {
	case string:
		text := strings.ToLower(strings.TrimSpace(item))
		return strings.HasPrefix(text, "data:image/") || strings.HasPrefix(text, "data:video/") || strings.HasPrefix(text, "data:audio/")
	case []any:
		for _, child := range item {
			if walkInlineMedia(child) {
				return true
			}
		}
	case map[string]any:
		for _, child := range item {
			if walkInlineMedia(child) {
				return true
			}
		}
	}
	return false
}
