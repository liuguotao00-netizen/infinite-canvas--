package billingrules

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"

	pricevalue "mfncanvas/internal/shared/pricing"
)

// 计费模式常量统一由纯规则层提供，报价、预占、结算与渠道报价共用同一组标识。
const (
	BillingModeFixedRequest = "fixed_request"
	BillingModePerSecond    = "per_second"
	BillingModeToken        = "token"
)

// NormalizeBillingMode 规范化计费模式；空值按固定按次保持调用方显式约束。
func NormalizeBillingMode(mode string) string {
	value := strings.ToLower(strings.TrimSpace(mode))
	if value == "" {
		return BillingModeFixedRequest
	}
	return value
}

// ReferenceVideoBilled 判断参考视频时长是否进入按秒/Token 计费数量与费用。
func ReferenceVideoBilled(enabled bool, billingMode string, referenceCount int64) bool {
	if !enabled || referenceCount <= 0 {
		return false
	}
	switch NormalizeBillingMode(billingMode) {
	case BillingModePerSecond, BillingModeToken:
		return true
	default:
		return false
	}
}

// MillisToCeilSeconds 将毫秒向上取整为秒，计费参考时长与音频实测统一使用该单位换算。
func MillisToCeilSeconds(ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	return (ms + 999) / 1000
}

// StringifyBillingValue 把任务输入中的标量规范化为计费上下文字符串。
func StringifyBillingValue(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		raw, _ := json.Marshal(typed)
		return strings.TrimRight(strings.TrimRight(string(raw), "0"), ".")
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		raw, _ := json.Marshal(value)
		return string(raw)
	}
}

