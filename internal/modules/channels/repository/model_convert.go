package repository

import (
	"database/sql"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
)

func toChannelModelDTO(row channelsmodel.ChannelModel) channelsdto.ChannelModel {
	return channelsdto.ChannelModel{
		ID:                    row.ID,
		ChannelID:             row.ChannelID,
		ModelKey:              row.ModelKey,
		ProviderModelKey:      row.ProviderModelKey,
		DisplayName:           row.DisplayName,
		ChannelLabel:          row.ChannelLabel,
		Tags:                  row.Tags,
		Description:           row.Description,
		SortOrder:             row.SortOrder,
		Icon:                  row.Icon,
		Capability:            row.Capability,
		Protocol:              row.Protocol,
		ProtocolRelease:       row.ProtocolRelease,
		Enabled:               row.Enabled,
		PriceConfigured:       row.PriceConfigured,
		PriceCurrency:         row.PriceCurrency,
		BillingMode:           row.BillingMode,
		PriceVersion:          row.PriceVersion,
		CapabilityVersion:     row.CapabilityVersion,
		CapabilityConfigJSON:  row.CapabilityConfigJSON,
		CapabilityConfig:      row.CapabilityConfig,
		CatalogModelKey:       row.CatalogModelKey,
		ReferenceVideoBilling: row.ReferenceVideoBilling,
		CreatedAt:             row.CreatedAt,
		UpdatedAt:             row.UpdatedAt,
	}
}

func toChannelModelModel(item channelsdto.ChannelModel) channelsmodel.ChannelModel {
	return channelsmodel.ChannelModel{
		ID:                    item.ID,
		ChannelID:             item.ChannelID,
		ModelKey:              item.ModelKey,
		ProviderModelKey:      item.ProviderModelKey,
		DisplayName:           item.DisplayName,
		ChannelLabel:          item.ChannelLabel,
		Tags:                  item.Tags,
		Description:           item.Description,
		SortOrder:             item.SortOrder,
		Icon:                  item.Icon,
		Capability:            item.Capability,
		Protocol:              item.Protocol,
		ProtocolRelease:       item.ProtocolRelease,
		Enabled:               item.Enabled,
		PriceConfigured:       item.PriceConfigured,
		PriceCurrency:         item.PriceCurrency,
		BillingMode:           item.BillingMode,
		PriceVersion:          item.PriceVersion,
		CapabilityVersion:     item.CapabilityVersion,
		CapabilityConfigJSON:  item.CapabilityConfigJSON,
		CapabilityConfig:      item.CapabilityConfig,
		CatalogModelKey:       item.CatalogModelKey,
		ReferenceVideoBilling: item.ReferenceVideoBilling,
		CreatedAt:             item.CreatedAt,
		UpdatedAt:             item.UpdatedAt,
	}
}

func toChannelModelDTOs(rows []channelsmodel.ChannelModel) []channelsdto.ChannelModel {
	items := make([]channelsdto.ChannelModel, len(rows))
	for i := range rows {
		items[i] = toChannelModelDTO(rows[i])
	}
	return items
}

func toChannelModelPriceTierDTO(row channelsmodel.ChannelModelPriceTier) channelsdto.ChannelModelPriceTier {
	return channelsdto.ChannelModelPriceTier{
		ImagePricing:                        row.ImagePricing,
		CostPricing:                         row.CostPricing,
		ID:                                  row.ID,
		ChannelModelID:                      row.ChannelModelID,
		SelectorKey:                         row.SelectorKey,
		SelectorJSON:                        row.SelectorJSON,
		Selector:                            row.Selector,
		Name:                                row.Name,
		Resolution:                          row.Resolution,
		VideoSeconds:                        row.VideoSeconds,
		ProviderModelKey:                    row.ProviderModelKey,
		BillingMode:                         row.BillingMode,
		UnitPriceMicrocredits:               row.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:         row.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:        row.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:        row.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:    row.CacheWriteTokenPriceMicrocredits,
		ReferenceVideoUnitPriceMicrocredits: row.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: row.ReferenceVideoOutputTokenPriceMicrocredits,
		TokenPriceRulesEnabled:                     row.TokenPriceRulesEnabled,
		TokenPriceRules:                            row.TokenPriceRules,
		PriceConfigured:                            row.PriceConfigured,
		Enabled:                                    row.Enabled,
		PriceVersion:                               row.PriceVersion,
		SortOrder:                                  row.SortOrder,
		CreatedAt:                                  row.CreatedAt,
		UpdatedAt:                                  row.UpdatedAt,
	}
}

