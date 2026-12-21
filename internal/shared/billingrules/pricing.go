package billingrules

import (
	"errors"
	"math"
	"math/big"
)

// Mode 是图片按实际用量计费的统一账单模式标识。
// 纯规则层只处理价格/用量数值，不依赖数据库模型，便于订单结算与报价共用同一实现。
const Mode = "image_usage"

// 账单用量来源统一常量：结算、记录与分析必须使用同一组稳定标识。
// provider 表示来自上游实际返回；video_formula 表示视频按公式估算的兜底值。
const (
	UsageSourceProvider     = "provider"
	UsageSourceVideoFormula = "video_formula"
)

// ImagePricing 是图片用量计价的只读输入。
type ImagePricing struct {
	InputPriceMicrocredits int64
	FreeInputImages        int64
	OutputTiers            []ImagePriceTier
}

// ImagePriceTier 描述某一像素上限内的单张输出价格。
type ImagePriceTier struct {
	MaxPixels             int64
	UnitPriceMicrocredits int64
}

// ImageOutputUsage 是供应商实际返回的单张输出尺寸。
type ImageOutputUsage struct {
	Index  int
	Width  int64
	Height int64
}

// ImageBillingUsage 是结算前的实际用量证据。
type ImageBillingUsage struct {
	InputImages int64
	Outputs     []ImageOutputUsage
	Source      string
}

// Validate 校验价格配置边界与像素档位单调性。
func Validate(p *ImagePricing) error {
	if p == nil || p.InputPriceMicrocredits < 0 || p.InputPriceMicrocredits > 1_000_000_000_000 || p.FreeInputImages < 0 || p.FreeInputImages > 128 || len(p.OutputTiers) == 0 || len(p.OutputTiers) > 16 {
		return errors.New("图片用量价格必须包含有效的输入价、免费张数和输出档位")
	}
	var previous int64
	for i, tier := range p.OutputTiers {
		if tier.UnitPriceMicrocredits < 0 || tier.UnitPriceMicrocredits > 1_000_000_000_000 || tier.MaxPixels < 0 || tier.MaxPixels > 100_000_000 || (tier.MaxPixels == 0 && i != len(p.OutputTiers)-1) || (tier.MaxPixels > 0 && tier.MaxPixels <= previous) {
			return errors.New("输出像素上限必须递增，0 只能用于最后一个不限像素档位；价格必须有效")
		}
		previous = tier.MaxPixels
	}
	return nil
}

// ValidateUsage 校验实际用量索引与尺寸边界，避免脏数据进入账单。
func ValidateUsage(usage *ImageBillingUsage) error {
	if usage == nil || usage.InputImages < 0 || usage.InputImages > 128 || len(usage.Outputs) == 0 || len(usage.Outputs) > 128 {
		return errors.New("图片实际用量不可用")
	}
	seen := map[int]bool{}
	for _, output := range usage.Outputs {
		if seen[output.Index] || output.Index < 0 || output.Width < 0 || output.Height < 0 || output.Width > 100_000 || output.Height > 100_000 {
			return errors.New("图片实际尺寸或输出序号无效")
		}
		seen[output.Index] = true
	}
	return nil
}

func outputPrice(p *ImagePricing, output ImageOutputUsage) (int64, error) {
	if len(p.OutputTiers) == 1 && p.OutputTiers[0].MaxPixels == 0 {
		return p.OutputTiers[0].UnitPriceMicrocredits, nil
	}
	if output.Width <= 0 || output.Height <= 0 || output.Width > math.MaxInt64/output.Height {
		return 0, errors.New("图片实际尺寸不可用，无法按像素结算")
	}
	pixels := output.Width * output.Height
	for _, tier := range p.OutputTiers {
		if tier.MaxPixels == 0 || pixels <= tier.MaxPixels {
			return tier.UnitPriceMicrocredits, nil
		}
	}
	return 0, errors.New("图片实际像素超出价格档范围")
}

