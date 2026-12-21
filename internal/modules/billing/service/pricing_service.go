package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// 会话/任务报价依赖的窄端口，具体实现由 main 启动装配绑定到 channels/users/logs 的公开能力。
type ChannelPricingCatalog interface {
	LoadChannelPricing(tx *gorm.DB, channelID, modelKey string) (*billingdto.ChannelPricing, error)
}

type UserPricingDirectory interface {
	EffectiveGroupCode(tx *gorm.DB, userID string, at time.Time) (code string, endsAt string, err error)
	UserGroup(tx *gorm.DB, code string) (*billingdto.UserGroupPricing, error)
}

type TokenUsageParser interface {
	ParseTokenUsage(body []byte, capability string) billingdto.TokenUsage
}

// TokenUsageParserFunc 让 main 直接绑定 logs 解析函数。
type TokenUsageParserFunc func(body []byte, capability string) billingdto.TokenUsage

func (f TokenUsageParserFunc) ParseTokenUsage(body []byte, capability string) billingdto.TokenUsage {
	return f(body, capability)
}

// PricingDeps 是 Pricing 的显式依赖集合。
type PricingDeps struct {
	Catalog ChannelPricingCatalog
	Users   UserPricingDirectory
	Tokens  TokenUsageParser
	Now     func() time.Time
}

// Pricing 负责模型报价、预授权订单与 Token 用量固化；所有持久化复用 billing repository。
type Pricing struct {
	store *gorm.DB
	deps  PricingDeps
}

func NewPricing(store *gorm.DB, deps PricingDeps) Pricing {
	return Pricing{store: store, deps: deps}
}

// QuoteInTx 在显式事务内完成渠道目录、用户组与信用策略读取及报价，保证任务创建看到同一事务快照。
func (svc Pricing) QuoteInTx(tx *gorm.DB, req QuoteRequest) (*QuotedPrice, error) {
	if tx == nil {
		tx = svc.store
	}
	return svc.quote(tx, req)
}

func (svc Pricing) now() time.Time {
	if svc.deps.Now != nil {
		return svc.deps.Now()
	}
	return time.Now()
}

// ReserveBillingRequest 对齐旧 ReserveBillingForModel 参数；priceTierID 为 admission 钉住的价档。
type ReserveBillingRequest struct {
	UserID                string
	IdempotencyKey        string
	ModelKey              string
	Capability            string
	ChannelID             string
	Quantity              int64
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	TaskID                string
	Scene                 string
	PriceTierID           string
}

// QuoteModelPrice 按通道价档 + 用户组倍率/汇率报价；字段口径与旧实现保持一致。
func (svc Pricing) QuoteModelPrice(req QuoteRequest) (*QuotedPrice, error) {
	return svc.quote(svc.store, req)
}

