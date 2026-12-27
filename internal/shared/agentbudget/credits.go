package agentbudget

import (
	"math"
	"strconv"
	"strings"
)

const (
	// CreditScale 与 billing microcredits 一致：1 积分 = 1_000_000 microcredits。
	CreditScale int64 = 1_000_000
	// DefaultMaxCredits 是 Agent 单轮默认积分上限（与前端默认值一致）。
	DefaultMaxCredits = 200
	// DefaultMaxCreditsMicrocredits 是会话/轮次默认积分上限的微积分表示（200 积分）。
	DefaultMaxCreditsMicrocredits int64 = DefaultMaxCredits * CreditScale
	// MaxCredits 与 Agent Run 请求规范化上限一致，避免异常大数造成溢出或越界授权。
	MaxCredits = 1_000_000
)

// CreditsToMicrocredits 将积分浮点值转换为整数微积分。
// 浮点仅用于传输，必须校验有限值、范围、最多 6 位小数与 int64 溢出，禁止静默四舍五入。
func CreditsToMicrocredits(credits float64) (int64, error) {
	if math.IsNaN(credits) || math.IsInf(credits, 0) {
		return 0, errInvalidCredits("积分预算必须是有限数值")
	}
	if credits < 0 {
		return 0, errInvalidCredits("积分预算不能为负数")
	}
	if credits > MaxCredits {
		return 0, errInvalidCredits("积分预算超出允许范围")
	}
	text := strconv.FormatFloat(credits, 'f', -1, 64)
	wholePart, fracPart, _ := strings.Cut(text, ".")
	if len(fracPart) > 6 {
		return 0, errInvalidCredits("积分预算最多支持 6 位小数")
	}
	whole, err := strconv.ParseInt(wholePart, 10, 64)
	if err != nil || whole < 0 {
		return 0, errInvalidCredits("积分预算格式无效")
	}
	frac := int64(0)
	if fracPart != "" {
		padded := fracPart + strings.Repeat("0", 6-len(fracPart))
		parsed, parseErr := strconv.ParseInt(padded, 10, 64)
		if parseErr != nil {
			return 0, errInvalidCredits("积分预算格式无效")
		}
		frac = parsed
	}
	if whole > math.MaxInt64/CreditScale {
		return 0, errInvalidCredits("积分预算超出可表示范围")
	}
	micro := whole * CreditScale
	if micro > math.MaxInt64-frac {
		return 0, errInvalidCredits("积分预算超出可表示范围")
	}
	return micro + frac, nil
}

type invalidCreditsError struct{ message string }

func (e *invalidCreditsError) Error() string { return e.message }
func errInvalidCredits(message string) error { return &invalidCreditsError{message: message} }
