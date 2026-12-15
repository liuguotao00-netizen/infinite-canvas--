package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

func ListChannelModelPriceTiers(channelModelID string) ([]model.ChannelModelPriceTier, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var tiers []model.ChannelModelPriceTier
	err = db.Where("channel_model_id = ?", strings.TrimSpace(channelModelID)).Order("sort_order ASC, id ASC").Find(&tiers).Error
	return tiers, err
}

func AttachChannelModelPriceTiers(item *model.ChannelModel) error {
	if item == nil || strings.TrimSpace(item.ID) == "" {
		return nil
	}
	tiers, err := ListChannelModelPriceTiers(item.ID)
	if err != nil {
		return err
	}
	for i := range tiers {
		model.HydrateChannelModelPriceTier(&tiers[i])
	}
	item.PriceTiers = tiers
	return nil
}

func SaveChannelModelWithPriceTiers(item *model.ChannelModel) error {
	db, err := DB()
	if err != nil {
		return err
	}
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

		var existing model.ChannelModel
		lookupErr := tx.Unscoped().Where("channel_id = ? AND model_key = ?", strings.TrimSpace(item.ChannelID), strings.TrimSpace(item.ModelKey)).First(&existing).Error
		if lookupErr == nil {
			item.ID = existing.ID
			item.CreatedAt = existing.CreatedAt
			item.PriceVersion = existing.PriceVersion + 1
			item.CapabilityConfigJSON = strings.TrimSpace(string(item.CapabilityConfig))
			if strings.EqualFold(strings.TrimSpace(item.Capability), "audio") {
				item.CapabilityConfigJSON = ""
				item.CapabilityVersion = 0
			} else {
				item.CapabilityVersion = existing.CapabilityVersion + 1
			}
			if err := tx.Unscoped().Model(&model.ChannelModel{}).Where("id = ?", item.ID).Updates(map[string]any{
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
				"tags":                    item.Tags,
				"updated_at":              now,
				"deleted_at":              nil,
			}).Error; err != nil {
				return err
			}
		} else if errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			if strings.TrimSpace(item.ID) == "" {
				item.ID = uuid.NewString()
			}
			item.CreatedAt = now
			item.PriceVersion = 1
			item.CapabilityConfigJSON = strings.TrimSpace(string(item.CapabilityConfig))
			if err := tx.Create(item).Error; err != nil {
				return err
			}
		} else {
			return lookupErr
		}

		// 价档保存会带着既有 id 整批重建；软删会占住主键，须物理删除以免 23505。
		if err := tx.Unscoped().Where("channel_model_id = ?", item.ID).Delete(&model.ChannelModelPriceTier{}).Error; err != nil {
			return err
		}
		for i := range item.PriceTiers {
			tier := &item.PriceTiers[i]
			if strings.TrimSpace(tier.ID) == "" {
				tier.ID = "cmpt-" + uuid.NewString()
			}
			tier.ChannelModelID = item.ID
			tier.SortOrder = i
			tier.CreatedAt = now
			tier.UpdatedAt = now
			if err := tx.Create(tier).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func firstNonEmptyRepo(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