func (svc Pricing) quote(db *gorm.DB, req QuoteRequest) (*QuotedPrice, error) {
	if db == nil {
		db = svc.store
	}
	modelKey := strings.TrimSpace(req.ModelKey)
	if modelKey == "" {
		return nil, ErrModelPriceNotConfigured
	}
	preferredChannelID := strings.TrimSpace(req.ChannelID)
	if preferredChannelID == "" {
		return nil, ErrModelPriceNotConfigured
	}
	if svc.deps.Catalog == nil {
		return nil, ErrPricingCatalogUnavailable
	}
	source, err := svc.deps.Catalog.LoadChannelPricing(db, preferredChannelID, modelKey)
	if err != nil {
		return nil, err
	}
	if source == nil || len(source.Tiers) == 0 {
		return nil, ErrModelPriceNotConfigured
	}
	hasConfigured := false
	for _, t := range source.Tiers {
		if t.Enabled && t.PriceConfigured {
			hasConfigured = true
			break
		}
	}
	if !hasConfigured {
		return nil, ErrModelPriceNotConfigured
	}
	tierID := strings.TrimSpace(req.PriceTierID)
	if tierID == "" {
		return nil, ErrModelPriceNotConfigured
	}
	var tier *billingdto.ModelPriceTier
	for i := range source.Tiers {
		if source.Tiers[i].ID == tierID && source.Tiers[i].Enabled && source.Tiers[i].PriceConfigured {
			converted := channelTierToModelTier(source.Tiers[i])
			tier = &converted
			break
		}
	}
	if tier == nil {
		return nil, ErrModelPriceNotConfigured
	}
	billingMode := strings.TrimSpace(tier.BillingMode)
	if billingMode == "" {
		billingMode = strings.TrimSpace(source.BillingMode)
	}
	pricedTier := tier
	if referenceVideoBilled(source.ReferenceVideoBilling, billingMode, req.ReferenceVideoCount) {
		pricedTier = applyReferenceVideoModelTierPrices(tier, billingMode)
	}
	pricing, err := svc.loadGroupPricing(db, req.UserID, source.PriceCurrency, modelKey)
	if err != nil {
		return nil, err
	}
	policy, err := loadCreditPolicy(db)
	if err != nil {
		return nil, err
	}
	policyBPS := policy.DefaultMultiplierBPS
	if v := policy.ModelMultiplierBPS[modelKey]; v > 0 {
		policyBPS = v
	}
	unit, err := pricing.ConvertPrice(pricedTier.UnitPriceMicrocredits)
	if err != nil {
		return nil, err
	}
	multiplier := CombineMultiplierBPS(policyBPS, pricing.MultiplierBPS, 10_000)

	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}
	if billingMode == billingdto.BillingModePerSecond && referenceVideoBilled(source.ReferenceVideoBilling, billingMode, req.ReferenceVideoCount) && req.ReferenceVideoSeconds > 0 {
		if req.ReferenceVideoSeconds > math.MaxInt64-qty {
			return nil, errors.New("计费参数无效")
		}
		qty += req.ReferenceVideoSeconds
	}
	capability := strings.TrimSpace(source.Capability)
	channelID := strings.TrimSpace(source.ChannelID)
	if channelID == "" {
		channelID = preferredChannelID
	}
	var amount int64
	var imagePricing *pricevalue.ImagePricing
	var videoFormulaTokens int64
	var imageInputs, imageMaxOutputs int64
	at := svc.now()
	switch billingMode {
	case billingdto.BillingModeImageUsage:
		ip := tier.ImagePricing
		if ip == nil {
			return nil, ErrModelPriceNotConfigured
		}
		mappedPure, mapErr := billingrules.MapPrices(ToBillingImagePricing(ip), pricing.ConvertPrice)
		if mapErr != nil {
			return nil, mapErr
		}
		mapped := FromBillingImagePricing(mappedPure)
		imagePricing = mapped
		inputs := req.ImageInputs
		if inputs < 0 {
			inputs = 0
		}
		outputs := req.ImageOutputs
		if outputs <= 0 {
			outputs = qty
		}
		if maxOut := source.ImageMaxOutputs; maxOut > 0 && outputs > maxOut {
			outputs = maxOut
		}
		amount, err = billingrules.Reserve(mappedPure, inputs, outputs, multiplier)
		if err != nil {
			return nil, err
		}
		imageInputs, imageMaxOutputs = inputs, outputs
		qty = outputs
	case billingdto.BillingModeToken:
		basePrices, convErr := ConvertTierTokenPrices(pricing, TierBaseTokenPrices(pricedTier, unit))
		if convErr != nil {
			return nil, convErr
		}
		if basePrices.Output <= 0 && basePrices.Input <= 0 {
			return nil, ErrModelPriceNotConfigured
		}
		tokenRules, ruleErr := TokenPriceRuleSnapshot(pricing, capability, pricedTier, at)
		if ruleErr != nil {
			return nil, ruleErr
		}
		holdPrices := basePrices
		estimateInput := int64(0)
		if req.Context != nil {
			if v := strings.TrimSpace(req.Context["estimatedInputTokens"]); v != "" {
				if n, parseErr := strconv.ParseInt(v, 10, 64); parseErr == nil && n >= 0 {
					estimateInput = n
				}
			}
		}
		if rule, ok := billingdto.MatchBillingTokenPriceRule(tokenRules, estimateInput); ok {
			holdPrices = TierCreditPrices{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}
		}
		outputEst := qty
		if outputEst <= 0 {
			outputEst = 1
		}
		if capability == "video" {
			videoFormulaTokens = outputEst
		}
		amount, err = TokenEstimateAmount(capability, holdPrices, estimateInput, outputEst, multiplier)
		if err != nil {
			return nil, err
		}
		chargeLimit := amount
		reserved := amount
		if capability == "video" {
			hold, holdErr := ApplyVideoTokenHoldBuffer(amount)
			if holdErr != nil {
				return nil, holdErr
			}
			reserved = hold
		}
		tokenRulesJSON, encErr := billingdto.EncodeBillingTokenPriceRules(tokenRules)
		if encErr != nil {
			return nil, encErr
		}
		return &QuotedPrice{
			ModelKey: modelKey, BillingMode: billingMode, PriceCurrency: source.PriceCurrency,
			UnitPriceMicrocredits: unit, MultiplierBPS: multiplier, Quantity: outputEst,
			AmountMicrocredits: chargeLimit, ReservedHoldMicrocredits: reserved,
			ChargeLimitMicrocredits: chargeLimit, Credits: billingdto.MicroToCredits(chargeLimit),
			Capability: capability, TierID: tier.ID, ChannelID: channelID, PriceVersion: source.PriceVersion, GroupCode: pricing.GroupCode,
			ImagePricing: imagePricing, CostPricing: pricedTier.CostPricing, CostBillingMode: billingMode,
			InputTokenPriceMicrocredits: basePrices.Input, OutputTokenPriceMicrocredits: basePrices.Output,
			CachedTokenPriceMicrocredits: basePrices.Cached, CacheWriteTokenPriceMicrocredits: basePrices.CacheWrite,
			TokenPriceRulesJSON: tokenRulesJSON, VideoFormulaTokens: videoFormulaTokens,
			PriceSelectorJSON: ModelPriceTierSelectorKey(*tier), CurrencyRateMicrocredits: pricing.RateMicrocredits,
		}, nil
	default:
		amount, err = billingrules.CreditAmount(unit, qty, multiplier)
	}
	if err != nil {
		return nil, err
	}
	reserved := amount
	chargeLimit := amount
	return &QuotedPrice{
		ModelKey: modelKey, BillingMode: billingMode, PriceCurrency: source.PriceCurrency,
		UnitPriceMicrocredits: unit, MultiplierBPS: multiplier, Quantity: qty,
		AmountMicrocredits: chargeLimit, ReservedHoldMicrocredits: reserved, ChargeLimitMicrocredits: chargeLimit,
		Credits: billingdto.MicroToCredits(chargeLimit), Capability: capability,
		TierID: tier.ID, ChannelID: channelID, PriceVersion: source.PriceVersion, GroupCode: pricing.GroupCode,
		ImagePricing: imagePricing, CostPricing: pricedTier.CostPricing, CostBillingMode: billingMode,
		ImageInputImages: imageInputs, ImageMaxOutputImages: imageMaxOutputs, VideoFormulaTokens: videoFormulaTokens,
		PriceSelectorJSON: ModelPriceTierSelectorKey(*tier), CurrencyRateMicrocredits: pricing.RateMicrocredits,
	}, nil
}

