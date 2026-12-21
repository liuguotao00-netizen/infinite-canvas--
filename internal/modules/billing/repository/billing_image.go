package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/billingrules"
	"strings"
	"time"

	"gorm.io/gorm"
)

// RecordImageBillingUsage 在媒体落库前固化供应商用量证据。
func (store *Store) RecordImageBillingUsage(orderID string, usage *billingdto.ImageBillingUsage) error {
	if err := billingrules.ValidateUsage(BillingImageUsageProjection(usage)); err != nil {
		return err
	}
	raw, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, strings.TrimSpace(orderID))
		if err != nil {
			return err
		}
		if order.ImageUsageJSON != "" {
			if !bytes.Equal(raw, []byte(order.ImageUsageJSON)) {
				return errors.New("图片用量与已记录用量不一致，需人工核对")
			}
			return nil
		}
		if order.Status != billingdto.BillingStatusReserved && order.Status != billingdto.BillingStatusRunning && order.Status != billingdto.BillingStatusUncertain {
			return errors.New("当前订单状态不允许记录图片用量")
		}
		source := usage.Source
		if source == "" {
			source = "provider"
		}
		return updateBillingOrderState(tx, order, map[string]any{
			"image_usage_json": string(raw),
			"usage_available":  true,
			"usage_source":     source,
			"updated_at":       time.Now().UTC().Format(time.RFC3339),
		})
	})
}
