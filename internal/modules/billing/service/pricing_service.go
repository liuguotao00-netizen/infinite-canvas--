package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// 会话/任务报价依赖的窄端口，具体实现由 main 启动装配绑定到 channels/users/logs 的公开能力。
type ChannelPricingCatalog interface {
	LoadChannelPricing(tx *gorm.DB, channelID, modelKey string) (*billingdto.ChannelPricing, error)
}

// LogicalModelPricingCatalog 读取启用中逻辑模型的统一价规则快照（由 bootstrap 绑定 channels 公开读取函数）。
type LogicalModelPricingCatalog interface {
	LoadLogicalModelPricing(tx *gorm.DB, logicalModelID string) (*pricevalue.LogicalModelPricing, error)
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
	Catalog        ChannelPricingCatalog
	LogicalCatalog LogicalModelPricingCatalog
	Users          UserPricingDirectory
	Tokens         TokenUsageParser
	Now            func() time.Time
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

func (svc Pricing) quoteTime(at time.Time) time.Time {
	if !at.IsZero() {
		return at
	}
	return svc.now()
}

// ReserveBillingRequest 对齐旧 ReserveBillingForModel 参数；priceTierID 为 admission 钉住的价档。
type ReserveBillingRequest struct {
	UserID                 string
	BillingAccountID       string
	IdempotencyKey         string
	ModelKey               string
	Capability             string
	ChannelID              string
	LogicalModelID         string
	PricePolicy            string
	Quantity               int64
	Context                map[string]string
	BusinessQuantity       int64
	ImageInputs            int64
	ImageOutputs           int64
	ReferenceVideoCount    int64
	ReferenceVideoSeconds  int64
	TaskID                 string
	AgentTurnID            string
	MaxCreditsMicrocredits int64
	Scene                  string
	PriceTierID            string
}

// QuoteModelPrice 按通道价档 + 用户组倍率/汇率报价；字段口径与旧实现保持一致。
func (svc Pricing) QuoteModelPrice(req QuoteRequest) (*QuotedPrice, error) {
	return svc.quote(svc.store, req)
}

func (svc Pricing) quote(db *gorm.DB, req QuoteRequest) (*QuotedPrice, error) {
	policy, err := NormalizePricePolicy(req.PricePolicy)
	if err != nil {
		return nil, err
	}
	if policy == "unified" {
		return svc.quoteUnified(db, req)
	}
	return svc.quoteChannel(db, req)
}

func (svc Pricing) quoteChannel(db *gorm.DB, req QuoteRequest) (*QuotedPrice, error) {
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
	capability := strings.TrimSpace(source.Capability)
	resolved, err := resolveQuotedCharge(req, capability, billingMode, source.ReferenceVideoBilling, billingMode, source.ReferenceVideoBilling, modelKey)
	if err != nil {
		return nil, err
	}
	refBilled := resolved.Charge.ReferenceVideoBilled
	pricedTier := tier
	if refBilled {
		// 运行期兜底拦截：开启了参考视频计费但对应带参考视频单价为 0 时拒绝报价，避免免费放行。
		if billingMode == billingdto.BillingModePerSecond && tier.UnitPriceMicrocredits > 0 && tier.ReferenceVideoUnitPriceMicrocredits <= 0 {
			return nil, ErrModelPriceNotConfigured
		}
		if billingMode == billingdto.BillingModeToken && tier.OutputTokenPriceMicrocredits > 0 && tier.ReferenceVideoOutputTokenPriceMicrocredits <= 0 {
			return nil, ErrModelPriceNotConfigured
		}
		pricedTier = applyReferenceVideoModelTierPrices(tier, billingMode)
	}
	at := svc.quoteTime(req.At)
	pricing, err := svc.loadGroupPricingAt(db, req.UserID, source.PriceCurrency, modelKey, at)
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

	charge := resolved.Charge
	if billingMode == billingdto.BillingModeImageUsage {
		capQuoteImageOutputs(&charge, source.ImageMaxOutputs)
	}
	costPricing := pricedTier.CostPricing
	if !resolved.CostReferenceVideoBilled {
		// 本次订单成本侧未启用参考视频计费时清零快照上的参考单价，防止结算/核对误计参考视频成本。
		costPricing.ReferenceVideoUnitPriceMicrocredits = 0
		costPricing.ReferenceVideoOutputTokenPriceMicrocredits = 0
	}
	// 普通渠道（channel）模式成本价为可选项：未开启成本价时成本记 0 不阻塞业务；
	// 若管理员显式开启了 costConfigured 但缺少必需单价，仍报错防止残缺成本污染账本。
	var costResult billingrules.CostResult
	if costPricing.Configured {
		costResolved := resolved
		costResolved.Charge = charge
		var costErr error
		costResult, costErr = buildQuotedCost(capability, billingMode, costPricing, costResolved)
		if costErr != nil {
			return nil, costErr
		}
	}
	qty := charge.Quantity
	channelID := strings.TrimSpace(source.ChannelID)
	if channelID == "" {
		channelID = preferredChannelID
	}
	var amount, reserved int64
	var imagePricing *pricevalue.ImagePricing
	videoFormulaTokens, videoReservedTokens := charge.VideoFormulaTokens, charge.VideoReservedTokens
	var imageInputs, imageMaxOutputs int64
	var baseInputPrice, baseOutputPrice, baseCachedPrice, baseCacheWritePrice int64
	var tokenRulesJSON string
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
		inputs := max(int64(0), charge.ImageInputs)
		outputs := charge.ImageOutputs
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
		reserved = amount
		imageInputs, imageMaxOutputs = inputs, outputs
		qty = outputs
	case billingdto.BillingModeToken:
		basePrices, convErr := ConvertTierTokenPrices(pricing, TierBaseTokenPrices(pricedTier, unit))
		if convErr != nil {
			return nil, convErr
		}
		if strings.EqualFold(capability, "video") {
			// 视频 Token 计费仅按输出 Token 计价：必须配置正数输出单价且具备有效公式 Token。
			if basePrices.Output <= 0 || videoFormulaTokens <= 0 || videoReservedTokens <= 0 {
				return nil, ErrModelPriceNotConfigured
			}
		} else if basePrices.Output <= 0 && basePrices.Input <= 0 {
			return nil, ErrModelPriceNotConfigured
		}
		tokenRules, ruleErr := TokenPriceRuleSnapshot(pricing, capability, pricedTier, at)
		if ruleErr != nil {
			return nil, ruleErr
		}
		holdPrices := basePrices
		estimateInput := resolved.EstimatedInputTokens
		if rule, ok := billingdto.MatchBillingTokenPriceRule(tokenRules, estimateInput); ok {
			holdPrices = TierCreditPrices{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}
		}
		if strings.EqualFold(capability, "video") {
			if holdPrices.Output <= 0 {
				return nil, ErrModelPriceNotConfigured
			}
			amount, err = TokenEstimateAmount(capability, holdPrices, 0, videoFormulaTokens, multiplier)
		} else {
			outputEst := charge.Quantity
			if outputEst <= 0 {
				outputEst = 1
			}
			amount, err = TokenEstimateAmount(capability, holdPrices, estimateInput, outputEst, multiplier)
		}
		if err != nil {
			return nil, err
		}
		reserved = amount
		if strings.EqualFold(capability, "video") {
			hold, holdErr := TokenEstimateAmount(capability, holdPrices, 0, videoReservedTokens, multiplier)
			if holdErr != nil {
				return nil, holdErr
			}
			reserved = hold
		}
		tokenRulesJSON, err = billingdto.EncodeBillingTokenPriceRules(tokenRules)
		if err != nil {
			return nil, err
		}
		baseInputPrice, baseOutputPrice, baseCachedPrice, baseCacheWritePrice = basePrices.Input, basePrices.Output, basePrices.Cached, basePrices.CacheWrite
	default:
		if billingMode == billingdto.BillingModeFixedRequest || billingMode == billingdto.BillingModePerSecond {
			if unit <= 0 {
				return nil, ErrModelPriceNotConfigured
			}
		}
		amount, err = billingrules.CreditAmount(unit, qty, multiplier)
		if err != nil {
			return nil, err
		}
		reserved = amount
	}
	if err != nil {
		return nil, err
	}
	if amount <= 0 || reserved <= 0 {
		return nil, ErrModelPriceNotConfigured
	}
	chargeLimit := amount
	return &QuotedPrice{
		ModelKey: modelKey, BillingMode: billingMode, PriceCurrency: source.PriceCurrency,
		UnitPriceMicrocredits: unit, MultiplierBPS: multiplier, Quantity: qty, BusinessQuantity: charge.BusinessQuantity,
		AmountMicrocredits: chargeLimit, ReservedHoldMicrocredits: reserved, ChargeLimitMicrocredits: chargeLimit,
		AuthorizedHoldLimitMicrocredits: max(reserved, chargeLimit),
		Credits:                         billingdto.MicroToCredits(chargeLimit), Capability: capability,
		TierID: tier.ID, ChannelID: channelID, PriceVersion: source.PriceVersion, GroupCode: pricing.GroupCode,
		ImagePricing: imagePricing, CostPricing: costPricing, CostBillingMode: billingMode,
		CostQuantity: costResult.Quantity, CostAmountMicrocredits: costResult.AmountMicrocredits,
		InputTokenPriceMicrocredits: baseInputPrice, OutputTokenPriceMicrocredits: baseOutputPrice,
		CachedTokenPriceMicrocredits: baseCachedPrice, CacheWriteTokenPriceMicrocredits: baseCacheWritePrice,
		TokenPriceRulesJSON: tokenRulesJSON,
		ImageInputImages:    imageInputs, ImageMaxOutputImages: imageMaxOutputs,
		VideoFormulaTokens: videoFormulaTokens, VideoReservedTokens: videoReservedTokens,
		ReferenceVideoBilled: refBilled, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
		PriceSelectorJSON: ModelPriceTierSelectorKey(*tier), CurrencyRateMicrocredits: pricing.RateMicrocredits,
		PricePolicy: "channel",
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
		BusinessQuantity: req.BusinessQuantity, LogicalModelID: strings.TrimSpace(req.LogicalModelID), PricePolicy: req.PricePolicy,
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
	// 扣款账户必须来自显式字段 BillingAccountID，严禁从客户端可影响的 req.Context 读取 teamMembershipId。
	billingAccountID := strings.TrimSpace(req.BillingAccountID)
	if billingAccountID == "" {
		billingAccountID = billingdto.PersonalAccountID(req.UserID)
	}
	membershipID := ""
	if id, ok := strings.CutPrefix(billingAccountID, "team_member:"); ok {
		membershipID = strings.TrimSpace(id)
	}
	reserved := quote.ReservedHoldMicrocredits
	if reserved <= 0 {
		reserved = quote.AmountMicrocredits
	}
	chargeLimit := quote.ChargeLimitMicrocredits
	if chargeLimit <= 0 {
		chargeLimit = quote.AmountMicrocredits
	}
	holdLimit := quote.AuthorizedHoldLimitMicrocredits
	if holdLimit <= 0 {
		holdLimit = max(reserved, chargeLimit)
	}
	if holdLimit > 0 && reserved > holdLimit {
		return nil, kernel.NewBusinessError(kernel.ReasonConflict, "授权冻结上限不足以覆盖实际预占")
	}
	agentTurnID := strings.TrimSpace(req.AgentTurnID)
	var agentTurnUsed int64
	if req.MaxCreditsMicrocredits > 0 {
		if agentTurnID != "" {
			used, usageErr := billingrepository.NewStore(db).SumAgentTurnHeldMicrocredits(req.UserID, agentTurnID)
			if usageErr != nil {
				return nil, usageErr
			}
			agentTurnUsed = used
		}
		remaining := req.MaxCreditsMicrocredits - agentTurnUsed
		if remaining <= 0 || reserved > remaining || chargeLimit > remaining {
			return nil, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮 Agent 积分预算不足")
		}
	}
	// 全量 Token 按量计费（文本与视频）统一采用「估算预占 + 终态多退少补」：
	//   - 若传入了显式正数预算上限 MaxCreditsMicrocredits（无论 AgentTurnID 是否为空），消费上限严格不突破剩余预算；
	//   - 否则不把估算预占金额设为实扣硬上限，终态按上游实际 Token 用量多退少补结算。
	// 非 Token 计费（fixed_request / per_second / image_usage）以报价金额作为消费上限（且已在上方确保 <= remaining）。
	chargeLimitSet := true
	orderChargeLimit := chargeLimit
	if quote.BillingMode == billingdto.BillingModeToken {
		if req.MaxCreditsMicrocredits > 0 {
			orderChargeLimit = req.MaxCreditsMicrocredits - agentTurnUsed
		} else {
			chargeLimitSet = false
			orderChargeLimit = 0
		}
	}
	order := &billingdto.BillingOrder{
		UserID: req.UserID, IdempotencyKey: idempotencyKey, RequestHash: BillingRequestHash(req), ModelKey: quote.ModelKey,
		ChannelID: quote.ChannelID, TierID: quote.TierID, PriceVersion: quote.PriceVersion, GroupCode: quote.GroupCode,
		Capability: quote.Capability, Pool: string(pool), PricePolicy: quote.PricePolicy, BillingMode: quote.BillingMode, PriceCurrency: quote.PriceCurrency,
		UnitPriceMicrocredits: quote.UnitPriceMicrocredits, MultiplierBasisPoints: quote.MultiplierBPS, Quantity: quote.Quantity,
		BusinessQuantity: quote.BusinessQuantity, ReferenceVideoSeconds: quote.ReferenceVideoSeconds,
		ReservedAmountMicrocredits: reserved, AmountMicrocredits: chargeLimit,
		Status: billingdto.BillingStatusReserved, BillingAccountID: billingAccountID, MembershipID: membershipID,
		TaskID: strings.TrimSpace(req.TaskID), AgentTurnID: agentTurnID, Scene: strings.TrimSpace(req.Scene),
		PriceSelectorJSON: quote.PriceSelectorJSON, CurrencyRateMicrocredits: quote.CurrencyRateMicrocredits,
		ChargeLimitSet: chargeLimitSet, ChargeLimitMicrocredits: orderChargeLimit, AuthorizedHoldLimitMicrocredits: holdLimit,
		InputTokenPriceMicrocredits: quote.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: quote.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits: quote.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: quote.CacheWriteTokenPriceMicrocredits,
		TokenPriceRulesJSON: quote.TokenPriceRulesJSON, VideoFormulaTokens: quote.VideoFormulaTokens,
		ImageInputImages: quote.ImageInputImages, ImageMaxOutputImages: quote.ImageMaxOutputImages,
		ImagePricingJSON: imagePricingJSON, ReferenceVideoBilled: quote.ReferenceVideoBilled,
		BillingCostSnapshot: billingdto.BillingCostSnapshot{
			CostPricing: quote.CostPricing, CostBillingMode: quote.CostBillingMode,
			CostQuantity: quote.CostQuantity, CostAmountMicrocredits: quote.CostAmountMicrocredits,
		},
	}
	return billingrepository.NewStore(db).ReserveBillingOrder(order)
}

// BillingRequestHash 生成预授权请求指纹：同幂等键重复请求必须指纹一致，否则返回 409 冲突。
func BillingRequestHash(req ReserveBillingRequest) string {
	fingerprint := struct {
		BillingAccountID       string            `json:"billingAccountId,omitempty"`
		ModelKey               string            `json:"modelKey"`
		Capability             string            `json:"capability"`
		ChannelID              string            `json:"channelId"`
		PriceTierID            string            `json:"priceTierId"`
		LogicalModelID         string            `json:"logicalModelId,omitempty"`
		PricePolicy            string            `json:"pricePolicy,omitempty"`
		Quantity               int64             `json:"quantity"`
		BusinessQuantity       int64             `json:"businessQuantity,omitempty"`
		Context                map[string]string `json:"context,omitempty"`
		ImageInputs            int64             `json:"imageInputs"`
		ImageOutputs           int64             `json:"imageOutputs"`
		ReferenceVideoCount    int64             `json:"referenceVideoCount"`
		ReferenceVideoSeconds  int64             `json:"referenceVideoSeconds"`
		AgentTurnID            string            `json:"agentTurnId,omitempty"`
		MaxCreditsMicrocredits int64             `json:"maxCreditsMicrocredits,omitempty"`
		Scene                  string            `json:"scene"`
	}{
		BillingAccountID: strings.TrimSpace(req.BillingAccountID),
		ModelKey:         strings.TrimSpace(req.ModelKey), Capability: strings.TrimSpace(req.Capability),
		ChannelID: strings.TrimSpace(req.ChannelID), PriceTierID: strings.TrimSpace(req.PriceTierID),
		LogicalModelID: strings.TrimSpace(req.LogicalModelID), PricePolicy: strings.TrimSpace(req.PricePolicy),
		Quantity: req.Quantity, BusinessQuantity: req.BusinessQuantity, Context: req.Context, ImageInputs: req.ImageInputs, ImageOutputs: req.ImageOutputs,
		ReferenceVideoCount: req.ReferenceVideoCount, ReferenceVideoSeconds: req.ReferenceVideoSeconds,
		AgentTurnID: strings.TrimSpace(req.AgentTurnID), MaxCreditsMicrocredits: req.MaxCreditsMicrocredits,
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

// GroupPricingInTx 在指定事务/连接内计算有效用户组的汇率与倍率，避免事务内查询逃逸到外层连接池。
func (svc Pricing) GroupPricingInTx(store *gorm.DB, userID, currency, modelKey string) (GroupPricing, error) {
	return svc.loadGroupPricing(store, userID, currency, modelKey)
}

// loadGroupPricing 计算有效用户组的汇率与倍率，规则与旧层保持逐字段一致。
func (svc Pricing) loadGroupPricing(db *gorm.DB, userID, currency, modelKey string) (GroupPricing, error) {
	return svc.loadGroupPricingAt(db, userID, currency, modelKey, svc.now())
}

func (svc Pricing) loadGroupPricingAt(db *gorm.DB, userID, currency, modelKey string, at time.Time) (GroupPricing, error) {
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
		effective, _, lookupErr := svc.deps.Users.EffectiveGroupCode(db, userID, svc.quoteTime(at))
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

func applyReferenceVideoModelTierPrices(tier *billingdto.ModelPriceTier, billingMode string) *billingdto.ModelPriceTier {
	if tier == nil {
		return tier
	}
	priced := *tier
	switch billingMode {
	case billingdto.BillingModePerSecond:
		priced.UnitPriceMicrocredits = tier.ReferenceVideoUnitPriceMicrocredits
	case billingdto.BillingModeToken:
		priced.OutputTokenPriceMicrocredits = tier.ReferenceVideoOutputTokenPriceMicrocredits
	}
	return &priced
}