// ReserveBillingForModel 按报价预授权并落 billing_order；幂等键、配额与账本由 repository 事务保证。
func (svc Pricing) ReserveBillingForModel(req ReserveBillingRequest) (*billingdto.BillingOrder, error) {
	return svc.reserveBillingForModel(svc.store, req)
}

// ReserveBillingForModelInTx 在调用方事务内完成报价、预授权、账本与账单创建，保证看到同一事务快照。
func (svc Pricing) ReserveBillingForModelInTx(tx *gorm.DB, req ReserveBillingRequest) (*billingdto.BillingOrder, error) {
	if tx == nil {
		tx = svc.store
	}
	return svc.reserveBillingForModel(tx, req)
}

func (svc Pricing) reserveBillingForModel(db *gorm.DB, req ReserveBillingRequest) (*billingdto.BillingOrder, error) {
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	quote, err := svc.quote(db, QuoteRequest{
		UserID: req.UserID, ModelKey: req.ModelKey, ChannelID: req.ChannelID, PriceTierID: strings.TrimSpace(req.PriceTierID), Quantity: req.Quantity,
		Context: req.Context, ImageInputs: req.ImageInputs, ImageOutputs: req.ImageOutputs,
		ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
	})
	if err != nil {
		return nil, err
	}
	pool := ResolveConsumePool(req.Capability)
	if strings.TrimSpace(req.Capability) == "" {
		pool = ResolveConsumePool(quote.Capability)
	}
	var imagePricingJSON string
	if quote.ImagePricing != nil {
		raw, _ := json.Marshal(quote.ImagePricing)
		imagePricingJSON = string(raw)
	}
	billingAccountID := billingdto.PersonalAccountID(req.UserID)
	membershipID := ""
	if req.Context != nil {
		membershipID = strings.TrimSpace(req.Context["teamMembershipId"])
		if membershipID != "" {
			billingAccountID = "team_member:" + membershipID
		}
	}
	reserved := quote.ReservedHoldMicrocredits
	if reserved <= 0 {
		reserved = quote.AmountMicrocredits
	}
	chargeLimit := quote.ChargeLimitMicrocredits
	if chargeLimit <= 0 {
		chargeLimit = quote.AmountMicrocredits
	}
	order := &billingdto.BillingOrder{
		UserID: req.UserID, IdempotencyKey: idempotencyKey, RequestHash: BillingRequestHash(req), ModelKey: quote.ModelKey,
		ChannelID: quote.ChannelID, TierID: quote.TierID, PriceVersion: quote.PriceVersion, GroupCode: quote.GroupCode,
		Capability: quote.Capability, Pool: string(pool), BillingMode: quote.BillingMode, PriceCurrency: quote.PriceCurrency,
		UnitPriceMicrocredits: quote.UnitPriceMicrocredits, MultiplierBasisPoints: quote.MultiplierBPS, Quantity: quote.Quantity,
		ReservedAmountMicrocredits: reserved, AmountMicrocredits: chargeLimit,
		Status: billingdto.BillingStatusReserved, BillingAccountID: billingAccountID, MembershipID: membershipID,
		TaskID: strings.TrimSpace(req.TaskID), Scene: strings.TrimSpace(req.Scene),
		PriceSelectorJSON: quote.PriceSelectorJSON, CurrencyRateMicrocredits: quote.CurrencyRateMicrocredits,
		ChargeLimitSet: true, ChargeLimitMicrocredits: chargeLimit,
		InputTokenPriceMicrocredits: quote.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: quote.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits: quote.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: quote.CacheWriteTokenPriceMicrocredits,
		TokenPriceRulesJSON: quote.TokenPriceRulesJSON, VideoFormulaTokens: quote.VideoFormulaTokens,
		ImageInputImages: quote.ImageInputImages, ImageMaxOutputImages: quote.ImageMaxOutputImages,
		ImagePricingJSON: imagePricingJSON,
		BillingCostSnapshot: billingdto.BillingCostSnapshot{
			CostPricing: quote.CostPricing, CostBillingMode: quote.CostBillingMode, CostQuantity: quote.Quantity,
		},
	}
	return billingrepository.NewStore(db).ReserveBillingOrder(order)
}

