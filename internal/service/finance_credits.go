package service

import (
	"errors"
	"mfncanvas/internal/service/audit"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func ResolveConsumePool(capability string) model.CreditPool {
	switch strings.ToLower(strings.TrimSpace(capability)) {
	case "image":
		return model.CreditPoolImage
	case "video":
		return model.CreditPoolVideo
	default:
		return model.CreditPoolGeneral
	}
}

func poolInsufficientMessage(pool model.CreditPool) string {
	switch pool {
	case model.CreditPoolImage:
		return "图片算力不足"
	case model.CreditPoolVideo:
		return "视频算力不足"
	default:
		return "算力点不足"
	}
}

func deltaCreditsToMicro(credits float64) int64 {
	if credits == 0 {
		return 0
	}
	sign := int64(1)
	abs := credits
	if credits < 0 {
		sign = -1
		abs = -credits
	}
	return sign * model.CreditsToMicro(abs)
}

// AdminCreditAdjustResult 管理员调整用户算力池结果。
type AdminCreditAdjustResult struct {
	UserID             string                    `json:"userId"`
	Account            model.CreditAccountPublic `json:"account"`
	Pool               model.CreditPool          `json:"pool"`
	AmountMicrocredits int64                     `json:"amountMicrocredits"`
}

func AdminAdjustUserPoolCredits(actor model.AuthUser, userID string, pool model.CreditPool, deltaCredits float64, amountMicro *int64, note string) (AdminCreditAdjustResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminCreditAdjustResult{}, err
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return AdminCreditAdjustResult{}, errors.New("请填写调账备注")
	}
	switch model.CreditPool(strings.ToLower(strings.TrimSpace(string(pool)))) {
	case "", model.CreditPoolGeneral:
		pool = model.CreditPoolGeneral
	case model.CreditPoolImage:
		pool = model.CreditPoolImage
	case model.CreditPoolVideo:
		pool = model.CreditPoolVideo
	default:
		return AdminCreditAdjustResult{}, errors.New("不支持的算力池")
	}
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return AdminCreditAdjustResult{}, err
	}
	if !ok {
		return AdminCreditAdjustResult{}, errors.New("用户不存在")
	}
	micro := deltaCreditsToMicro(deltaCredits)
	if amountMicro != nil {
		micro = *amountMicro
	}
	if micro == 0 {
		return AdminCreditAdjustResult{}, errors.New("变动数量不能为 0")
	}
	var account *model.CreditAccount
	if micro >= 0 {
		account, err = repository.AddPoolAvailable(user.ID, pool, micro)
		if err != nil {
			return AdminCreditAdjustResult{}, err
		}
		entry := model.CreditLedgerEntry{
			ID: newID("credit"), UserID: user.ID, AccountID: model.PersonalAccountID(user.ID),
			Type: model.CreditLedgerAdminAdjust, AmountMicrocredits: micro, Pool: string(pool), Note: note, CreatedAt: now(),
		}
		model.FillCreditLedger(&entry, account, micro, 0)
		_, _ = repository.SaveCreditLedgerEntry(entry)
	} else {
		entry := model.CreditLedgerEntry{
			ID: newID("credit"), UserID: user.ID, AccountID: model.PersonalAccountID(user.ID),
			Type: model.CreditLedgerAdminAdjust, AmountMicrocredits: micro, Pool: string(pool), Note: note, CreatedAt: now(),
		}
		account, err = repository.ConsumePoolCreditsWithLedger(user.ID, pool, -micro, entry)
		if err != nil {
			if errors.Is(err, repository.ErrInsufficientPoolCredits) {
				return AdminCreditAdjustResult{}, storageCapacityError{message: poolInsufficientMessage(pool), code: "insufficient_pool_credits"}
			}
			return AdminCreditAdjustResult{}, err
		}
	}
	_ = audit.AppendAdminAudit(actor.ID, "user.credits.adjust", "user", user.ID, "调整算力", map[string]any{
		"pool": pool, "deltaCredits": deltaCredits, "amountMicrocredits": micro, "note": note,
	})
	return AdminCreditAdjustResult{
		UserID: user.ID, Account: repository.CreditAccountPublic(account),
		Pool: pool, AmountMicrocredits: micro,
	}, nil
}
