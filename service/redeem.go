package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"mfncanvas/model"
	"mfncanvas/repository"
)

const redeemAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type CreateRedeemBatchRequest struct {
	AmountCredits     float64 `json:"amountCredits"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Count             int     `json:"count"`
	Note              string  `json:"note"`
	OnePerUser        bool    `json:"onePerUser"`
	AllowedCapability string  `json:"allowedCapability"` // "" | image | video
	ExpiresAt         string  `json:"expiresAt"`
}

type CreateRedeemBatchResult struct {
	Batch model.RedeemBatch `json:"batch"`
	Codes []string          `json:"codes"`
}

func AdminCreateRedeemBatch(actor model.AuthUser, req CreateRedeemBatchRequest) (*CreateRedeemBatchResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	micro := req.AmountMicrocredits
	if micro <= 0 {
		micro = model.CreditsToMicro(req.AmountCredits)
	}
	if micro <= 0 {
		return nil, errors.New("兑换额度必须大于 0")
	}
	if req.Count <= 0 || req.Count > 5000 {
		return nil, errors.New("兑换码数量须在 1-5000")
	}
	cap := strings.ToLower(strings.TrimSpace(req.AllowedCapability))
	if cap != "" && cap != "image" && cap != "video" {
		return nil, errors.New("allowedCapability 仅支持 image/video")
	}
	now := time.Now().UTC()
	batch := model.RedeemBatch{
		ID: newID("rdb"), AmountMicrocredits: micro, Count: req.Count,
		Note: truncateRunes(strings.TrimSpace(req.Note), 500), OnePerUser: req.OnePerUser,
		AllowedCapability: cap, CreatedBy: actor.ID, ExpiresAt: strings.TrimSpace(req.ExpiresAt),
		CreatedAt: now.Format(time.RFC3339),
	}
	plainCodes := make([]string, 0, req.Count)
	codes := make([]model.RedeemCode, 0, req.Count)
	for i := 0; i < req.Count; i++ {
		plain, err := generateRedeemCodePlain()
		if err != nil {
			return nil, err
		}
		hash := hashRedeemCode(plain)
		suffix := plain
		if len(suffix) > 4 {
			suffix = suffix[len(suffix)-4:]
		}
		codes = append(codes, model.RedeemCode{
			ID: newID("rdc"), BatchID: batch.ID, CodeHash: hash, CodeSuffix: suffix,
			AmountMicrocredits: micro, Status: model.RedeemCodeUnused,
			ExpiresAt: batch.ExpiresAt, CreatedAt: batch.CreatedAt,
		})
		plainCodes = append(plainCodes, plain)
	}
	cipher, _ := json.Marshal(plainCodes)
	batch.CodesCipher = string(cipher)
	if err := repository.CreateRedeemBatch(&batch, codes); err != nil {
		return nil, err
	}
	_ = AppendAdminAudit(actor.ID, "redeem_batch.create", "redeem_batch", batch.ID, "创建兑换码批次", map[string]any{
		"count": req.Count, "amountMicrocredits": micro,
	})
	batch.CodesCipher = ""
	batch.AvailableCount = req.Count
	return &CreateRedeemBatchResult{Batch: batch, Codes: plainCodes}, nil
}

func AdminListRedeemBatches(actor model.AuthUser) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	items, err := repository.ListRedeemBatches(200)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].CodesCipher = ""
	}
	return map[string]any{"items": items}, nil
}

func AdminDisableRedeemBatch(actor model.AuthUser, batchID string) error {
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	if err := repository.DisableRedeemBatch(batchID); err != nil {
		return err
	}
	_ = AppendAdminAudit(actor.ID, "redeem_batch.disable", "redeem_batch", batchID, "作废兑换码批次", nil)
	return nil
}

func RedeemCode(actor model.AuthUser, plainCode, clientIP string) (map[string]any, error) {
	if actor.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	plain := strings.ToUpper(strings.TrimSpace(plainCode))
	plain = strings.ReplaceAll(plain, "-", "")
	if plain == "" {
		return nil, storageCapacityError{message: "请输入兑换码", code: "redeem_invalid"}
	}
	hash := hashRedeemCode(plain)
	preview, err := repository.GetRedeemCodeByHash(hash)
	if err != nil {
		return nil, err
	}
	if preview == nil {
		return nil, storageCapacityError{message: repository.ErrRedeemInvalid.Error(), code: "redeem_invalid"}
	}
	batch, _ := repository.GetRedeemBatchByID(preview.BatchID)
	batchOnePerUser := batch != nil && batch.OnePerUser
	now := time.Now().UTC()
	code, err := repository.RedeemCodeAtomic(hash, actor.ID, clientIP, batchOnePerUser, preview.BatchID, now)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrRedeemUsed):
			return nil, storageCapacityError{message: err.Error(), code: "redeem_used"}
		case errors.Is(err, repository.ErrRedeemExpired):
			return nil, storageCapacityError{message: err.Error(), code: "redeem_expired"}
		case errors.Is(err, repository.ErrRedeemBatchOnce):
			return nil, storageCapacityError{message: err.Error(), code: "redeem_batch_once"}
		case errors.Is(err, repository.ErrRedeemInvalid):
			return nil, storageCapacityError{message: err.Error(), code: "redeem_invalid"}
		default:
			return nil, err
		}
	}
	pool := model.CreditPoolGeneral
	if batch != nil {
		switch batch.AllowedCapability {
		case "image":
			pool = model.CreditPoolImage
		case "video":
			pool = model.CreditPoolVideo
		}
	}
	lot := model.CreditLot{
		ID: newID("lot"), UserID: actor.ID, Pool: string(pool),
		Source: model.CreditLotSourceRedeem, SourceID: code.ID,
		AmountMicrocredits: code.AmountMicrocredits, RemainingMicrocredits: code.AmountMicrocredits,
		Amount: model.MicroToCredits(code.AmountMicrocredits), Remaining: model.MicroToCredits(code.AmountMicrocredits),
		CreatedAt: now.Format(time.RFC3339),
	}
	account, err := repository.AddPoolAvailable(actor.ID, pool, code.AmountMicrocredits, lot)
	if err != nil {
		return nil, err
	}
	_, _ = repository.SaveCreditLog(model.CreditLog{
		ID: newID("credit"), UserID: actor.ID, Type: model.CreditLogTypeRedeem,
		Amount: model.MicroToCredits(code.AmountMicrocredits), AmountMicrocredits: code.AmountMicrocredits,
		Balance: model.MicroToCredits(account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits),
		BalanceMicrocredits: account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits,
		Pool: string(pool), RelatedID: code.ID, Remark: "兑换码兑换", CreatedAt: now.Format(time.RFC3339),
	})
	_ = syncUserCreditsDisplay(actor.ID, account)
	return map[string]any{
		"amountMicrocredits": code.AmountMicrocredits,
		"amountCredits":      model.MicroToCredits(code.AmountMicrocredits),
		"pool":               pool,
		"account":            repository.CreditAccountPublic(account),
	}, nil
}

func generateRedeemCodePlain() (string, error) {
	parts := make([]byte, 16)
	for i := range parts {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(redeemAlphabet))))
		if err != nil {
			return "", err
		}
		parts[i] = redeemAlphabet[n.Int64()]
	}
	return fmt.Sprintf("%s-%s-%s-%s", parts[0:4], parts[4:8], parts[8:12], parts[12:16]), nil
}

func hashRedeemCode(plain string) string {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(plain), "-", ""))
	sum := sha256.Sum256([]byte("mfn-redeem:" + normalized))
	return hex.EncodeToString(sum[:])
}

func syncUserCreditsDisplay(userID string, account *model.CreditAccount) error {
	if account == nil {
		return nil
	}
	total := account.AvailableMicrocredits + account.ImageAvailableMicrocredits + account.VideoAvailableMicrocredits
	db, err := repository.DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"credits":    model.MicroToCredits(total),
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}
