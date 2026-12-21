package service

import (
	"errors"
	"math/big"
	billingdto "mfncanvas/internal/modules/billing/dto"
	pricevalue "mfncanvas/internal/shared/pricing"

	"strings"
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
	InputTokenPriceMicrocredits      int64                        `json:"-"`
	OutputTokenPriceMicrocredits     int64                        `json:"-"`
	CachedTokenPriceMicrocredits     int64                        `json:"-"`
	CacheWriteTokenPriceMicrocredits int64                        `json:"-"`
	TokenPriceRulesJSON              string                       `json:"-"`
	VideoFormulaTokens               int64                        `json:"-"`
	ChargeLimitMicrocredits          int64                        `json:"-"`
	ReservedHoldMicrocredits         int64                        `json:"-"`
	ImageInputImages                 int64                        `json:"-"`
	ImageMaxOutputImages             int64                        `json:"-"`
	PriceSelectorJSON                string                       `json:"-"`
	CurrencyRateMicrocredits         int64                        `json:"-"`
}

type QuoteRequest struct {
	UserID                string
	ModelKey              string
	ChannelID             string // 跟随渠道售价时必填：按实际渠道模型取档
	PriceTierID           string // admission 钉住的价档；创作路径必须非空
	Quantity              int64  // fixed: count; per_second: seconds; token: estimated tokens
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
}

// BillingUsage 是报价与预占共用的用量/档位推导结果。
type BillingUsage struct {
	Quantity              int64
	Context               map[string]string
	ImageInputs           int64
	ImageOutputs          int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	PriceTierID           string
}

// QuoteRequestFromUsage 用共用用量构造报价请求。
func QuoteRequestFromUsage(userID, modelKey, channelID string, usage BillingUsage) QuoteRequest {
	return QuoteRequest{
		UserID: userID, ModelKey: modelKey, ChannelID: channelID, PriceTierID: usage.PriceTierID,
		Quantity: usage.Quantity, Context: usage.Context, ImageInputs: usage.ImageInputs, ImageOutputs: usage.ImageOutputs,
		ReferenceVideoCount: usage.ReferenceVideoCount, ReferenceVideoSeconds: usage.ReferenceVideoSeconds,
	}
}

// ReserveRequestFromQuote 用同一报价请求构造预占请求，保证报价与预占看到同一用量/档位。
func ReserveRequestFromQuote(quote QuoteRequest, idempotencyKey, capability, taskID, scene string) ReserveBillingRequest {
	return ReserveBillingRequest{
		UserID: quote.UserID, IdempotencyKey: idempotencyKey, ModelKey: quote.ModelKey, Capability: capability,
		ChannelID: quote.ChannelID, Quantity: quote.Quantity, Context: quote.Context,
		ImageInputs: quote.ImageInputs, ImageOutputs: quote.ImageOutputs,
		ReferenceVideoCount: quote.ReferenceVideoCount, ReferenceVideoSeconds: quote.ReferenceVideoSeconds,
		TaskID: taskID, Scene: scene, PriceTierID: quote.PriceTierID,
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
