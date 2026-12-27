package service

import (
	"errors"
	"math/big"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

var (
	ErrModelPriceNotConfigured   = errors.New("模型价格未配置")
	ErrGroupFXNotConfigured      = errors.New("当前用户组未配置该货币兑换比例")
	ErrPricingCatalogUnavailable = errors.New("渠道定价目录未配置")
	ErrPricingUsersUnavailable   = errors.New("用户定价目录未配置")
)

type GroupPricing struct {
	GroupCode        string
	Currency         string
	RateMicrocredits int64
	MultiplierBPS    int64
}

type QuotedPrice struct {
	ModelKey                         string                       `json:"modelKey"`
	BillingMode                      string                       `json:"billingMode"`
	PriceCurrency                    string                       `json:"priceCurrency"`
	UnitPriceMicrocredits            int64                        `json:"unitPriceMicrocredits"`
	MultiplierBPS                    int64                        `json:"multiplierBasisPoints"`
	Quantity                         int64                        `json:"quantity"`
	BusinessQuantity                 int64                        `json:"-"`
	AmountMicrocredits               int64                        `json:"amountMicrocredits"`
	Credits                          float64                      `json:"credits"`
	Capability                       string                       `json:"capability"`
	TierID                           string                       `json:"tierId,omitempty"`
	ChannelID                        string                       `json:"channelId,omitempty"`
	PriceVersion                     int64                        `json:"priceVersion,omitempty"`
	GroupCode                        string                       `json:"groupCode,omitempty"`
	ImagePricing                     *pricevalue.ImagePricing     `json:"-"`
	CostPricing                      pricevalue.CreditCostPricing `json:"-"`
	CostBillingMode                  string                       `json:"-"`
	CostQuantity                     int64                        `json:"-"`
	CostAmountMicrocredits           int64                        `json:"-"`
	InputTokenPriceMicrocredits      int64                        `json:"-"`
	OutputTokenPriceMicrocredits     int64                        `json:"-"`
	CachedTokenPriceMicrocredits     int64                        `json:"-"`
	CacheWriteTokenPriceMicrocredits int64                        `json:"-"`
	TokenPriceRulesJSON              string                       `json:"-"`
	VideoFormulaTokens               int64                        `json:"-"`
	VideoReservedTokens              int64                        `json:"-"`
	ReferenceVideoBilled             bool                         `json:"-"`
	ReferenceVideoSeconds            int64                        `json:"-"`
	ChargeLimitMicrocredits          int64                        `json:"-"`
	ReservedHoldMicrocredits         int64                        `json:"-"`
	// AmountMicrocredits 是报价预计金额（展示与消费上限），ReservedHoldMicrocredits 是含缓冲的实际冻结需求，
	// AuthorizedHoldLimitMicrocredits 是授权允许冻结上限（必须 >= 实际冻结），ChargeLimitMicrocredits 是结算实扣上限。
	AuthorizedHoldLimitMicrocredits int64  `json:"-"`
	ImageInputImages                int64  `json:"-"`
	ImageMaxOutputImages            int64  `json:"-"`
	PriceSelectorJSON               string `json:"-"`
	CurrencyRateMicrocredits        int64  `json:"-"`
	PricePolicy                     string `json:"-"`
}

type QuoteRequest struct {
	UserID                string
	ModelKey              string
	ChannelID             string // 跟随渠道售价时必填：按实际渠道模型取档；统一价时仍表示实际执行线路（仅记录成本与归属）
	PriceTierID           string // admission 钉住的价档；统一价模式下表示实际线路成本价档
	LogicalModelID        string // 统一价模式的逻辑模型 ID
	PricePolicy           string // channel | unified；为空按 channel
	Quantity              int64  // 请求/业务数量（视频/音频为秒数，其他为请求/张数）
	BusinessQuantity      int64  // 显式业务用量；为 0 时回落 Quantity
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	// At 可选计价基准时刻（零值取当前时间）；换线重报时传入原订单创建时间，保证分时 Token 规则与分组沿用下单时段。
	At time.Time
}

// BillingUsage 是报价与预占共用的业务用量/档位推导结果；Quantity 与 BusinessQuantity 均为业务用量，计费用量由计价模式规则推导。
type BillingUsage struct {
	Quantity              int64
	BusinessQuantity      int64
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	PriceTierID           string
}

// DeriveBillingUsage 从已准入计费输入推导报价/预占共用业务用量；视频缺秒数时均为 0，计费用量在报价时按模式推导。
func DeriveBillingUsage(capability string, billInput map[string]any, imageInputs, refCount, refSeconds int64, priceTierID string) BillingUsage {
	quoteContext := billingrules.BuildBillingQuoteContext(billInput)
	qty := billingrules.RequestedBusinessQuantity(capability, billInput, quoteContext)
	usage := BillingUsage{
		Quantity: qty, BusinessQuantity: qty, Context: quoteContext, PriceTierID: strings.TrimSpace(priceTierID),
		ReferenceVideoCount: refCount, ReferenceVideoSeconds: refSeconds,
	}
	if strings.EqualFold(strings.TrimSpace(capability), "image") {
		usage.ImageOutputs = qty
		usage.ImageInputs = imageInputs
	}
	return usage
}

// QuoteRequestFromUsage 用共用用量构造报价请求。
func QuoteRequestFromUsage(userID, modelKey, channelID string, usage BillingUsage) QuoteRequest {
	return QuoteRequest{
		UserID: userID, ModelKey: modelKey, ChannelID: channelID, PriceTierID: usage.PriceTierID,
		Quantity: usage.Quantity, BusinessQuantity: usage.BusinessQuantity, Context: usage.Context, ImageInputs: usage.ImageInputs, ImageOutputs: usage.ImageOutputs,
		ReferenceVideoCount: usage.ReferenceVideoCount, ReferenceVideoSeconds: usage.ReferenceVideoSeconds,
	}
}

// ReserveRequestFromQuote 用同一报价请求构造预占请求，保证报价与预占看到同一用量/档位。
func ReserveRequestFromQuote(quote QuoteRequest, idempotencyKey, capability, taskID, scene string) ReserveBillingRequest {
	return ReserveBillingRequest{
		UserID: quote.UserID, IdempotencyKey: idempotencyKey, ModelKey: quote.ModelKey, Capability: capability,
		ChannelID: quote.ChannelID, Quantity: quote.Quantity, BusinessQuantity: quote.BusinessQuantity, Context: quote.Context,
		PriceTierID: quote.PriceTierID, LogicalModelID: quote.LogicalModelID, PricePolicy: quote.PricePolicy,
		ImageInputs: quote.ImageInputs, ImageOutputs: quote.ImageOutputs,
		ReferenceVideoCount: quote.ReferenceVideoCount, ReferenceVideoSeconds: quote.ReferenceVideoSeconds,
		TaskID: taskID, Scene: scene,
	}
}

// NormalizePricePolicy 规范化逻辑模型价格策略；空值按渠道价保持调用方显式约束。
func NormalizePricePolicy(policy string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "", "channel":
		return "channel", nil
	case "unified":
		return "unified", nil
	default:
		return "", errors.New("当前模型价格策略无效")
	}
}