func toChannelModelPriceTierModel(item channelsdto.ChannelModelPriceTier) channelsmodel.ChannelModelPriceTier {
	return channelsmodel.ChannelModelPriceTier{
		ImagePricing:                        item.ImagePricing,
		CostPricing:                         item.CostPricing,
		ID:                                  item.ID,
		ChannelModelID:                      item.ChannelModelID,
		SelectorKey:                         item.SelectorKey,
		SelectorJSON:                        item.SelectorJSON,
		Selector:                            item.Selector,
		Name:                                item.Name,
		Resolution:                          item.Resolution,
		VideoSeconds:                        item.VideoSeconds,
		ProviderModelKey:                    item.ProviderModelKey,
		BillingMode:                         item.BillingMode,
		UnitPriceMicrocredits:               item.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:         item.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:        item.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:        item.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:    item.CacheWriteTokenPriceMicrocredits,
		ReferenceVideoUnitPriceMicrocredits: item.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: item.ReferenceVideoOutputTokenPriceMicrocredits,
		TokenPriceRulesEnabled:                     item.TokenPriceRulesEnabled,
		TokenPriceRules:                            item.TokenPriceRules,
		PriceConfigured:                            item.PriceConfigured,
		Enabled:                                    item.Enabled,
		PriceVersion:                               item.PriceVersion,
		SortOrder:                                  item.SortOrder,
		CreatedAt:                                  item.CreatedAt,
		UpdatedAt:                                  item.UpdatedAt,
	}
}

func toChannelModelPriceTierDTOs(rows []channelsmodel.ChannelModelPriceTier) []channelsdto.ChannelModelPriceTier {
	items := make([]channelsdto.ChannelModelPriceTier, len(rows))
	for i := range rows {
		items[i] = toChannelModelPriceTierDTO(rows[i])
	}
	return items
}

func toModelCapabilityTemplateDTO(row channelsmodel.ModelCapabilityTemplate) channelsdto.ModelCapabilityTemplate {
	return channelsdto.ModelCapabilityTemplate{
		ID:                   row.ID,
		Name:                 row.Name,
		Capability:           row.Capability,
		CapabilityConfigJSON: row.CapabilityConfigJSON,
		CapabilityConfig:     row.CapabilityConfig,
		CreatedBy:            row.CreatedBy,
		CreatedAt:            row.CreatedAt,
		UpdatedAt:            row.UpdatedAt,
		DeletedAt:            sql.NullTime(row.DeletedAt),
	}
}

func toModelChannelDTO(row channelsmodel.ModelChannel) channelsdto.ModelChannel {
	keyMode := strings.TrimSpace(row.KeySelectionMode)
	if keyMode == "" {
		keyMode = channelsdto.KeySelectionModeRoundRobin
	}
	return channelsdto.ModelChannel{
		ID:                  row.ID,
		APIFormat:           row.APIFormat,
		Name:                row.Name,
		BaseURL:             row.BaseURL,
		KeySelectionMode:    keyMode,
		Models:              row.Models,
		InventoryModelCount: row.InventoryModelCount,
		EnabledModelCount:   row.EnabledModelCount,
		Timeout:             row.Timeout,
		Enabled:             row.Enabled,
		Remark:              row.Remark,
		UploadAPIKey:        row.UploadAPIKey,
		BridgeID:            row.BridgeID,
		ModelCapabilities:   row.ModelCapabilities,
		MediaTransport:      row.MediaTransport,
		MediaTransportJSON:  row.MediaTransportJSON,
		SortOrder:           row.SortOrder,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
		DeletedAt:           sql.NullTime(row.DeletedAt),
	}
}

func toModelChannelModel(item channelsdto.ModelChannel) channelsmodel.ModelChannel {
	keyMode := strings.TrimSpace(item.KeySelectionMode)
	if keyMode == "" {
		keyMode = channelsdto.KeySelectionModeRoundRobin
	}
	return channelsmodel.ModelChannel{
		ID:                  item.ID,
		APIFormat:           item.APIFormat,
		Name:                item.Name,
		BaseURL:             item.BaseURL,
		KeySelectionMode:    keyMode,
		Models:              item.Models,
		InventoryModelCount: item.InventoryModelCount,
		EnabledModelCount:   item.EnabledModelCount,
		Timeout:             item.Timeout,
		Enabled:             item.Enabled,
		Remark:              item.Remark,
		UploadAPIKey:        item.UploadAPIKey,
		BridgeID:            item.BridgeID,
		ModelCapabilities:   item.ModelCapabilities,
		MediaTransport:      item.MediaTransport,
		MediaTransportJSON:  item.MediaTransportJSON,
		SortOrder:           item.SortOrder,
		CreatedAt:           item.CreatedAt,
		UpdatedAt:           item.UpdatedAt,
		DeletedAt:           gorm.DeletedAt(item.DeletedAt),
	}
}

func toModelChannelDTOs(rows []channelsmodel.ModelChannel) []channelsdto.ModelChannel {
	items := make([]channelsdto.ModelChannel, len(rows))
	for i := range rows {
		items[i] = toModelChannelDTO(rows[i])
	}
	return items
}

func toLogicalModelDTOs(rows []channelsmodel.LogicalModel) []channelsdto.LogicalModel {
	items := make([]channelsdto.LogicalModel, len(rows))
	for i := range rows {
		items[i] = channelsdto.LogicalModel(rows[i])
	}
	return items
}