// BillingRequestHash 生成预授权请求指纹：同幂等键重复请求必须指纹一致，否则返回 409 冲突。
func BillingRequestHash(req ReserveBillingRequest) string {
	fingerprint := struct {
		ModelKey              string            `json:"modelKey"`
		Capability            string            `json:"capability"`
		ChannelID             string            `json:"channelId"`
		PriceTierID           string            `json:"priceTierId"`
		Quantity              int64             `json:"quantity"`
		Context               map[string]string `json:"context,omitempty"`
		ImageInputs           int64             `json:"imageInputs"`
		ImageOutputs          int64             `json:"imageOutputs"`
		ReferenceVideoCount   int64             `json:"referenceVideoCount"`
		ReferenceVideoSeconds int64             `json:"referenceVideoSeconds"`
		Scene                 string            `json:"scene"`
	}{
		ModelKey: strings.TrimSpace(req.ModelKey), Capability: strings.TrimSpace(req.Capability),
		ChannelID: strings.TrimSpace(req.ChannelID), PriceTierID: strings.TrimSpace(req.PriceTierID),
		Quantity: req.Quantity, Context: req.Context, ImageInputs: req.ImageInputs, ImageOutputs: req.ImageOutputs,
		ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
		Scene: strings.TrimSpace(req.Scene),
	}
	raw, _ := json.Marshal(fingerprint)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// RecordBillingTokenUsage 从上游响应解析 Token 用量并固化到订单；解析器由 logs 模块适配注入。
func (svc Pricing) RecordBillingTokenUsage(orderID string, responseBody []byte) error {
	return svc.RecordBillingTokenUsageInTx(svc.store, orderID, responseBody)
}

// RecordBillingTokenUsageInTx 在显式事务内解析并固化 Token 用量。
func (svc Pricing) RecordBillingTokenUsageInTx(tx *gorm.DB, orderID string, responseBody []byte) error {
	if tx == nil {
		tx = svc.store
	}
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return errors.New("账单 ID 不能为空")
	}
	order, err := billingrepository.NewStore(tx).GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if order == nil || order.BillingMode != billingdto.BillingModeToken {
		return nil
	}
	parsed, err := svc.ParseTokenUsage(responseBody, order.Capability)
	if err != nil {
		return err
	}
	return billingrepository.NewStore(tx).RecordBillingTokenUsage(orderID, billingrepository.BillingTokenUsageRecord{
		InputTokens: parsed.InputTokens, OutputTokens: parsed.OutputTokens,
		CachedTokens: parsed.CachedTokens, CacheWriteTokens: parsed.CacheWriteTokens,
		Available: parsed.Available, Source: billingrules.UsageSourceProvider,
	})
}

