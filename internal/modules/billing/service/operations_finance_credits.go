package service

import (
	"math"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminAdjustUserPoolCredits 管理员对指定用户算力池执行正向/负向调账并记录审计：
//   - 拦截 amount == 0 与 amount == math.MinInt64（防取反溢出绕过扣减校验）；
//   - 支持可选幂等键（idempotencyKey / referenceKey）：同键同参数幂等重放不重复入账与审计，同键不同参数返回 409 冲突。
func AdminAdjustUserPoolCredits(store *gorm.DB, lookupUserID func(string) (string, bool, error), actor usersdto.Actor, userID string, pool billingdto.CreditPool, amountMicro int64, note string, idempotencyKey ...string) (AdminCreditAdjustResult, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return AdminCreditAdjustResult{}, err
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return AdminCreditAdjustResult{}, kernel.BadRequest("请填写调账备注")
	}
	switch billingdto.CreditPool(strings.ToLower(strings.TrimSpace(string(pool)))) {
	case "", billingdto.CreditPoolGeneral:
		pool = billingdto.CreditPoolGeneral
	case billingdto.CreditPoolImage:
		pool = billingdto.CreditPoolImage
	case billingdto.CreditPoolVideo:
		pool = billingdto.CreditPoolVideo
	default:
		return AdminCreditAdjustResult{}, kernel.BadRequest("不支持的算力池")
	}
	targetID, ok, err := lookupUserID(strings.TrimSpace(userID))
	if err != nil {
		return AdminCreditAdjustResult{}, err
	}
	if !ok {
		return AdminCreditAdjustResult{}, kernel.NotFound("用户不存在")
	}
	if amountMicro == 0 {
		return AdminCreditAdjustResult{}, kernel.BadRequest("变动数量不能为 0")
	}
	if amountMicro == math.MinInt64 {
		return AdminCreditAdjustResult{}, kernel.BadRequest("变动数量超出允许范围")
	}
	rawKey := ""
	if len(idempotencyKey) > 0 {
		rawKey = strings.TrimSpace(idempotencyKey[0])
	}
	var refKeyPtr *string
	if rawKey != "" {
		refKey := "admin_adjust:" + targetID + ":" + rawKey
		if len(refKey) > 180 {
			return AdminCreditAdjustResult{}, kernel.BadRequest("调账幂等键长度超出上限")
		}
		refKeyPtr = &refKey
	}
	// ID 与 CreatedAt 交由仓储层按账户行锁版本号与 UTC 时间统一生成，保持全账本严格时序守恒。
	entry := billingdto.CreditLedgerEntry{
		UserID: targetID, AccountID: billingdto.PersonalAccountID(targetID),
		Type: billingdto.CreditLedgerAdminAdjust, AmountMicrocredits: amountMicro, Pool: string(pool),
		ReferenceKey: refKeyPtr, Note: note,
	}
	var account *billingdto.CreditAccount
	err = store.Transaction(func(tx *gorm.DB) error {
		locked, lockErr := billingrepository.LockCreditAccountInTx(tx, targetID)
		if lockErr != nil {
			return lockErr
		}
		repo := billingrepository.NewStore(tx)
		if refKeyPtr != nil {
			existing, findErr := repo.GetLedgerEntryByReferenceKey(*refKeyPtr)
			if findErr != nil {
				return findErr
			}
			if existing != nil {
				if existing.UserID != targetID || existing.Pool != string(pool) || existing.AmountMicrocredits != amountMicro {
					return kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, "幂等键已用于不同的调账参数")
				}
				account = locked
				return nil
			}
		}
		if amountMicro > 0 {
			created, addErr := repo.AddPoolAvailableWithLedger(targetID, pool, amountMicro, entry)
			if addErr != nil {
				return addErr
			}
			account = created
		} else {
			consumed, consumeErr := repo.DeductExactPoolCreditsWithLedger(targetID, pool, -amountMicro, entry)
			if consumeErr != nil {
				return consumeErr
			}
			account = consumed
		}
		details := map[string]any{
			"pool": pool, "amountMicrocredits": amountMicro, "note": note,
		}
		if rawKey != "" {
			details["idempotencyKey"] = rawKey
		}
		return audit.AppendAdminAudit(tx, actor.ID, "user.credits.adjust", "user", targetID, "调整算力", details)
	})
	if err != nil {
		return AdminCreditAdjustResult{}, err
	}
	return AdminCreditAdjustResult{
		UserID: targetID, Account: billingrepository.CreditAccountPublic(account),
		Pool: pool, AmountMicrocredits: amountMicro,
	}, nil
}

func requireCreditAdmin(actor usersdto.Actor) error {
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
}
