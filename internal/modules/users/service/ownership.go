package service

import (
	usersdto "mfncanvas/internal/modules/users/dto"
	repository "mfncanvas/internal/modules/users/repository"

	"gorm.io/gorm"
)

// ActiveAssetPayloads 仅返回本人未归档素材，供引用一致性校验。
func ActiveAssetPayloads(tx *gorm.DB, userID string, ids []string) (map[string]string, error) {
	items, err := repository.NewStore(tx).AssetsForUserIDsTx(tx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(items))
	for _, item := range items {
		if item.Status != usersdto.AssetStatusArchived {
			out[item.ID] = item.Payload
		}
	}
	return out, nil
}
func StructuredAssetBytes(tx *gorm.DB, userID string) (int64, error) {
	return repository.NewStore(tx).SumAssetPayloadBytesTx(tx, userID)
}
