package repository

import (
	"errors"
	"math/big"
)

func billingCreditAmount(unit, qty, multiplierBPS int64) (int64, error) {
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