package service

import (
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"

	audit "mfncanvas/internal/platform/audit"

	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"

	usersdto "mfncanvas/internal/modules/users/dto"
)

func (svc Refunds) AdminBillingAutoRefundSetting(actor usersdto.Actor) (RefundSetting, error) {
	store := svc.store
	if actor.Role != "admin" {
		return RefundSetting{}, kernel.Forbidden("权限不足")
	}
	setting, err := loadBillingAutoRefundSetting(store)
	return RefundSetting{Enabled: setting.Enabled, UpdatedAt: setting.UpdatedAt}, err
}

func (svc Refunds) UpdateAdminBillingAutoRefundSetting(actor usersdto.Actor, enabled bool) (RefundSetting, error) {
	store := svc.store
	if actor.Role != "admin" {
		return RefundSetting{}, kernel.Forbidden("权限不足")
	}
	summary := "关闭冻结积分自动退回"
	if enabled {
		summary = "开启冻结积分自动退回"
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := saveBillingAutoRefundSetting(tx, billingdto.BillingAutoRefundSetting{Enabled: enabled}); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "billing_auto_refund.update", "system_setting", settingssvc.AutoRefund, summary, map[string]any{"enabled": enabled})
	}); err != nil {
		return RefundSetting{}, err
	}
	if enabled {
		svc.requestScan()
	}
	setting, err := loadBillingAutoRefundSetting(store)
	return RefundSetting{Enabled: setting.Enabled, UpdatedAt: setting.UpdatedAt}, err
}

type RefundSetting struct {
	Enabled   bool   `json:"enabled"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}