// ParseTokenUsage 用注入的解析器解析上游 Token 用量；解析器缺失或响应为空返回显式错误。
func (svc Pricing) ParseTokenUsage(responseBody []byte, capability string) (billingdto.TokenUsage, error) {
	if len(responseBody) == 0 {
		return billingdto.TokenUsage{}, errors.New("缺少上游响应，无法记录 Token 用量")
	}
	if svc.deps.Tokens == nil {
		return billingdto.TokenUsage{}, errors.New("Token 用量解析器未配置")
	}
	parsed := svc.deps.Tokens.ParseTokenUsage(responseBody, capability)
	if !parsed.Available {
		return parsed, errors.New("上游响应缺少 Token 用量")
	}
	return parsed, nil
}

// MarkBillingUncertain 把账单置为待人工核对（空备注使用默认文案），迁移走唯一 CAS 入口。
func MarkBillingUncertain(store *gorm.DB, orderID, errorText string) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	errorText = strings.TrimSpace(errorText)
	if errorText == "" {
		errorText = "结算待核对"
	}
	return billingrepository.NewStore(store).MarkBillingUncertainAtomic(orderID, errorText)
}

type userGroupModelOverride struct {
	ModelKey                 string `json:"modelKey"`
	RatioBasisPoints         int64  `json:"ratioBasisPoints"`
	PointsPerUSDMicrocredits int64  `json:"pointsPerUsdMicrocredits"`
	PointsPerCNYMicrocredits int64  `json:"pointsPerCnyMicrocredits"`
}

// GroupPricing 对外暴露有效用户组的汇率与倍率，供渠道目录/逻辑模型报价复用同一计费规则。
func (svc Pricing) GroupPricing(userID, currency, modelKey string) (GroupPricing, error) {
	return svc.loadGroupPricing(svc.store, userID, currency, modelKey)
}

