package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (store *Store) ListChannelModelPriceTiers(channelModelID string) ([]channelsdto.ChannelModelPriceTier, error) {
	db := store.DB()
	var err error
	var rows []channelsmodel.ChannelModelPriceTier
	// 单个模型价档数量有业务上限，按 2000 条限制防止无界返回。
	err = db.Where("channel_model_id = ?", strings.TrimSpace(channelModelID)).Order("sort_order ASC, id ASC").Limit(2000).Find(&rows).Error
	return toChannelModelPriceTierDTOs(rows), err
}

func (store *Store) AttachChannelModelPriceTiers(item *channelsdto.ChannelModel) error {
	if item == nil || strings.TrimSpace(item.ID) == "" {
		return nil
	}
	tiers, err := store.ListChannelModelPriceTiers(item.ID)
	if err != nil {
		return err
	}
	for i := range tiers {
		channelsdto.HydrateChannelModelPriceTier(&tiers[i])
	}
	item.PriceTiers = tiers
	return nil
}

func (store *Store) SaveChannelModelWithPriceTiers(item *channelsdto.ChannelModel) error {
	db := store.DB()
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		configured := false
		for _, tier := range item.PriceTiers {
			if tier.Enabled && tier.PriceConfigured {
				configured = true
				break
			}
		}
		item.PriceConfigured = configured
		if strings.TrimSpace(item.PriceCurrency) == "" {
			item.PriceCurrency = "credits"
		}
		item.UpdatedAt = now

		var existing channelsmodel.ChannelModel
		var lookupErr error = gorm.ErrRecordNotFound
		if id := strings.TrimSpace(item.ID); id != "" {
			lookupErr = tx.Where("id = ?", id).First(&existing).Error
		}
		if errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			lookupErr = tx.Where("channel_id = ? AND model_key = ?", strings.TrimSpace(item.ChannelID), strings.TrimSpace(item.ModelKey)).First(&existing).Error
		}
		isUpdate := false
		if lookupErr == nil {
			isUpdate = true
			item.ID = existing.ID
			item.CreatedAt = existing.CreatedAt
			item.CapabilityConfigJSON = strings.TrimSpace(string(item.CapabilityConfig))
			if strings.EqualFold(strings.TrimSpace(item.Capability), "audio") {
				item.CapabilityConfigJSON = ""
				item.CapabilityVersion = 0
			} else {
				item.CapabilityVersion = existing.CapabilityVersion + 1
			}
		} else if errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			// 新建活跃行：绝不复活已软删历史行，确保历史主键永久不可变以供订单/任务回溯。
			if strings.TrimSpace(item.ID) == "" {
				item.ID = uuid.NewString()
			} else {
				var historicalCount int64
				if err := tx.Unscoped().Model(&channelsmodel.ChannelModel{}).Where("id = ?", strings.TrimSpace(item.ID)).Count(&historicalCount).Error; err != nil {
					return err
				}
				if historicalCount > 0 {
					item.ID = uuid.NewString()
				}
			}
			item.CreatedAt = now
			item.PriceVersion = 1
			item.CapabilityConfigJSON = strings.TrimSpace(string(item.CapabilityConfig))
			row := toChannelModelModel(*item)
			row.DeletedAt = gorm.DeletedAt{}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		} else {
			return lookupErr
		}

		// 按 ID 或 selector_key 复用既有价档并仅在实质变更时递增 PriceVersion；
		// 先软删除下线价档释放 partial unique index (channel_model_id, selector_key WHERE deleted_at IS NULL)，再原地更新或新建。
		var existingTiers []channelsmodel.ChannelModelPriceTier
		if err := tx.Where("channel_model_id = ?", item.ID).Find(&existingTiers).Error; err != nil {
			return err
		}
		existingByID := make(map[string]channelsmodel.ChannelModelPriceTier, len(existingTiers))
		existingBySelector := make(map[string]channelsmodel.ChannelModelPriceTier, len(existingTiers))
		for _, prev := range existingTiers {
			existingByID[prev.ID] = prev
			if key := strings.TrimSpace(prev.SelectorKey); key != "" {
				existingBySelector[key] = prev
			}
		}
		matchedExisting := make([]*channelsmodel.ChannelModelPriceTier, len(item.PriceTiers))
		keptIDs := make(map[string]struct{}, len(item.PriceTiers))
		for i := range item.PriceTiers {
			tier := &item.PriceTiers[i]
			if id := strings.TrimSpace(tier.ID); id != "" {
				if prev, ok := existingByID[id]; ok {
					if _, used := keptIDs[prev.ID]; !used {
						matchedExisting[i] = &prev
						keptIDs[prev.ID] = struct{}{}
						continue
					}
				}
			}
			if key := strings.TrimSpace(tier.SelectorKey); key != "" {
				if prev, ok := existingBySelector[key]; ok {
					if _, used := keptIDs[prev.ID]; !used {
						matchedExisting[i] = &prev
						keptIDs[prev.ID] = struct{}{}
					}
				}
			}
		}
		tiersChanged := false
		// 第一步：软删除不再保留的旧价档，保护历史订单回溯并释放 selector_key 唯一索引。
		for _, prev := range existingTiers {
			if _, ok := keptIDs[prev.ID]; !ok {
				tiersChanged = true
				if err := tx.Where("id = ?", prev.ID).Delete(&channelsmodel.ChannelModelPriceTier{}).Error; err != nil {
					return err
				}
			}
		}
		// 第二步：两阶段临时 selector_key 避让。
		// 当两条（或多条）保留价档互换或轮换 SelectorKey 时，直接顺序 Save 会撞上
		// (channel_model_id, selector_key) WHERE deleted_at IS NULL 唯一索引；
		// 事务内先将发生变更的复用行统一改写为临时唯一键，待全部避让后再落正式 key。
		for i := range item.PriceTiers {
			prev := matchedExisting[i]
			if prev == nil {
				continue
			}
			if strings.TrimSpace(prev.SelectorKey) != strings.TrimSpace(item.PriceTiers[i].SelectorKey) {
				tmpKey := "__swap_tmp__:" + prev.ID + ":" + uuid.NewString()
				if err := tx.Model(&channelsmodel.ChannelModelPriceTier{}).
					Where("id = ?", prev.ID).
					Update("selector_key", tmpKey).Error; err != nil {
					return err
				}
			}
		}
		// 收集本批已占用的新建 ID（以及数据库中已存在但软删的历史 ID），避免传入已软删旧 ID 时撞主键 23505。
		usedIDs := make(map[string]struct{}, len(keptIDs)+len(item.PriceTiers))
		for id := range keptIDs {
			usedIDs[id] = struct{}{}
		}
		candidateNewIDs := make([]string, 0)
		for i := range item.PriceTiers {
			if matchedExisting[i] != nil {
				continue
			}
			if id := strings.TrimSpace(item.PriceTiers[i].ID); id != "" {
				candidateNewIDs = append(candidateNewIDs, id)
			}
		}
		if len(candidateNewIDs) > 0 {
			var historicalIDs []string
			if err := tx.Unscoped().Model(&channelsmodel.ChannelModelPriceTier{}).
				Where("id IN ?", candidateNewIDs).
				Pluck("id", &historicalIDs).Error; err != nil {
				return err
			}
			for _, id := range historicalIDs {
				usedIDs[id] = struct{}{}
			}
		}
		// 第三步：原地更新复用价档（仅在实质内容变化时递增 PriceVersion）或插入新价档。
		for i := range item.PriceTiers {
			tier := &item.PriceTiers[i]
			tier.ChannelModelID = item.ID
			tier.SortOrder = i
			tier.UpdatedAt = now
			tierRow := toChannelModelPriceTierModel(*tier)
			tierRow.DeletedAt = gorm.DeletedAt{}
			if prev := matchedExisting[i]; prev != nil {
				tier.ID = prev.ID
				tier.CreatedAt = prev.CreatedAt
				baseVersion := prev.PriceVersion
				if baseVersion <= 0 {
					baseVersion = 1
				}
				if priceTierSubstantivelyEqual(*prev, tierRow) {
					tier.PriceVersion = baseVersion
				} else {
					tier.PriceVersion = baseVersion + 1
					tiersChanged = true
				}
				tierRow.ID = tier.ID
				tierRow.CreatedAt = tier.CreatedAt
				tierRow.PriceVersion = tier.PriceVersion
				if err := tx.Save(&tierRow).Error; err != nil {
					return err
				}
			} else {
				tiersChanged = true
				id := strings.TrimSpace(tier.ID)
				if id == "" {
					id = "cmpt-" + uuid.NewString()
				} else if _, occupied := usedIDs[id]; occupied {
					// 历史软删价档主键须保持不可变以供旧订单回溯，新建价档分配全新 ID。
					id = "cmpt-" + uuid.NewString()
				}
				usedIDs[id] = struct{}{}
				tier.ID = id
				if tier.PriceVersion <= 0 {
					tier.PriceVersion = 1
				}
				tier.CreatedAt = now
				tierRow.ID = tier.ID
				tierRow.PriceVersion = tier.PriceVersion
				tierRow.CreatedAt = tier.CreatedAt
				if err := tx.Create(&tierRow).Error; err != nil {
					return err
				}
			}
		}
		if isUpdate {
			baseModelVersion := existing.PriceVersion
			if baseModelVersion <= 0 {
				baseModelVersion = 1
			}
			modelPricingChanged := channelModelPricingChanged(existing, *item)
			if modelPricingChanged || tiersChanged {
				item.PriceVersion = baseModelVersion + 1
			} else {
				item.PriceVersion = baseModelVersion
			}
			tagsJSON := "[]"
			if len(item.Tags) > 0 {
				encodedTags, marshalErr := json.Marshal(item.Tags)
				if marshalErr != nil {
					return marshalErr
				}
				tagsJSON = string(encodedTags)
			}
			if err := tx.Model(&channelsmodel.ChannelModel{}).Where("id = ?", item.ID).Updates(map[string]any{
				"provider_model_key":      item.ProviderModelKey,
				"display_name":            item.DisplayName,
				"channel_label":           item.ChannelLabel,
				"description":             item.Description,
				"icon":                    item.Icon,
				"capability":              item.Capability,
				"protocol":                item.Protocol,
				"protocol_release":        item.ProtocolRelease,
				"enabled":                 item.Enabled,
				"price_configured":        item.PriceConfigured,
				"price_currency":          item.PriceCurrency,
				"billing_mode":            item.BillingMode,
				"price_version":           item.PriceVersion,
				"capability_version":      item.CapabilityVersion,
				"capability_config_json":  item.CapabilityConfigJSON,
				"catalog_model_key":       item.CatalogModelKey,
				"reference_video_billing": item.ReferenceVideoBilling,
				"sort_order":              item.SortOrder,
				"tags":                    tagsJSON,
				"updated_at":              now,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// channelModelPricingChanged 判断渠道模型自身的计费字段是否发生实质变更；
// 修改描述、排序、图标、标签、展示名称等非计费元信息绝不递增 channel_models.price_version。
func channelModelPricingChanged(existing channelsmodel.ChannelModel, next channelsdto.ChannelModel) bool {
	return existing.PriceConfigured != next.PriceConfigured ||
		strings.TrimSpace(existing.PriceCurrency) != strings.TrimSpace(next.PriceCurrency) ||
		strings.TrimSpace(existing.BillingMode) != strings.TrimSpace(next.BillingMode) ||
		existing.ReferenceVideoBilling != next.ReferenceVideoBilling
}

// priceTierSubstantiveSnapshot 捕获决定价档业务含义与计费语义的规范字段，
// 排除 ID、PriceVersion、SortOrder 与时间戳，用于判断价档是否发生实质变更。
type priceTierSubstantiveSnapshot struct {
	SelectorKey                                string                       `json:"selectorKey"`
	SelectorJSON                               string                       `json:"selectorJson"`
	Name                                       string                       `json:"name"`
	Resolution                                 string                       `json:"resolution"`
	VideoSeconds                               int                          `json:"videoSeconds"`
	ProviderModelKey                           string                       `json:"providerModelKey"`
	BillingMode                                string                       `json:"billingMode"`
	UnitPriceMicrocredits                      int64                        `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                        `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                        `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                        `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                        `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                        `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                        `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                         `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []pricevalue.TokenPriceRule  `json:"tokenPriceRules"`
	ImagePricing                               *pricevalue.ImagePricing     `json:"imagePricing"`
	CostPricing                                pricevalue.CreditCostPricing `json:"costPricing"`
	PriceConfigured                            bool                         `json:"priceConfigured"`
	Enabled                                    bool                         `json:"enabled"`
}

func canonicalPriceTierSnapshot(row channelsmodel.ChannelModelPriceTier) priceTierSubstantiveSnapshot {
	rules := row.TokenPriceRules
	if len(rules) == 0 {
		rules = nil
	}
	return priceTierSubstantiveSnapshot{
		SelectorKey:                         strings.TrimSpace(row.SelectorKey),
		SelectorJSON:                        canonicalJSONString(row.SelectorJSON),
		Name:                                strings.TrimSpace(row.Name),
		Resolution:                          strings.TrimSpace(row.Resolution),
		VideoSeconds:                        row.VideoSeconds,
		ProviderModelKey:                    strings.TrimSpace(row.ProviderModelKey),
		BillingMode:                         strings.TrimSpace(row.BillingMode),
		UnitPriceMicrocredits:               row.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:         row.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:        row.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:        row.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:    row.CacheWriteTokenPriceMicrocredits,
		ReferenceVideoUnitPriceMicrocredits: row.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: row.ReferenceVideoOutputTokenPriceMicrocredits,
		TokenPriceRulesEnabled:                     row.TokenPriceRulesEnabled,
		TokenPriceRules:                            rules,
		ImagePricing:                               row.ImagePricing,
		CostPricing:                                row.CostPricing,
		PriceConfigured:                            row.PriceConfigured,
		Enabled:                                    row.Enabled,
	}
}

func canonicalJSONString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "{}"
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return trimmed
	}
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return trimmed
	}
	return string(encoded)
}

func priceTierSubstantivelyEqual(prev, next channelsmodel.ChannelModelPriceTier) bool {
	left, errL := json.Marshal(canonicalPriceTierSnapshot(prev))
	right, errR := json.Marshal(canonicalPriceTierSnapshot(next))
	if errL != nil || errR != nil {
		return false
	}
	return bytes.Equal(left, right)
}
