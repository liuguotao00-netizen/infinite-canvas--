package billingrules

import (
	"errors"
	"math"
	"math/big"
)

// CreditAmount 是账单金额计算的唯一实现：(unit * qty * multiplierBPS / 10000) 向上取整，带溢出检查。
// 报价预授权与账单结算、渠道报价必须复用本函数，禁止分散复制公式。
func CreditAmount(unit, qty, multiplierBPS int64) (int64, error) {
	if unit < 0 || qty < 0 || multiplierBPS <= 0 {
		return 0, errors.New("计费参数无效")
	}
	if unit == 0 || qty == 0 {
		return 0, nil
	}
	product := new(big.Int).Mul(big.NewInt(unit), big.NewInt(qty))
	product.Mul(product, big.NewInt(multiplierBPS))
	product.Add(product, big.NewInt(9_999))
	product.Quo(product, big.NewInt(10_000))
	if !product.IsInt64() {
		return 0, errors.New("计费金额溢出")
	}
	return product.Int64(), nil
}

// AddInt64 执行带溢出检查的 int64 加法，账户余额与金额汇总禁止静默溢出。
func AddInt64(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, errors.New("金额累加溢出")
	}
	return a + b, nil
}

// SubInt64 执行带溢出检查的 int64 减法。
func SubInt64(a, b int64) (int64, error) {
	if (b > 0 && a < math.MinInt64+b) || (b < 0 && a > math.MaxInt64+b) {
		return 0, errors.New("金额扣减溢出")
	}
	return a - b, nil
}

// AddInt64Checked 依次累加多个金额，任一步溢出即返回错误。
func AddInt64Checked(values ...int64) (int64, error) {
	var total int64
	for _, value := range values {
		next, err := AddInt64(total, value)
		if err != nil {
			return 0, err
		}
		total = next
	}
	return total, nil
}
