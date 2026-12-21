package service

import (
	"errors"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

func AdminAdjustUserPoolCredits(store *gorm.DB, lookupUserID func(string) (string, bool, error), actor usersdto.Actor, userID string, pool billingdto.CreditPool, amountMicro int64, note string) (AdminCreditAdjustResult, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return AdminCreditAdjustResult{}, err
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return AdminCreditAdjustResult{}, errors.New("请填写调账备注")
	}
	switch billingdto.CreditPool(strings.ToLower(strings.TrimSpace(string(pool)))) {
	case "", billingdto.CreditPoolGeneral:
		pool = billingdto.CreditPoolGeneral
	case billingdto.CreditPoolImage:
		pool = billingdto.CreditPoolImage
	case billingdto.CreditPoolVideo:
		pool = billingdto.CreditPoolVideo
	default:
		return AdminCreditAdjustResult{}, errors.New("不支持的算力池")
	}
	targetID, ok, err := lookupUserID(strings.TrimSpace(userID))
	if err != nil {
		return AdminCreditAdjustResult{}, err
	}
	if !ok {
		return AdminCreditAdjustResult{}, errors.New("用户不存在")
	}
	if amountMicro == 0 {
		return AdminCreditAdjustResult{}, errors.New("变动数量不能为 0")
	}
	entry := billingdto.CreditLedgerEntry{
		ID: kernel.PrefixedID("credit"), UserID: targetID, AccountID: billingdto.PersonalAccountID(targetID),
		Type: billingdto.CreditLedgerAdminAdjust, AmountMicrocredits: amountMicro, Pool: string(pool), Note: note, CreatedAt: kernel.Now(),
	}
	var account *billingdto.CreditAccount
	err = store.Transaction(func(tx *gorm.DB) error {
		repo := billingrepository.NewStore(tx)
		if amountMicro > 0 {
			created, addErr := repo.AddPoolAvailableWithLedger(targetID, pool, amountMicro, entry)
			if addErr != nil {
				return addErr
			}
			account = created
		} else {
			consumed, consumeErr := repo.ConsumePoolCreditsWithLedger(targetID, pool, -amountMicro, entry)
			if consumeErr != nil {
				return consumeErr
			}
			account = consumed
		}
		return audit.AppendAdminAudit(tx, actor.ID, "user.credits.adjust", "user", targetID, "调整算力", map[string]any{
			"pool": pool, "amountMicrocredits": amountMicro, "note": note,
		})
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