// loadGroupPricing 计算有效用户组的汇率与倍率，规则与旧层保持逐字段一致。
func (svc Pricing) loadGroupPricing(db *gorm.DB, userID, currency, modelKey string) (GroupPricing, error) {
	if db == nil {
		db = svc.store
	}
	normalized, err := NormalizePriceCurrency(currency)
	if err != nil {
		return GroupPricing{}, err
	}
	code := "default"
	if userID != "" {
		if svc.deps.Users == nil {
			return GroupPricing{}, ErrPricingUsersUnavailable
		}
		effective, _, lookupErr := svc.deps.Users.EffectiveGroupCode(db, userID, svc.now())
		if lookupErr != nil {
			return GroupPricing{}, lookupErr
		}
		if strings.TrimSpace(effective) != "" {
			code = strings.TrimSpace(effective)
		}
	}
	group := &billingdto.UserGroupPricing{Code: "default", RatioBasisPoints: 10000,
		PointsPerUSDMicrocredits: 7 * billingdto.CreditScale, PointsPerCNYMicrocredits: billingdto.CreditScale}
	if svc.deps.Users != nil {
		loaded, lookupErr := svc.deps.Users.UserGroup(db, code)
		if lookupErr != nil {
			return GroupPricing{}, lookupErr
		}
		if loaded != nil {
			group = loaded
		}
	} else if userID != "" {
		return GroupPricing{}, ErrPricingUsersUnavailable
	}
	result := GroupPricing{GroupCode: group.Code, Currency: normalized, MultiplierBPS: group.RatioBasisPoints}
	if result.GroupCode == "" {
		result.GroupCode = code
	}
	if result.MultiplierBPS <= 0 {
		result.MultiplierBPS = 10000
	}
	var override *userGroupModelOverride
	if strings.TrimSpace(group.ModelOverridesJSON) != "" {
		var overrides []userGroupModelOverride
		if json.Unmarshal([]byte(group.ModelOverridesJSON), &overrides) == nil {
			for i := range overrides {
				if strings.TrimSpace(overrides[i].ModelKey) == strings.TrimSpace(modelKey) {
					override = &overrides[i]
					break
				}
			}
		}
	}
	if override != nil && override.RatioBasisPoints > 0 {
		result.MultiplierBPS = CombineMultiplierBPS(group.RatioBasisPoints, override.RatioBasisPoints)
	}
	switch normalized {
	case billingdto.PriceCurrencyCredits:
		result.RateMicrocredits = billingdto.CreditScale
	case billingdto.PriceCurrencyUSD:
		result.RateMicrocredits = group.PointsPerUSDMicrocredits
		if override != nil && override.PointsPerUSDMicrocredits > 0 {
			result.RateMicrocredits = override.PointsPerUSDMicrocredits
		}
	case billingdto.PriceCurrencyCNY:
		result.RateMicrocredits = group.PointsPerCNYMicrocredits
		if override != nil && override.PointsPerCNYMicrocredits > 0 {
			result.RateMicrocredits = override.PointsPerCNYMicrocredits
		}
	}
	if result.RateMicrocredits <= 0 {
		return GroupPricing{}, ErrGroupFXNotConfigured
	}
	return result, nil
}

func channelTierToModelTier(tier billingdto.ChannelPriceTier) billingdto.ModelPriceTier {
	return billingdto.ModelPriceTier{
		ID: tier.ID, Name: tier.Name, SelectorKey: tier.SelectorKey,
		Selector:              tier.Selector,
		BillingMode:           tier.BillingMode,
		UnitPriceMicrocredits: tier.UnitPriceMicrocredits, InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:           tier.CacheWriteTokenPriceMicrocredits,
		ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
		TokenPriceRulesEnabled:                     tier.TokenPriceRulesEnabled, TokenPriceRules: tier.TokenPriceRules,
		ImagePricing: tier.ImagePricing, CostPricing: tier.CostPricing,
		PriceConfigured: tier.PriceConfigured, Enabled: tier.Enabled, SortOrder: tier.SortOrder,
	}
}

// ReferenceVideoUsage 描述一次视频请求中的参考视频（用于报价/预授权校验）。
type ReferenceVideoUsage struct {
	Count             int64
	Seconds           int64
	AllDurationsKnown bool
}

func referenceVideoBilled(enabled bool, billingMode string, count int64) bool {
	if !enabled || count <= 0 {
		return false
	}
	switch billingMode {
	case billingdto.BillingModePerSecond, billingdto.BillingModeToken:
		return true
	default:
		return false
	}
}

func applyReferenceVideoModelTierPrices(tier *billingdto.ModelPriceTier, billingMode string) *billingdto.ModelPriceTier {
	if tier == nil {
		return tier
	}
	priced := *tier
	switch billingMode {
	case billingdto.BillingModePerSecond:
		priced.UnitPriceMicrocredits = tier.ReferenceVideoUnitPriceMicrocredits
		cost := priced.CostPricing
		cost.UnitPriceMicrocredits = tier.CostPricing.ReferenceVideoUnitPriceMicrocredits
		priced.CostPricing = cost
	case billingdto.BillingModeToken:
		priced.OutputTokenPriceMicrocredits = tier.ReferenceVideoOutputTokenPriceMicrocredits
		cost := priced.CostPricing
		cost.OutputTokenPriceMicrocredits = tier.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits
		priced.CostPricing = cost
	}
	return &priced
}
