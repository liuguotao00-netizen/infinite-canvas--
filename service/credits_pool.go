package service

import (
	"errors"
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"
)

// ConsumeUserCreditsFromPool 三池即时扣减（lot FIFO + preferred→general）。
func ConsumeUserCreditsFromPool(userID string, pool model.CreditPool, modelName string, credits float64, task ...any) error {
	credits = normalizeCredits(credits)
	var workflowTask any
	if len(task) > 0 {
		workflowTask = task[0]
	}
	if credits <= 0 {
		if workflowTask != nil {
			return repository.CreateRecord(workflowTask)
		}
		return nil
	}
	micro := model.CreditsToMicro(credits)
	preferred := pool
	if preferred == "" {
		preferred = model.CreditPoolGeneral
	}
	account, err := repository.ConsumePoolCreditsAtomic(userID, preferred, micro)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientPoolCredits) {
			return storageCapacityError{message: poolInsufficientMessage(preferred), code: "insufficient_pool_credits"}
		}
		return err
	}
	_ = repository.SyncUserCreditsDisplayFromAccount(userID, account)
	total := account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
	_, err = repository.SaveCreditLog(model.CreditLog{
		ID: newID("credit"), UserID: userID, Type: model.CreditLogTypeAIConsume,
		Amount: -credits, AmountMicrocredits: -micro,
		Balance: model.MicroToCredits(total), BalanceMicrocredits: total,
		Pool: string(preferred), Remark: "调用模型 " + modelName, CreatedAt: now(),
	})
	if err != nil {
		return err
	}
	if workflowTask != nil {
		return repository.CreateRecord(workflowTask)
	}
	return nil
}

func ReserveUserCredits(userID string, pool model.CreditPool, credits float64) (string, error) {
	credits = normalizeCredits(credits)
	if credits <= 0 {
		return "", nil
	}
	rsv, err := repository.ReservePoolCredits(userID, pool, model.CreditsToMicro(credits))
	if errors.Is(err, repository.ErrInsufficientPoolCredits) {
		return "", storageCapacityError{message: poolInsufficientMessage(pool), code: "insufficient_pool_credits"}
	}
	return rsv, err
}

func SettleUserCredits(reservationID string, actualCredits float64) error {
	return repository.SettlePoolReservation(reservationID, model.CreditsToMicro(normalizeCredits(actualCredits)))
}

func ReleaseUserCredits(reservationID string) error {
	return repository.ReleasePoolReservation(reservationID)
}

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

func AdminAdjustUserPoolCredits(actor model.AuthUser, userID string, pool model.CreditPool, deltaCredits float64, note string) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, errors.New("请填写调账备注")
	}
	if pool == "" {
		pool = model.CreditPoolGeneral
	}
	// 管理调账仅允许 general（计划硬约束）；专用池用兑换码。
	if pool != model.CreditPoolGeneral {
		return nil, errors.New("管理员调账仅支持通用算力池")
	}
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("用户不存在")
	}
	micro := deltaCreditsToMicro(deltaCredits)
	var account *model.CreditAccount
	if micro >= 0 {
		lot := model.CreditLot{
			ID: newID("lot"), Source: model.CreditLotSourceAdminAdjust, Pool: string(pool),
			AmountMicrocredits: micro, RemainingMicrocredits: micro,
			Amount: deltaCredits, Remaining: deltaCredits, CreatedAt: now(),
		}
		account, err = repository.AddPoolAvailable(user.ID, pool, micro, lot)
		if err != nil {
			return nil, err
		}
	} else {
		account, err = repository.ConsumePoolCreditsAtomic(user.ID, pool, -micro)
		if err != nil {
			if errors.Is(err, repository.ErrInsufficientPoolCredits) {
				return nil, storageCapacityError{message: poolInsufficientMessage(pool), code: "insufficient_pool_credits"}
			}
			return nil, err
		}
	}
	_ = repository.SyncUserCreditsDisplayFromAccount(user.ID, account)
	_, _ = repository.SaveCreditLog(model.CreditLog{
		ID: newID("credit"), UserID: user.ID, Type: model.CreditLogTypeAdminAdjust,
		Amount: deltaCredits, AmountMicrocredits: micro,
		Balance:             model.MicroToCredits(account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits),
		BalanceMicrocredits: account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits,
		Pool:                string(pool), Remark: note, CreatedAt: now(),
	})
	_ = AppendAdminAudit(actor.ID, "user.credits.adjust", "user", user.ID, "调整算力", map[string]any{
		"pool": pool, "deltaCredits": deltaCredits, "note": note,
	})
	return map[string]any{"userId": user.ID, "account": repository.CreditAccountPublic(account)}, nil
}
