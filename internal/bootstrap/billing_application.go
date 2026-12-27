package bootstrap

import (
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	usersapp "mfncanvas/internal/modules/users/application"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/taskreview"
)

// billingBindings 汇总 billing 模块公开函数需要的跨域回调（均以显式参数传入，不提供隐藏的 Operations 入口）。
type billingBindings struct {
	Store         *gorm.DB
	FailedTaskIDs func(*gorm.DB, bool) *gorm.DB
	Refund        func(*gorm.DB, string, string) error
	Settle        func(*gorm.DB, string, string) error
	LookupUserID  func(string) (string, bool, error)
	Querier       billingsvc.TaskExecutorQuerier
	TaskSnapshots billingsvc.TaskSnapshotReader
}

// billingTaskSnapshots 把 generation 所有者的有界只读任务投影接入 billing 核对端口。
type billingTaskSnapshots struct{}

func (billingTaskSnapshots) Get(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationsvc.GetBillingReviewSnapshot(tx, taskID)
}

func (billingTaskSnapshots) Lock(tx *gorm.DB, taskID string) (*taskreview.Snapshot, error) {
	return generationsvc.LockBillingReviewSnapshot(tx, taskID)
}

func (billingTaskSnapshots) Load(tx *gorm.DB, taskIDs []string) (map[string]taskreview.Snapshot, error) {
	return generationsvc.LoadBillingReviewSnapshots(tx, taskIDs)
}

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

// logicalModelPricingCatalog 把 channels 模块逻辑模型价格规则投影为 billing 统一价报价窄端口。
type logicalModelPricingCatalog struct {
	store *gorm.DB
}

func (c logicalModelPricingCatalog) LoadLogicalModelPricing(tx *gorm.DB, logicalModelID string) (*pricevalue.LogicalModelPricing, error) {
	db := tx
	if db == nil {
		db = c.store
	}
	return channelssvc.LoadLogicalModelPricingSnapshot(db, logicalModelID)
}

func newPricingService(store *gorm.DB, usersApp usersapp.Service) billingsvc.Pricing {
	return billingsvc.NewPricing(store, billingsvc.PricingDeps{
		Catalog:        channelPricingCatalog{store: store},
		LogicalCatalog: logicalModelPricingCatalog{store: store},
		Users:          bootstrapUserPricing{store: store, users: usersApp},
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
	})
}

// modelPriceQuoteAdapter 把计费定价适配为渠道模块的窄 DTO 端口（仅做字段转换与错误映射）。
func modelPriceQuoteAdapter(pricing billingsvc.Pricing) func(store *gorm.DB, req channelsapp.ModelPriceQuoteRequest) (*channelsapp.ModelPriceQuoteResult, error) {
	return func(store *gorm.DB, req channelsapp.ModelPriceQuoteRequest) (*channelsapp.ModelPriceQuoteResult, error) {
		quoted, err := pricing.QuoteInTx(store, billingsvc.QuoteRequest{
			UserID: req.UserID, ModelKey: req.ModelKey, ChannelID: req.ChannelID, PriceTierID: req.PriceTierID,
			LogicalModelID: req.LogicalModelID, PricePolicy: req.PricePolicy,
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
			BillingMode: quoted.BillingMode, Quantity: quoted.Quantity, BusinessQuantity: quoted.BusinessQuantity,
			AmountMicrocredits: quoted.AmountMicrocredits,
			ImageInputImages:   quoted.ImageInputImages, ImageMaxOutputImages: quoted.ImageMaxOutputImages,
			VideoFormulaTokens: quoted.VideoFormulaTokens, VideoReservedTokens: quoted.VideoReservedTokens,
			ReservedHoldMicrocredits: quoted.ReservedHoldMicrocredits, ReferenceVideoBilled: quoted.ReferenceVideoBilled,
			TierID: quoted.TierID, PriceVersion: quoted.PriceVersion, PricePolicy: quoted.PricePolicy,
		}, nil
	}
}
