package service

import (
	storageservice "mfncanvas/internal/modules/storage/service"

	"encoding/json"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

type canvasMediaAssetReference struct {
	AssetID    string
	ResourceID string
	NodeID     string
}

func CanvasMediaAssetsPendingError() *kernel.AppError {
	err := kernel.BadRequest("画布媒体尚未进入素材库，正在重新对齐")
	err.Reason = kernel.ReasonCanvasMediaAssetsPending
	return err
}

func CanvasResourcesMissingError(resourceIDs []string) *kernel.AppError {
	err := kernel.NewBusinessError(kernel.ReasonCanvasResourcesMissing, "画布引用的素材已变化，当前内容未被覆盖，请修复缺失素材后重试")
	if len(resourceIDs) > 0 {
		err.Details = map[string]any{"resourceIds": resourceIDs}
	}
	return err
}

func CanvasMediaAssetReferences(raw json.RawMessage) ([]canvasMediaAssetReference, []string, error) {
	var payload struct {
		Nodes []struct {
			ID       string `json:"id"`
			Type     string `json:"type"`
			Metadata struct {
				AssetID    string `json:"assetId"`
				StorageKey string `json:"storageKey"`
				Content    string `json:"content"`
			} `json:"metadata"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, nil, err
	}
	references := make([]canvasMediaAssetReference, 0)
	resourceIDs := map[string]struct{}{}
	collectCanvasResourceIDs(raw, resourceIDs)
	for _, node := range payload.Nodes {
		if !isCanvasMediaKind(node.Type) {
			continue
		}
		resourceID := firstCanvasResourceID(node.Metadata.StorageKey, node.Metadata.Content)
		if resourceID == "" {
			continue
		}
		references = append(references, canvasMediaAssetReference{
			AssetID: strings.TrimSpace(node.Metadata.AssetID), ResourceID: resourceID, NodeID: node.ID,
		})
		resourceIDs[resourceID] = struct{}{}
	}
	ids := make([]string, 0, len(resourceIDs))
	for id := range resourceIDs {
		ids = append(ids, id)
	}
	return references, ids, nil
}

func collectCanvasResourceIDs(raw json.RawMessage, into map[string]struct{}) {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return
	}
	walkCanvasResourceIDs(value, into)
}

func walkCanvasResourceIDs(value any, into map[string]struct{}) {
	switch item := value.(type) {
	case string:
		if id := storageservice.ParseResourceID(item); id != "" {
			into[id] = struct{}{}
		}
	case []any:
		for _, child := range item {
			walkCanvasResourceIDs(child, into)
		}
	case map[string]any:
		for _, child := range item {
			walkCanvasResourceIDs(child, into)
		}
	}
}

func DocumentContainsResource(payload, resourceID string) bool {
	ids := map[string]struct{}{}
	collectCanvasResourceIDs(json.RawMessage(payload), ids)
	_, exists := ids[resourceID]
	return exists
}

func firstCanvasResourceID(values ...string) string {
	for _, value := range values {
		if resourceID := storageservice.ParseResourceID(value); resourceID != "" {
			return resourceID
		}
	}
	return ""
}

func isCanvasMediaKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image", "video", "audio", "panorama":
		return true
	default:
		return false
	}
}
