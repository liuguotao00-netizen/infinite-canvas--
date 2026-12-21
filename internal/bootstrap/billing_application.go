package bootstrap

import (
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	usersapp "mfncanvas/internal/modules/users/application"
)

// channelPricingCatalog 把 channels 模块渠道模型/价档/能力投影为 billing 报价窄端口。
type channelPricingCatalog struct {
	store *gorm.DB
}

func (c channelPricingCatalog) LoadChannelPricing(tx *gorm.DB, channelID, modelKey string) (*billingdto.ChannelPricing, error) {
	db := tx
	if db == nil {
		db = c.store
	}
	return channelssvc.LoadChannelModelPricingSnapshot(db, channelID, modelKey)
}

func newPricingService(store *gorm.DB, usersApp usersapp.Service) billingsvc.Pricing {
	return billingsvc.NewPricing(store, billingsvc.PricingDeps{
		Catalog: channelPricingCatalog{store: store},
		Users:   bootstrapUserPricing{store: store, users: usersApp},
		Tokens: billingsvc.TokenUsageParserFunc(func(body []byte, capability string) billingdto.TokenUsage {
			parsed := logssvc.ParseTokenUsageFromResponse(body, capability)
			return billingdto.TokenUsage{
				InputTokens: parsed.InputTokens, OutputTokens: parsed.OutputTokens,
				CachedTokens: parsed.CachedTokens, CacheWriteTokens: parsed.CacheWriteTokens,
				Available: parsed.Available,
			}
		}),
	})
}

func newMembershipService(store *gorm.DB, settingsApp settingsapp.Service, usersApp usersapp.Service) billingsvc.MembershipService {
	return billingsvc.NewMembershipService(store, billingsvc.MembershipDeps{
		Settings: salesSettingsAdapter{app: settingsApp},
		Users:    accountDirectoryAdapter{store: store, users: usersApp},
		Payment:  membershipPaymentAdapter{store: store},
	})
}

func newTopupService(store *gorm.DB, settingsApp settingsapp.Service) billingsvc.TopupService {
	return billingsvc.NewTopupService(store, billingsvc.TopupDeps{
		Settings: salesSettingsAdapter{app: settingsApp},
		Sales:    productSalesAdapter{store: store},
	})
}

// modelPriceQuoteAdapter 把计费定价适配为渠道模块的窄 DTO 端口（仅做字段转换与错误映射）。
func modelPriceQuoteAdapter(pricing billingsvc.Pricing) func(store *gorm.DB, req channelsapp.ModelPriceQuoteRequest) (*channelsapp.ModelPriceQuoteResult, error) {
	return func(store *gorm.DB, req channelsapp.ModelPriceQuoteRequest) (*channelsapp.ModelPriceQuoteResult, error) {
		quoted, err := pricing.QuoteInTx(store, billingsvc.QuoteRequest{
			UserID: req.UserID, ModelKey: req.ModelKey, ChannelID: req.ChannelID, PriceTierID: req.PriceTierID,
			Quantity: req.Quantity, Context: req.Context, ImageInputs: req.ImageInputs, ImageOutputs: req.ImageOutputs,
			ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
		})
		if err != nil {
			if billingsvc.IsBillingPriceError(err) {
				return nil, channelsapp.ErrModelPriceNotConfigured
			}
			return nil, err
		}
		if quoted == nil {
			return &channelsapp.ModelPriceQuoteResult{}, nil
		}
		return &channelsapp.ModelPriceQuoteResult{
			BillingMode: quoted.BillingMode, Quantity: quoted.Quantity, AmountMicrocredits: quoted.AmountMicrocredits,
			ImageInputImages: quoted.ImageInputImages, ImageMaxOutputImages: quoted.ImageMaxOutputImages,
			VideoFormulaTokens: quoted.VideoFormulaTokens, ReservedHoldMicrocredits: quoted.ReservedHoldMicrocredits,
		}, nil
	}
}
