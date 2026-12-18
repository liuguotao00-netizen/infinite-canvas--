package service

import (
	"encoding/json"
	"net/http"
	"strings"

	"gorm.io/gorm"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type canvasMediaAssetReference struct {
	AssetID    string
	ResourceID string
	NodeID     string
}

func canvasMediaAssetsPendingError() *kernel.AppError {
	err := kernel.BadAuthRequest("画布媒体尚未进入素材库，正在重新对齐")
	err.Reason = kernel.ReasonCanvasMediaAssetsPending
	err.Details = map[string]any{"errorCode": string(kernel.ReasonCanvasMediaAssetsPending), "reason": string(kernel.ReasonCanvasMediaAssetsPending)}
	return err
}

func canvasResourcesMissingError(resourceIDs []string) *kernel.AppError {
	err := kernel.NewAppError(http.StatusConflict, "画布引用的素材已变化，当前内容未被覆盖，请修复缺失素材后重试")
	err.Code = kernel.CodeCanvasResourcesMissing
	err.Reason = kernel.ReasonCanvasResourcesMissing
	err.Details = map[string]any{"resourceIds": resourceIDs, "reason": string(kernel.ReasonCanvasResourcesMissing), "errorCode": string(kernel.ReasonCanvasResourcesMissing)}
	return err
}

// ValidateCanvasMediaAssetsTx 保存画布前校验媒体节点必须同时指向本人就绪 Resource 与素材库 Asset。
func ValidateCanvasMediaAssetsTx(tx *gorm.DB, userID string, raw json.RawMessage) error {
	references, resourceIDs, err := canvasMediaAssetReferences(raw)
	if err != nil {
		return BadAuthRequest("画布媒体数据格式错误")
	}
	if len(references) == 0 && len(resourceIDs) == 0 {
		return nil
	}
	assetIDs := make([]string, 0, len(references))
	for _, reference := range references {
		if reference.AssetID != "" {
			assetIDs = append(assetIDs, reference.AssetID)
		}
	}
	ownedAssets, err := repository.AssetsForUserIDsTx(tx, userID, assetIDs)
	if err != nil {
		return err
	}
	assetPayload := make(map[string]string, len(ownedAssets))
	for _, asset := range ownedAssets {
		if asset.Status == model.AssetStatusArchived {
			continue
		}
		assetPayload[asset.ID] = asset.Payload
	}
	resources, err := repository.ResourcesForUserIDsTx(tx, userID, resourceIDs)
	if err != nil {
		return err
	}
	ready := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		if resource.Status == model.ResourceStatusReady {
			ready[resource.ID] = struct{}{}
		}
	}
	missing := make([]string, 0)
	for _, resourceID := range resourceIDs {
		if _, exists := ready[resourceID]; !exists {
			missing = append(missing, resourceID)
		}
	}
	if len(missing) > 0 {
		return canvasResourcesMissingError(missing)
	}
	for _, reference := range references {
		if reference.AssetID == "" {
			return canvasMediaAssetsPendingError()
		}
		payload, exists := assetPayload[reference.AssetID]
		if !exists {
			return canvasMediaAssetsPendingError()
		}
		if !documentContainsResource(payload, reference.ResourceID) {
			return canvasMediaAssetsPendingError()
		}
	}
	return nil
}

func canvasMediaAssetReferences(raw json.RawMessage) ([]canvasMediaAssetReference, []string, error) {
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
		if id := ParseResourceID(item); id != "" {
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

func documentContainsResource(payload, resourceID string) bool {
	ids := map[string]struct{}{}
	collectCanvasResourceIDs(json.RawMessage(payload), ids)
	_, exists := ids[resourceID]
	return exists
}

func firstCanvasResourceID(values ...string) string {
	for _, value := range values {
		if resourceID := ParseResourceID(value); resourceID != "" {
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
