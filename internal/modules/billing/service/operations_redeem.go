package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
)

func AdminCreateRedeemBatch(store *gorm.DB, actor usersdto.Actor, req CreateRedeemBatchRequest) (*CreateRedeemBatchResult, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return nil, err
	}
	micro := req.AmountMicrocredits
	if micro <= 0 {
		return nil, kernel.BadRequest("兑换额度必须大于 0")
	}
	if micro > MaxTopupCreditsMicrocredits {
		return nil, kernel.BadRequest("兑换额度超出上限")
	}
	if req.Count <= 0 || req.Count > 5000 {
		return nil, kernel.BadRequest("兑换码数量须在 1-5000")
	}
	cap := strings.ToLower(strings.TrimSpace(req.AllowedCapability))
	if cap != "" && cap != "image" && cap != "video" {
		return nil, kernel.BadRequest("allowedCapability 仅支持 image/video")
	}
	now := time.Now().UTC()
	expiresAt := strings.TrimSpace(req.ExpiresAt)
	if expiresAt != "" {
		parsedExp, err := time.Parse(time.RFC3339, expiresAt)
		if err != nil {
			return nil, kernel.BadRequest("过期时间格式无效，请使用 RFC3339 格式")
		}
		expiresAt = parsedExp.UTC().Format(time.RFC3339)
	}
	batch := billingdto.RedeemBatch{
		ID: kernel.PrefixedID("rdb"), AmountMicrocredits: micro, Count: req.Count,
		Note: truncateRedeemNote(req.Note), OnePerUser: req.OnePerUser,
		AllowedCapability: cap, CreatedBy: actor.ID, ExpiresAt: expiresAt,
		CreatedAt: now.Format(time.RFC3339),
	}
	plainCodes := make([]string, 0, req.Count)
	codes := make([]billingmodel.RedeemCode, 0, req.Count)
	for i := 0; i < req.Count; i++ {
		plain, err := GenerateRedeemCodePlain()
		if err != nil {
			return nil, err
		}
		hash := HashRedeemCode(plain)
		suffix := plain
		if len(suffix) > 4 {
			suffix = suffix[len(suffix)-4:]
		}
		codes = append(codes, billingmodel.RedeemCode{
			ID: kernel.PrefixedID("rdc"), BatchID: batch.ID, CodeHash: hash, CodeSuffix: suffix,
			AmountMicrocredits: micro, Status: billingdto.RedeemCodeUnused,
			ExpiresAt: batch.ExpiresAt, CreatedAt: batch.CreatedAt,
		})
		plainCodes = append(plainCodes, plain)
	}
	cipher, err := json.Marshal(plainCodes)
	if err != nil {
		return nil, err
	}
	encrypted, err := secret.EncryptFor(secret.DomainBillingRedeemCodes, string(cipher))
	if err != nil {
		return nil, err
	}
	batch.CodesCipher = encrypted
	var result *CreateRedeemBatchResult
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := billingrepository.NewStore(tx).CreateRedeemBatch(&batch, codes); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "redeem_batch.create", "redeem_batch", batch.ID, "创建兑换码批次", map[string]any{
			"count": req.Count, "amountMicrocredits": micro,
		}); err != nil {
			return err
		}
		batch.CodesCipher = ""
		batch.AvailableCount = req.Count
		result = &CreateRedeemBatchResult{Batch: batch, Codes: plainCodes}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func AdminListRedeemBatches(store *gorm.DB, actor usersdto.Actor) (AdminRedeemBatchList, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return AdminRedeemBatchList{}, err
	}
	items, err := billingrepository.NewStore(store).ListRedeemBatches(200)
	if err != nil {
		return AdminRedeemBatchList{}, err
	}
	for i := range items {
		items[i].CodesCipher = ""
	}
	return AdminRedeemBatchList{Items: items}, nil
}

func AdminDisableRedeemBatch(store *gorm.DB, actor usersdto.Actor, batchID string) error {
	if err := requireCreditAdmin(actor); err != nil {
		return err
	}
	return store.Transaction(func(tx *gorm.DB) error {
		if err := billingrepository.NewStore(tx).DisableRedeemBatch(batchID); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "redeem_batch.disable", "redeem_batch", batchID, "作废兑换码批次", nil)
	})
}

func ApplyRedeemCode(store *gorm.DB, actor usersdto.Actor, plainCode, clientIP string) (RedeemCodeResult, error) {
	if actor.ID == "" {
		return RedeemCodeResult{}, kernel.Unauthorized(kernel.MsgLoginRequired)
	}
	plain := strings.ToUpper(strings.TrimSpace(plainCode))
	plain = strings.ReplaceAll(plain, "-", "")
	if plain == "" {
		return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemInvalid, "请输入兑换码")
	}
	hash := HashRedeemCode(plain)
	preview, err := billingrepository.NewStore(store).GetRedeemCodeByHash(hash)
	if err != nil {
		return RedeemCodeResult{}, err
	}
	if preview == nil {
		return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemInvalid, billingrepository.ErrRedeemInvalid.Error())
	}
	// 必须严格 fail-closed：批次查询报错或批次不存在时严禁继续核销，避免绕过 OnePerUser 或错充通用池。
	batch, err := billingrepository.NewStore(store).GetRedeemBatchByID(preview.BatchID)
	if err != nil {
		return RedeemCodeResult{}, err
	}
	if batch == nil {
		return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemInvalid, billingrepository.ErrRedeemInvalid.Error())
	}
	batchOnePerUser := batch.OnePerUser
	now := time.Now().UTC()
	if expRaw := strings.TrimSpace(batch.ExpiresAt); expRaw != "" {
		exp, parseErr := time.Parse(time.RFC3339, expRaw)
		if parseErr != nil {
			return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemInvalid, billingrepository.ErrRedeemInvalid.Error())
		}
		if !exp.After(now) {
			return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemExpired, billingrepository.ErrRedeemExpired.Error())
		}
	}
	pool := billingdto.CreditPoolGeneral
	switch batch.AllowedCapability {
	case "image":
		pool = billingdto.CreditPoolImage
	case "video":
		pool = billingdto.CreditPoolVideo
	}
	entry := billingdto.CreditLedgerEntry{
		UserID: actor.ID, Type: billingdto.CreditLedgerRedeem,
		Pool: string(pool), RedeemCodeID: preview.ID, Note: "兑换码兑换",
	}
	code, account, err := billingrepository.NewStore(store).RedeemCodeAtomic(hash, actor.ID, clientIP, batchOnePerUser, preview.BatchID, now, pool, entry)
	if err != nil {
		switch {
		case errors.Is(err, billingrepository.ErrRedeemUsed):
			return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemUsed, err.Error())
		case errors.Is(err, billingrepository.ErrRedeemExpired):
			return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemExpired, err.Error())
		case errors.Is(err, billingrepository.ErrRedeemBatchOnce):
			return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemBatchOnce, err.Error())
		case errors.Is(err, billingrepository.ErrRedeemInvalid):
			return RedeemCodeResult{}, kernel.NewBusinessError(kernel.ReasonRedeemInvalid, err.Error())
		default:
			return RedeemCodeResult{}, err
		}
	}
	return RedeemCodeResult{
		AmountMicrocredits: code.AmountMicrocredits,
		Pool:               pool,
		Account:            billingrepository.CreditAccountPublic(account),
	}, nil
}

func truncateRedeemNote(note string) string {
	value := strings.TrimSpace(note)
	chars := []rune(value)
	if len(chars) > 500 {
		return string(chars[:500])
	}
	return value
}
