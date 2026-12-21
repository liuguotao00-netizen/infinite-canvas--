package application

import (
	"encoding/json"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storagesvc "mfncanvas/internal/modules/storage/service"

	"gorm.io/gorm"
)

// validateMediaTx 保存画布前校验媒体节点必须同时指向本人就绪 Resource 与素材库 Asset。
func (svc CanvasProjects) validateMediaTx(tx *gorm.DB, userID string, raw json.RawMessage) error {
	references, resourceIDs, err := canvassvc.CanvasMediaAssetReferences(raw)
	if err != nil {
		return settingssvc.BadRequest("画布媒体数据格式错误")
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
	assetPayload, err := svc.ActiveAssets(tx, userID, assetIDs)
	if err != nil {
		return err
	}
	ready, err := storagesvc.ReadyResourceIDs(tx, userID, resourceIDs)
	if err != nil {
		return err
	}
	missing := make([]string, 0)
	for _, resourceID := range resourceIDs {
		if _, exists := ready[resourceID]; !exists {
			missing = append(missing, resourceID)
		}
	}
	if len(missing) > 0 {
		return canvassvc.CanvasResourcesMissingError(missing)
	}
	for _, reference := range references {
		if reference.AssetID == "" {
			return canvassvc.CanvasMediaAssetsPendingError()
		}
		payload, exists := assetPayload[reference.AssetID]
		if !exists {
			return canvassvc.CanvasMediaAssetsPendingError()
		}
		if !canvassvc.DocumentContainsResource(payload, reference.ResourceID) {
			return canvassvc.CanvasMediaAssetsPendingError()
		}
	}
	return nil
}
