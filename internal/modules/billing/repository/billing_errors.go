package repository

import (
	"errors"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/kernel"
)

var (
	ErrRedeemInvalid   = errors.New("兑换码无效")
	ErrRedeemUsed      = errors.New("兑换码已被使用")
	ErrRedeemExpired   = errors.New("兑换码已过期")
	ErrRedeemBatchOnce = errors.New("该批次每位用户仅可兑换一次")

	errInsufficientPoolCredits = errors.New("对应算力池余额不足")
)

// insufficientPoolCreditsError 在仓储层统一构造可直接映射为 HTTP 业务错误的余额不足错误，
// 同时通过 Cause 保留内部原因供 errors.Is/诊断使用。
// 仓储层禁止直接返回裸 errInsufficientPoolCredits，避免调用方遗漏映射后变成 HTTP 500。
func insufficientPoolCreditsError(pool billingdto.CreditPool) error {
	normalized := NormalizePool(string(pool))
	return kernel.NewBusinessErrorWithCause(
		kernel.ReasonInsufficientPoolCredits,
		billingdto.PoolInsufficientMessage(normalized),
		errInsufficientPoolCredits,
	)
}
