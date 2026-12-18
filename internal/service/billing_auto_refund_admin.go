package service

import (
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/service/audit"
)

func AdminBillingAutoRefundSetting(actor model.AuthUser) (model.BillingAutoRefundSetting, error) {
	if err := requireAdminAuth(actor); err != nil {
		return model.BillingAutoRefundSetting{}, err
	}
	return repository.GetBillingAutoRefundSetting()
}

func UpdateAdminBillingAutoRefundSetting(actor model.AuthUser, enabled bool) (model.BillingAutoRefundSetting, error) {
	if err := requireAdminAuth(actor); err != nil {
		return model.BillingAutoRefundSetting{}, err
	}
	if err := repository.SaveBillingAutoRefundSetting(model.BillingAutoRefundSetting{Enabled: enabled}); err != nil {
		return model.BillingAutoRefundSetting{}, err
	}
	summary := "关闭冻结积分自动退回"
	if enabled {
		summary = "开启冻结积分自动退回"
	}
	_ = audit.AppendAdminAudit(actor.ID, "billing_auto_refund.update", "system_setting", string(model.SettingKeyBillingAutoRefund), summary, map[string]any{"enabled": enabled})
	if enabled {
		RunBillingAutoRefundNow()
	}
	return repository.GetBillingAutoRefundSetting()
}

func BillingAutoRefundEnabled() (bool, error) {
	setting, err := repository.GetBillingAutoRefundSetting()
	if err != nil {
		return false, err
	}
	return setting.Enabled, nil
}
