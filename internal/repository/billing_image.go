package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/imagebilling"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// RecordImageBillingUsage 在媒体落库前固化供应商用量证据。
func RecordImageBillingUsage(orderID string, usage *model.ImageBillingUsage) error {
	if err := imagebilling.ValidateUsage(usage); err != nil {
		return err
	}
	raw, err := json.Marshal(usage)
	if err != nil {
		return err
	}
	db, err := DB()
	if err != nil {
		return err
	}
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
		if order.Status != model.BillingStatusReserved && order.Status != model.BillingStatusRunning && order.Status != model.BillingStatusUncertain {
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