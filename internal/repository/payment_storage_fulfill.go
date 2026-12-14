package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/model"
)

func GrantStorageFromPaymentTx(tx *gorm.DB, userID string, bytes int64, days int, order *model.PaymentOrder) error {
	if bytes <= 0 || order == nil {
		return nil
	}
	ref := paymentReferenceKey(order.ProviderID, order.MerchantOrderNo)
	now := time.Now().UTC()
	grant := model.UserStorageGrant{
		ID: "sgrant-" + uuid.NewString(), UserID: userID, Source: model.UserStorageGrantSourcePayment,
		Bytes: bytes, DurationDays: days, StartsAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339),
		PaymentOrderID: order.ID, ProductID: order.ProductID, ProductName: order.ProductName, ReferenceKey: ref,
	}
	if days > 0 {
		grant.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
	}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "reference_key"}}, DoNothing: true}).Create(&grant).Error
}

func GrantCreditsTopupFromPaymentTx(tx *gorm.DB, order *model.PaymentOrder, micro int64) error {
	if micro <= 0 || order == nil {
		return nil
	}
	ref := paymentReferenceKey(order.ProviderID, order.MerchantOrderNo)
	_, _, err := GrantCreditsOnceTx(tx, order.UserID, model.CreditLedgerPaymentTopup, micro, ref, order.ProductName, order.ID)
	return err
}

func NormalizePaymentFulfillSnapshot(order *model.PaymentOrder) error {
	if order == nil {
		return nil
	}
	if order.ChargeAmountFen <= 0 || strings.TrimSpace(order.ChargeCurrency) == "" {
		return errors.New("订单缺少实收金额快照")
	}
	return nil
}

// ValidatePaymentFulfillOrder 履约前校验商品快照（对齐影策 CompletePaymentOrder）。
func ValidatePaymentFulfillOrder(order *model.PaymentOrder) error {
	if err := NormalizePaymentFulfillSnapshot(order); err != nil {
		return err
	}
	kind := strings.TrimSpace(order.ProductKind)
	if kind == "" {
		kind = model.ProductKindCredits
	}
	storage := kind == model.ProductKindStorage
	membership := kind == model.ProductKindMembership
	if order.AmountFen <= 0 {
		return errors.New("订单商品金额无效")
	}
	if storage {
		if order.StorageBytes <= 0 {
			return errors.New("订单缺少存储规格")
		}
		return nil
	}
	if !membership {
		micro := order.CreditsMicrocredits
		if micro <= 0 {
			micro = model.CreditsToMicro(order.Credits)
		}
		if micro <= 0 {
			return errors.New("订单缺少积分数")
		}
	}
	return nil
}