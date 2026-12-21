package service

import (
	"encoding/json"
	usersdto "mfncanvas/internal/modules/users/dto"
	"strings"
)

func ClientAssetPayload(asset usersdto.Asset) json.RawMessage {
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
			status = usersdto.AssetStatusConfirmed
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

func ClientAssetListPayload(asset usersdto.Asset) json.RawMessage {
	raw := ClientAssetPayload(asset)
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

func MustPayloadMap(raw json.RawMessage, id, kind, title, folderID, category, status, createdAt, updatedAt string) map[string]any {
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

func ContainsInlineMediaDataURL(raw json.RawMessage) bool {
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