func scaledAmount(base *big.Int, multiplier int64) (int64, error) {
	if multiplier <= 0 {
		return 0, errors.New("图片计费倍率无效")
	}
	amount := new(big.Int).Mul(base, big.NewInt(multiplier))
	amount.Add(amount, big.NewInt(9999)).Quo(amount, big.NewInt(10000))
	if !amount.IsInt64() {
		return 0, errors.New("图片计费金额超出范围")
	}
	return amount.Int64(), nil
}

// Amount 按实际输入张数与每张输出所在像素档计算最终结算金额。
func Amount(p *ImagePricing, usage *ImageBillingUsage, multiplier int64) (int64, error) {
	if err := Validate(p); err != nil {
		return 0, err
	}
	if err := ValidateUsage(usage); err != nil {
		return 0, err
	}
	base := new(big.Int).Mul(big.NewInt(max(0, usage.InputImages-p.FreeInputImages)), big.NewInt(p.InputPriceMicrocredits))
	for _, output := range usage.Outputs {
		price, err := outputPrice(p, output)
		if err != nil {
			return 0, err
		}
		base.Add(base, big.NewInt(price))
	}
	return scaledAmount(base, multiplier)
}

// Reserve 按最高输出档预授权，实际结算时再按输出像素多退少补。
func Reserve(p *ImagePricing, inputs, maxOutputs, multiplier int64) (int64, error) {
	if err := Validate(p); err != nil {
		return 0, err
	}
	if inputs < 0 || inputs > 128 || maxOutputs <= 0 || maxOutputs > 128 {
		return 0, errors.New("图片预留张数无效")
	}
	var highest int64
	for _, tier := range p.OutputTiers {
		highest = max(highest, tier.UnitPriceMicrocredits)
	}
	base := new(big.Int).Mul(big.NewInt(max(0, inputs-p.FreeInputImages)), big.NewInt(p.InputPriceMicrocredits))
	base.Add(base, new(big.Int).Mul(big.NewInt(maxOutputs), big.NewInt(highest)))
	return scaledAmount(base, multiplier)
}

// MapPrices 对输入价与所有输出档价格应用同一换算函数（如分组汇率/倍率）。
func MapPrices(p *ImagePricing, convert func(int64) (int64, error)) (*ImagePricing, error) {
	if err := Validate(p); err != nil {
		return nil, err
	}
	result := *p
	var err error
	result.InputPriceMicrocredits, err = convert(p.InputPriceMicrocredits)
	if err != nil {
		return nil, err
	}
	result.OutputTiers = append([]ImagePriceTier(nil), p.OutputTiers...)
	for i := range result.OutputTiers {
		result.OutputTiers[i].UnitPriceMicrocredits, err = convert(p.OutputTiers[i].UnitPriceMicrocredits)
		if err != nil {
			return nil, err
		}
	}
	return &result, nil
}

// OrderCostMicrocredits 统一计算账单成本口径（成本价 × 用量，按 4 位小数向上取整）。
// 仅当价格已配置且单价/用量有效时返回成本，否则返回 0。
func OrderCostMicrocredits(configured bool, billingMode string, unitPriceMicrocredits, outputTokenPriceMicrocredits, costQuantity, quantity int64) int64 {
	if !configured {
		return 0
	}
	qty := costQuantity
	if qty <= 0 {
		qty = quantity
	}
	if qty <= 0 {
		qty = 1
	}
	unit := unitPriceMicrocredits
	if billingMode == "token" && outputTokenPriceMicrocredits > 0 {
		unit = outputTokenPriceMicrocredits
	}
	if unit < 0 || qty < 0 || unit == 0 || qty == 0 {
		return 0
	}
	product := new(big.Int).Mul(big.NewInt(unit), big.NewInt(qty))
	product.Mul(product, big.NewInt(10000))
	product.Add(product, big.NewInt(9_999))
	product.Quo(product, big.NewInt(10_000))
	if !product.IsInt64() {
		return 0
	}
	return product.Int64()
}
