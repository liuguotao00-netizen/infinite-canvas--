package service

import (
	"strings"

	"gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// LoadLogicalModelPricingSnapshot 读取启用中逻辑模型的当前价格规则快照，供 billing 统一价报价与线路切换复用。
// 模型不存在、已归档、未启用或缺少有效版本时返回 (nil, nil)。
func LoadLogicalModelPricingSnapshot(store *gorm.DB, logicalModelID string) (*pricevalue.LogicalModelPricing, error) {
	logicalModelID = strings.TrimSpace(logicalModelID)
	if logicalModelID == "" {
		return nil, nil
	}
	repo := channelsrepository.NewStore(store)
	item, err := repo.GetLogicalModel(logicalModelID)
	if err != nil {
		if LogicalModelNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if item == nil || item.ArchivedAt != nil || !item.Enabled || strings.TrimSpace(item.ActiveRevisionID) == "" {
		return nil, nil
	}
	revision, err := channelsrepository.GetLogicalModelRevisionByID(store, item.ActiveRevisionID)
	if err != nil {
		return nil, err
	}
	if revision == nil {
		return nil, nil
	}
	return &pricevalue.LogicalModelPricing{
		ID:                                  item.ID,
		Code:                                item.Code,
		RevisionID:                          revision.ID,
		RevisionVersion:                     int64(revision.Version),
		PricePolicy:                         strings.TrimSpace(item.PricePolicy),
		BillingMode:                         strings.TrimSpace(item.BillingMode),
		PriceCurrency:                       "credits",
		UnitPriceMicrocredits:               item.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:         item.InputPriceMicrocredits,
		OutputTokenPriceMicrocredits:        item.OutputPriceMicrocredits,
		CachedTokenPriceMicrocredits:        item.CachedPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:    item.CacheWritePriceMicrocredits,
		ReferenceVideoBilling:               item.ReferenceVideoBilling,
		ReferenceVideoUnitPriceMicrocredits: item.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: item.ReferenceVideoOutputTokenPriceMicrocredits,
		ImagePricing: item.ImagePricing,
	}, nil
}
