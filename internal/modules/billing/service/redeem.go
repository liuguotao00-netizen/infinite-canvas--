package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"

	"strings"
)

const redeemAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

type CreateRedeemBatchRequest struct {
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	Count              int    `json:"count"`
	Note               string `json:"note"`
	OnePerUser         bool   `json:"onePerUser"`
	AllowedCapability  string `json:"allowedCapability"` // "" | image | video
	ExpiresAt          string `json:"expiresAt"`
}

type CreateRedeemBatchResult struct {
	Batch billingdto.RedeemBatch `json:"batch"`
	Codes []string               `json:"codes"`
}

// AdminRedeemBatchList 管理端兑换码批次列表。
type AdminRedeemBatchList struct {
	Items []billingdto.RedeemBatch `json:"items"`
}

// RedeemCodeResult 兑换码兑换结果（额度统一为整数 microcredits）。
type RedeemCodeResult struct {
	AmountMicrocredits int64                          `json:"amountMicrocredits"`
	Pool               billingdto.CreditPool          `json:"pool"`
	Account            billingdto.CreditAccountPublic `json:"account"`
}

func GenerateRedeemCodePlain() (string, error) {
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

func HashRedeemCode(plain string) string {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(plain), "-", ""))
	sum := sha256.Sum256([]byte("mfn-redeem:" + normalized))
	return hex.EncodeToString(sum[:])
}