// ParsePositiveBillingInt64 解析正整数计费参数，非法/非正返回 0。
func ParsePositiveBillingInt64(value any) int64 {
	if value == nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(StringifyBillingValue(value)), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// CanonicalVideoResolution 是全仓视频分辨率的唯一规范化规则：
//   - 空值、*、any、auto、default 归一为空字符串；
//   - 纯正整数（如 "720"、"2160"）与 <正整数>p（忽略大小写）归一为小写 "<digits>p"；
//   - <正整数>k（如 "2K"、"4k"）归一为小写 "<digits>k"，绝不与 1440p/2160p 互换，也不接受 low/medium/high 旧别名；
//   - 其余显式声明文本（如 AutoDL "768p横"）保留原值（去首尾空白）。
func CanonicalVideoResolution(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	switch lower {
	case "", "*", "any", "auto", "default":
		return ""
	}
	if strings.HasSuffix(lower, "p") {
		bare := strings.TrimSuffix(lower, "p")
		if numeric, err := strconv.Atoi(bare); err == nil && numeric > 0 && strconv.Itoa(numeric) == bare {
			return bare + "p"
		}
		return trimmed
	}
	if strings.HasSuffix(lower, "k") {
		bare := strings.TrimSuffix(lower, "k")
		if numeric, err := strconv.Atoi(bare); err == nil && numeric > 0 && strconv.Itoa(numeric) == bare {
			return bare + "k"
		}
		return trimmed
	}
	if numeric, err := strconv.Atoi(lower); err == nil && numeric > 0 && strconv.Itoa(numeric) == lower {
		return lower + "p"
	}
	return trimmed
}

// NormalizeBillingResolution 规范化计费/目录/价档上下文中的分辨率键（统一复用 CanonicalVideoResolution 并小写化）。
func NormalizeBillingResolution(value string) string {
	if canonical := CanonicalVideoResolution(value); canonical != "" {
		return strings.ToLower(canonical)
	}
	return ""
}

// allowedImageBillingQuoteKey 严格限定 imageParameters 允许进入计费上下文的安全图片创作参数，
// 防止通过 imageParameters 注入 teamMembershipId、billingAccountId、estimatedInputTokens 等内部控制键。
func allowedImageBillingQuoteKey(key string) bool {
	switch key {
	case "size", "quality", "imageResolution",
		"aspectRatio", "aspect_ratio",
		"resolution", "style",
		"outputFormat", "output_format",
		"n", "count",
		"transparentBackground", "transparent_background",
		"responseFormat", "response_format",
		"background", "moderation",
		"seed", "steps", "guidance":
		return true
	default:
		return false
	}
}

// BuildBillingQuoteContext 统一创建任务与前端报价的计费上下文键。
// 只认合同键：size / quality / imageResolution / operation /
// videoSeconds / audioSeconds / videoGenerateAudio / vquality，
// 以及 imageParameters 中经严格白名单放行的安全图片创作参数。
func BuildBillingQuoteContext(input map[string]any) map[string]string {
	out := map[string]string{}
	if input == nil {
		return out
	}
	put := func(key, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		out[key] = value
	}
	read := func(key string) string {
		if value, ok := input[key]; ok {
			return strings.TrimSpace(StringifyBillingValue(value))
		}
		return ""
	}
	put("size", read("size"))
	put("quality", read("quality"))
	put("imageResolution", read("imageResolution"))
	put("videoSeconds", read("videoSeconds"))
	put("audioSeconds", read("audioSeconds"))
	put("videoGenerateAudio", read("videoGenerateAudio"))
	put("operation", read("operation"))
	if vquality := read("vquality"); vquality != "" {
		put("vquality", NormalizeBillingResolution(vquality))
	}
	if nested, ok := input["imageParameters"].(map[string]any); ok {
		for key, value := range nested {
			if !allowedImageBillingQuoteKey(key) {
				continue
			}
			text := strings.TrimSpace(StringifyBillingValue(value))
			if text == "" {
				continue
			}
			put(key, text)
		}
	}
	return out
}

// RequestedBusinessQuantity 业务用量解析：视频/音频为生成秒数（视频缺秒数返回 0），其他为请求/张数。
// 业务用量与计费用量分开保存，视频按次计费时仍保留生成秒数用于任务、预算与成本。
func RequestedBusinessQuantity(capability string, input map[string]any, quoteContext map[string]string) int64 {
	quantityFrom := func(key string) int64 {
		if input != nil {
			if value, ok := input[key]; ok {
				if q := ParsePositiveBillingInt64(value); q > 0 {
					return q
				}
			}
		}
		if quoteContext != nil {
			if value := strings.TrimSpace(quoteContext[key]); value != "" {
				if q := ParsePositiveBillingInt64(value); q > 0 {
					return q
				}
			}
		}
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(capability)) {
	case "audio":
		if q := quantityFrom("audioSeconds"); q > 0 {
			return q
		}
		return 1
	case "video":
		if q := quantityFrom("videoSeconds"); q > 0 {
			return q
		}
		return 0
	default:
		if q := quantityFrom("count"); q > 0 {
			return q
		}
		return 1
	}
}

// TokenUsage 是估算或实际 Token 分类用量；报价与结算按同一分类规则计算。
type TokenUsage struct {
	InputTokens      int64
	OutputTokens     int64
	CachedTokens     int64
	CacheWriteTokens int64
	Available        bool
}

// TokenPriceSet 是用户或成本侧的 Token 单价集合（单位：微积分/百万 Token）。
type TokenPriceSet struct {
	Input, Output, Cached, CacheWrite int64
}

// TokenTerm 是 Token 计费单项：Tokens × 单价(每百万) 后按倍率汇总。
type TokenTerm struct {
	Tokens            int64
	PriceMicrocredits int64
}

// TokenTerms 按能力与 Token 分类生成计费项：视频只计输出 Token，其他能力区分普通输入/缓存读/缓存写/输出。
func TokenTerms(capability string, usage TokenUsage, prices TokenPriceSet) []TokenTerm {
	terms := []TokenTerm{{Tokens: usage.OutputTokens, PriceMicrocredits: prices.Output}}
	if strings.EqualFold(strings.TrimSpace(capability), "video") {
		return terms
	}
	plainInput := usage.InputTokens - usage.CachedTokens - usage.CacheWriteTokens
	if plainInput < 0 {
		plainInput = 0
	}
	return append(terms,
		TokenTerm{Tokens: plainInput, PriceMicrocredits: prices.Input},
		TokenTerm{Tokens: usage.CachedTokens, PriceMicrocredits: prices.Cached},
		TokenTerm{Tokens: usage.CacheWriteTokens, PriceMicrocredits: prices.CacheWrite},
	)
}

// TokenAmount 按每百万 Token 单价及万分比倍率汇总，只对最终微积分金额上取整。
// 与 kernel.TokenBillingAmount 使用同一公式，供报价、结算与成本计算共用。
func TokenAmount(multiplierBPS int64, terms ...TokenTerm) (int64, error) {
	if multiplierBPS <= 0 {
		return 0, errors.New("按量计费参数无效")
	}
	var total, product big.Int
	for _, term := range terms {
		if term.Tokens < 0 || term.PriceMicrocredits < 0 {
			return 0, errors.New("按量计费参数无效")
		}
		product.Mul(big.NewInt(term.Tokens), big.NewInt(term.PriceMicrocredits))
		total.Add(&total, &product)
	}
	total.Mul(&total, big.NewInt(multiplierBPS))
	var remainder big.Int
	total.QuoRem(&total, big.NewInt(10_000_000_000), &remainder)
	if remainder.Sign() != 0 {
		total.Add(&total, big.NewInt(1))
	}
	if !total.IsInt64() {
		return 0, errors.New("按量计费金额超出上限")
	}
	return total.Int64(), nil
}

// ChargeUsage 是报价、预占与结算的唯一计费数量输入；业务用量与计费用量在此显式分离。
type ChargeUsage struct {
	Capability            string
	BillingMode           string
	RequestCount          int64 // 文本/图片请求次数或张数（默认 1）；视频/音频按次恒为 1
	VideoSeconds          int64 // 业务生成秒数
	AudioSeconds          int64 // 业务音频秒数
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
	ReferenceVideoBilling bool
	ImageInputs           int64
	ImageOutputs          int64
	EstimatedInputTokens  int64
	EstimatedOutputTokens int64
	VideoFormulaTokens    int64
	VideoReservedTokens   int64
	TokenUsage            TokenUsage
	TokenUsageActual      bool
}

// ChargeResult 是唯一数量规则输出：Quantity 为计费用量，BusinessQuantity 为业务用量。
type ChargeResult struct {
	Quantity              int64
	BusinessQuantity      int64
	VideoSeconds          int64
	AudioSeconds          int64
	ReferenceVideoBilled  bool
	ReferenceVideoSeconds int64
	ImageInputs           int64
	ImageOutputs          int64
	InputTokens           int64
	OutputTokens          int64
	CachedTokens          int64
	CacheWriteTokens      int64
	VideoFormulaTokens    int64
	VideoReservedTokens   int64
}

// ResolveCharge 统一计算计费数量：
//   - fixed_request：视频/音频每请求数量=1（秒数仅作业务用量保留）；图片/文本按规范化 RequestCount（至少 1，图片为示意张数）
//   - per_second：使用生成秒数，并按规则累加计入的参考视频秒数
//   - token：使用估算/实际分类 Token（视频为公式/实际输出 Token）
//   - image_usage：使用输入张数与输出张数（像素档在金额规则中计算）
func ResolveCharge(u ChargeUsage) (ChargeResult, error) {
	capability := strings.ToLower(strings.TrimSpace(u.Capability))
	mode := strings.ToLower(strings.TrimSpace(u.BillingMode))
	if mode == "" {
		mode = BillingModeFixedRequest
	}
	result := ChargeResult{
		VideoSeconds:          u.VideoSeconds,
		AudioSeconds:          u.AudioSeconds,
		ReferenceVideoBilled:  capability == "video" && ReferenceVideoBilled(u.ReferenceVideoBilling, mode, u.ReferenceVideoCount),
		ReferenceVideoSeconds: u.ReferenceVideoSeconds,
		ImageInputs:           max(0, u.ImageInputs),
		ImageOutputs:          max(0, u.ImageOutputs),
		InputTokens:           max(0, u.EstimatedInputTokens),
		OutputTokens:          max(0, u.EstimatedOutputTokens),
		CachedTokens:          max(0, u.TokenUsage.CachedTokens),
		CacheWriteTokens:      max(0, u.TokenUsage.CacheWriteTokens),
		VideoFormulaTokens:    u.VideoFormulaTokens,
		VideoReservedTokens:   u.VideoReservedTokens,
	}
	requestCount := u.RequestCount
	if requestCount <= 0 {
		requestCount = 1
	}
	switch capability {
	case "video":
		result.BusinessQuantity = u.VideoSeconds
	case "audio":
		result.BusinessQuantity = u.AudioSeconds
	default:
		result.BusinessQuantity = requestCount
	}
	if mode == BillingModeToken {
		if capability == "video" {
			if u.TokenUsageActual && u.TokenUsage.OutputTokens > 0 {
				result.OutputTokens = u.TokenUsage.OutputTokens
				result.InputTokens = 0
				result.CachedTokens = 0
				result.CacheWriteTokens = 0
			} else if u.VideoFormulaTokens > 0 {
				result.OutputTokens = u.VideoFormulaTokens
			}
			result.Quantity = result.OutputTokens
			return result, nil
		}
		if u.TokenUsageActual {
			result.InputTokens = max(0, u.TokenUsage.InputTokens)
			result.OutputTokens = max(0, u.TokenUsage.OutputTokens)
			result.CachedTokens = max(0, u.TokenUsage.CachedTokens)
			result.CacheWriteTokens = max(0, u.TokenUsage.CacheWriteTokens)
			result.Quantity = result.OutputTokens
			return result, nil
		}
		outputEstimate := u.EstimatedOutputTokens
		if outputEstimate <= 0 {
			outputEstimate = requestCount
		}
		result.OutputTokens = outputEstimate
		result.Quantity = outputEstimate
		return result, nil
	}
	switch mode {
	case BillingModeFixedRequest:
		// 视频/音频每个实际请求固定为 1；图片/文本按规范请求次数/张数计费（未知默认 1）。
		if capability == "video" || capability == "audio" {
			result.Quantity = 1
		} else {
			result.Quantity = requestCount
		}
	case BillingModePerSecond:
		seconds := u.VideoSeconds
		if capability == "audio" {
			seconds = u.AudioSeconds
		}
		if seconds < 0 {
			return result, errors.New("计费秒数无效")
		}
		if capability == "video" && result.ReferenceVideoBilled && u.ReferenceVideoSeconds > 0 {
			if u.ReferenceVideoSeconds > math.MaxInt64-seconds {
				return result, errors.New("计费参数无效")
			}
			seconds += u.ReferenceVideoSeconds
		}
		result.Quantity = seconds
	case Mode:
		outputs := u.ImageOutputs
		if outputs <= 0 {
			outputs = requestCount
		}
		if outputs <= 0 {
			outputs = 1
		}
		result.Quantity = outputs
		result.ImageOutputs = outputs
	default:
		return result, errors.New("当前模型价格策略无效")
	}
	return result, nil
}

// CostUsage 是成本计算输入，与用户计费数量完全独立，按成本计费模式与实际/估算用量计算。
type CostUsage struct {
	Capability            string
	ReferenceVideoBilled  bool
	RequestCount          int64 // 固定按次成本的实际请求/张数（视频/音频恒按 1，图片/文本按实际张数/次数）
	VideoSeconds          int64
	AudioSeconds          int64
	ReferenceVideoSeconds int64
	TokenUsage            TokenUsage
	VideoFormulaTokens    int64
	ImageInputs           int64
	ImageOutputs          int64
	ImageUsage            *ImageBillingUsage
}

// CostResult 是成本计算输出（微积分，不含用户分组倍率）。
type CostResult struct {
	Quantity           int64
	AmountMicrocredits int64
	BillingMode        string
}

// ToRuleImagePricing 将持久化图片价格投影为纯规则输入。
func ToRuleImagePricing(p *pricevalue.ImagePricing) *ImagePricing {
	if p == nil {
		return nil
	}
	tiers := make([]ImagePriceTier, len(p.OutputTiers))
	for i, tier := range p.OutputTiers {
		tiers[i] = ImagePriceTier{MaxPixels: tier.MaxPixels, UnitPriceMicrocredits: tier.UnitPriceMicrocredits}
	}
	return &ImagePricing{
		InputPriceMicrocredits: p.InputPriceMicrocredits,
		FreeInputImages:        p.FreeInputImages,
		OutputTiers:            tiers,
	}
}

// ValidateCostPricing 校验成本价档是否满足该计费模式必需成本；缺必需成本不得按 0 处理。
func ValidateCostPricing(capability, costMode string, cost pricevalue.CreditCostPricing, referenceVideoBilled bool) error {
	if !cost.Configured {
		return errors.New("成本价档未配置")
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	mode := strings.ToLower(strings.TrimSpace(costMode))
	if mode == "" {
		if cost.UnitPriceMicrocredits <= 0 && cost.InputTokenPriceMicrocredits <= 0 && cost.OutputTokenPriceMicrocredits <= 0 && cost.ImagePricing == nil {
			return errors.New("成本价档缺少价格")
		}
		if cost.ImagePricing != nil && imagePricingHasPrice(ToRuleImagePricing(cost.ImagePricing)) == false {
			return errors.New("成本价档缺少图片输出价格")
		}
		return nil
	}
	switch mode {
	case BillingModeFixedRequest:
		if cost.UnitPriceMicrocredits <= 0 {
			return errors.New("成本价档缺少固定按次价格")
		}
	case BillingModePerSecond:
		if cost.UnitPriceMicrocredits <= 0 {
			return errors.New("成本价档缺少按秒价格")
		}
		if referenceVideoBilled && cost.ReferenceVideoUnitPriceMicrocredits <= 0 {
			return errors.New("成本价档缺少带参考视频按秒价格")
		}
	case BillingModeToken:
		if capability == "video" {
			if cost.InputTokenPriceMicrocredits != 0 || cost.CachedTokenPriceMicrocredits != 0 || cost.CacheWriteTokenPriceMicrocredits != 0 {
				return errors.New("视频 Token 成本仅支持输出 Token 单价")
			}
			if cost.OutputTokenPriceMicrocredits <= 0 {
				return errors.New("成本价档缺少视频输出 Token 价格")
			}
			if referenceVideoBilled && cost.ReferenceVideoOutputTokenPriceMicrocredits <= 0 {
				return errors.New("成本价档缺少带参考视频视频 Token 价格")
			}
		} else if cost.InputTokenPriceMicrocredits <= 0 && cost.OutputTokenPriceMicrocredits <= 0 {
			return errors.New("成本价档缺少 Token 价格")
		}
	case Mode:
		if cost.ImagePricing == nil {
			return errors.New("成本价档缺少图片用量定价")
		}
		pricing := ToRuleImagePricing(cost.ImagePricing)
		if err := Validate(pricing); err != nil {
			return err
		}
		if !imagePricingHasPrice(pricing) {
			return errors.New("成本价档缺少图片价格")
		}
	default:
		return errors.New("成本价档计费模式无效")
	}
	return nil
}

// CostPricingReady 报告成本价档是否满足基础必需成本配置（用于目录、启用与选路诊断）。
func CostPricingReady(capability, costMode string, cost pricevalue.CreditCostPricing) bool {
	return ValidateCostPricing(capability, costMode, cost, false) == nil
}

func imagePricingHasPrice(p *ImagePricing) bool {
	if p == nil {
		return false
	}
	if p.InputPriceMicrocredits > 0 {
		return true
	}
	for _, tier := range p.OutputTiers {
		if tier.UnitPriceMicrocredits > 0 {
			return true
		}
	}
	return false
}

// ComputeCost 按成本计费模式、成本价与业务/实际用量独立计算成本数量与成本金额（微积分，无用户倍率）。
func ComputeCost(capability, costMode string, cost pricevalue.CreditCostPricing, usage CostUsage) (CostResult, error) {
	capability = strings.ToLower(strings.TrimSpace(capability))
	mode := strings.ToLower(strings.TrimSpace(costMode))
	if mode == "" {
		mode = BillingModeFixedRequest
	}
	if err := ValidateCostPricing(capability, mode, cost, usage.ReferenceVideoBilled); err != nil {
		return CostResult{}, err
	}
	result := CostResult{BillingMode: mode}
	switch mode {
	case BillingModeFixedRequest:
		// 与 ResolveCharge 保持一致：视频/音频按单次请求计 1，图片/文本使用实际计费用量（张数/次数）。
		qty := int64(1)
		if capability != "video" && capability != "audio" {
			if usage.RequestCount > 0 {
				qty = usage.RequestCount
			} else if capability == "image" {
				if usage.ImageUsage != nil && len(usage.ImageUsage.Outputs) > 0 {
					qty = int64(len(usage.ImageUsage.Outputs))
				} else if usage.ImageOutputs > 0 {
					qty = usage.ImageOutputs
				}
			}
		}
		amount, err := CreditAmount(cost.UnitPriceMicrocredits, qty, 10_000)
		if err != nil {
			return CostResult{}, err
		}
		result.Quantity = qty
		result.AmountMicrocredits = amount
	case BillingModePerSecond:
		seconds := usage.VideoSeconds
		if capability == "audio" {
			seconds = usage.AudioSeconds
		}
		if seconds < 0 {
			return CostResult{}, errors.New("成本计费秒数无效")
		}
		referenceSeconds := int64(0)
		if capability == "video" && usage.ReferenceVideoBilled && usage.ReferenceVideoSeconds > 0 {
			referenceSeconds = usage.ReferenceVideoSeconds
			if referenceSeconds > math.MaxInt64-seconds {
				return CostResult{}, errors.New("计费参数无效")
			}
		}
		totalSeconds := seconds + referenceSeconds
		unitPrice := cost.UnitPriceMicrocredits
		if referenceSeconds > 0 {
			// 口径：带参考视频计费时，总秒数统一按参考视频成本单价计算。
			unitPrice = cost.ReferenceVideoUnitPriceMicrocredits
		}
		amount, err := CreditAmount(unitPrice, totalSeconds, 10_000)
		if err != nil {
			return CostResult{}, err
		}
		result.Quantity = totalSeconds
		result.AmountMicrocredits = amount
	case BillingModeToken:
		prices := TokenPriceSet{
			Input: cost.InputTokenPriceMicrocredits, Output: cost.OutputTokenPriceMicrocredits,
			Cached: cost.CachedTokenPriceMicrocredits, CacheWrite: cost.CacheWriteTokenPriceMicrocredits,
		}
		tokenUsage := usage.TokenUsage
		if capability == "video" {
			if tokenUsage.OutputTokens <= 0 {
				tokenUsage.OutputTokens = usage.VideoFormulaTokens
			}
			if usage.ReferenceVideoBilled && cost.ReferenceVideoOutputTokenPriceMicrocredits > 0 {
				prices.Output = cost.ReferenceVideoOutputTokenPriceMicrocredits
			}
			result.Quantity = max(0, tokenUsage.OutputTokens)
		} else {
			result.Quantity = max(0, tokenUsage.InputTokens) + max(0, tokenUsage.OutputTokens)
		}
		amount, err := TokenAmount(10_000, TokenTerms(capability, tokenUsage, prices)...)
		if err != nil {
			return CostResult{}, err
		}
		result.AmountMicrocredits = amount
	case Mode:
		pricing := ToRuleImagePricing(cost.ImagePricing)
		if usage.ImageUsage != nil {
			amount, err := Amount(pricing, usage.ImageUsage, 10_000)
			if err != nil {
				return CostResult{}, err
			}
			result.Quantity = int64(len(usage.ImageUsage.Outputs))
			result.AmountMicrocredits = amount
		} else {
			outputs := usage.ImageOutputs
			if outputs <= 0 {
				outputs = 1
			}
			amount, err := Reserve(pricing, max(0, usage.ImageInputs), outputs, 10_000)
			if err != nil {
				return CostResult{}, err
			}
			result.Quantity = outputs
			result.AmountMicrocredits = amount
		}
	default:
		return CostResult{}, errors.New("成本价档计费模式无效")
	}
	return result, nil
}
