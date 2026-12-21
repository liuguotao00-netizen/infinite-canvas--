package application

import (
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/audit"
)

func TestSettingsSaveWritesAdminAuditInSameTransaction(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	if _, err := svc.SaveAdminSiteSettings(settingsdto.PublicSiteSetting{
		HomeBanners: []settingsdto.SiteHomeBanner{{ImageURL: "https://img.example/a.png", Enabled: true}},
	}, "admin-1"); err != nil {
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
	if _, err := svc.SaveAdminPaymentSettings(AdminPaymentSettingsInput{Private: AdminPaymentPrivateSettingsInput{Payment: settingsdto.PrivatePaymentSetting{UsdCnyRate: "bad"}}}, "admin-1"); err == nil {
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
