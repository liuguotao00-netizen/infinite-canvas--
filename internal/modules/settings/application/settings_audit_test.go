package application

import (
	"errors"
	"net/http"
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

func assertMissingActorForbidden(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected 403 error for missing actorID, got nil", name)
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("%s: expected *kernel.AppError, got %T: %v", name, err, err)
	}
	if appErr.Reason != kernel.ReasonForbidden || kernel.StatusForReason(appErr.Reason) != http.StatusForbidden {
		t.Fatalf("%s: reason=%q status=%d, want 403 forbidden", name, appErr.Reason, kernel.StatusForReason(appErr.Reason))
	}
}

func TestSettingsSaveWritesAdminAuditInSameTransaction(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	if _, err := svc.SaveAdminSiteSettings("admin-1", settingsdto.PublicSiteSetting{
		HomeBanners: []settingsdto.SiteHomeBanner{{ImageURL: "https://img.example/a.png", Enabled: true}},
	}); err != nil {
		t.Fatalf("save site settings: %v", err)
	}
	var events []audit.AdminAuditEvent
	if err := db.Order("created_at asc").Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("audit events = %d, want 1: %#v", len(events), events)
	}
	if events[0].ActorUserID != "admin-1" || events[0].Action != "settings.site.update" || events[0].TargetType != "system_setting" {
		t.Fatalf("unexpected audit event: %#v", events[0])
	}

	// 校验失败的事务不得留下审计事件。
	if _, err := svc.SaveAdminPaymentSettings("admin-1", settingsdto.PrivatePaymentSetting{UsdCnyRate: "bad"}); err == nil {
		t.Fatal("invalid payment settings should fail")
	}
	var count int64
	if err := db.Model(&audit.AdminAuditEvent{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("failed save wrote audit row: count=%d", count)
	}

	// runtime policy 重置写独立 action 审计。
	if _, err := svc.ResetAdminRuntimePolicy("admin-2"); err != nil {
		t.Fatalf("reset runtime policy: %v", err)
	}
	if err := db.Model(&audit.AdminAuditEvent{}).Where("actor_user_id = ? AND action = ?", "admin-2", "settings.runtime_policy.reset").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("runtime policy reset audit count=%d", count)
	}
}

func TestAllAdminSettingsWriteOperationsRequireActorAndWriteAudit(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	enabled := true
	validBasic := settingsdto.AdminBasicSettingsPayload{
		APILog: settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Enabled: &enabled, Cron: "0 3 * * *", RetentionDays: 14}},
	}
	validPayment := settingsdto.PrivatePaymentSetting{DefaultCurrency: "CNY", UsdCnyRate: "7.2"}
	validSms := settingsdto.AdminSmsSettingsPayload{Enabled: true, Sms: settingsdto.SmsAuthSetting{Provider: "aliyun"}}

	// 1. 全部管理端写操作在 actorID 为空或空白时必须返回 403 且绝不写入审计。
	for _, emptyActor := range []string{"", "   "} {
		_, err := svc.SaveAdminSiteSettings(emptyActor, settingsdto.PublicSiteSetting{})
		assertMissingActorForbidden(t, "SaveAdminSiteSettings", err)
		_, err = svc.SaveAdminPublicSettings(emptyActor, settingsdto.AdminPublicSettingsPayload{})
		assertMissingActorForbidden(t, "SaveAdminPublicSettings", err)
		_, err = svc.SaveAdminBasicSettings(emptyActor, validBasic)
		assertMissingActorForbidden(t, "SaveAdminBasicSettings", err)
		_, err = svc.SaveAdminSmsSettings(emptyActor, validSms)
		assertMissingActorForbidden(t, "SaveAdminSmsSettings", err)
		_, err = svc.SaveAdminPaymentSettings(emptyActor, validPayment)
		assertMissingActorForbidden(t, "SaveAdminPaymentSettings", err)
		_, err = svc.SaveAdminRuntimePolicy(emptyActor, settingsdto.RuntimePolicySetting{})
		assertMissingActorForbidden(t, "SaveAdminRuntimePolicy", err)
		_, err = svc.ResetAdminRuntimePolicy(emptyActor)
		assertMissingActorForbidden(t, "ResetAdminRuntimePolicy", err)
	}
	var auditCount int64
	if err := db.Model(&audit.AdminAuditEvent{}).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("missing-actor calls must not write audit rows, got %d", auditCount)
	}

	// 2. 传入合法管理员 actorID 时，全部 7 个设置写操作均落审计。
	const actor = "admin-audit"
	if _, err := svc.SaveAdminSiteSettings(actor, settingsdto.PublicSiteSetting{}); err != nil {
		t.Fatalf("site: %v", err)
	}
	if _, err := svc.SaveAdminPublicSettings(actor, settingsdto.AdminPublicSettingsPayload{}); err != nil {
		t.Fatalf("public: %v", err)
	}
	if _, err := svc.SaveAdminBasicSettings(actor, validBasic); err != nil {
		t.Fatalf("basic: %v", err)
	}
	if _, err := svc.SaveAdminSmsSettings(actor, validSms); err != nil {
		t.Fatalf("sms: %v", err)
	}
	if _, err := svc.SaveAdminPaymentSettings(actor, validPayment); err != nil {
		t.Fatalf("payment: %v", err)
	}
	if _, err := svc.SaveAdminRuntimePolicy(actor, settingsdto.RuntimePolicySetting{}); err != nil {
		t.Fatalf("runtime policy save: %v", err)
	}
	if _, err := svc.ResetAdminRuntimePolicy(actor); err != nil {
		t.Fatalf("runtime policy reset: %v", err)
	}

	wantActions := []string{
		"settings.site.update",
		"settings.public.update",
		"settings.basic.update",
		"settings.sms.update",
		"settings.payment.update",
		"settings.runtime_policy.update",
		"settings.runtime_policy.reset",
	}
	for _, action := range wantActions {
		var c int64
		if err := db.Model(&audit.AdminAuditEvent{}).Where("actor_user_id = ? AND action = ?", actor, action).Count(&c).Error; err != nil {
			t.Fatal(err)
		}
		if c != 1 {
			t.Fatalf("audit action %q count=%d, want 1", action, c)
		}
	}
}