func NormalizePriceCurrency(currency string) (string, error) {
	switch strings.TrimSpace(currency) {
	case "", billingdto.PriceCurrencyCredits, "积分", "算力":
		return billingdto.PriceCurrencyCredits, nil
	case billingdto.PriceCurrencyUSD, "usd":
		return billingdto.PriceCurrencyUSD, nil
	case billingdto.PriceCurrencyCNY, "cny":
		return billingdto.PriceCurrencyCNY, nil
	default:
		return "", errors.New("不支持的计价货币")
	}
}

func CombineMultiplierBPS(values ...int64) int64 {
	result := big.NewInt(10_000)
	scale := big.NewInt(10_000)
	for _, value := range values {
		if value <= 0 {
			continue
		}
		result.Mul(result, big.NewInt(value))
		result.Add(result, big.NewInt(9_999))
		result.Quo(result, scale)
	}
	if !result.IsInt64() || result.Int64() > 1<<40 {
		return 1 << 40
	}
	if result.Int64() < 1 {
		return 1
	}
	return result.Int64()
}

func (p GroupPricing) ConvertPrice(price int64) (int64, error) {
	if price < 0 {
		return 0, errors.New("模型价格无效")
	}
	if p.RateMicrocredits == billingdto.CreditScale || price == 0 {
		return price, nil
	}
	product := new(big.Int).Mul(big.NewInt(price), big.NewInt(p.RateMicrocredits))
	scale := big.NewInt(billingdto.CreditScale)
	product.Add(product, new(big.Int).Sub(scale, big.NewInt(1)))
	product.Quo(product, scale)
	if !product.IsInt64() {
		return 0, errors.New("模型价格换算溢出")
	}
	return product.Int64(), nil
}
