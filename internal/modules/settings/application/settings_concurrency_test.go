package application

import (
	"errors"
	"sync"
	"testing"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	"mfncanvas/internal/modules/settings/service"
)

func TestValidateAPILogCleanupRejectsRawInvalidValues(t *testing.T) {
	disabled := false
	valid := settingsdto.APICallLogCleanupSetting{Enabled: &disabled, Cron: "0 3 * * *", RetentionDays: 14}
	if err := service.ValidateAPILogCleanupSetting(valid); err != nil {
		t.Fatalf("valid cleanup setting rejected: %v", err)
	}
	for _, bad := range []settingsdto.APICallLogCleanupSetting{
		{Enabled: &disabled, Cron: "bad", RetentionDays: 14},
		{Enabled: &disabled, Cron: "", RetentionDays: 14},
		{Enabled: &disabled, Cron: "0 3 * * *", RetentionDays: 0},
		{Enabled: &disabled, Cron: "0 3 * * *", RetentionDays: -1},
	} {
		if err := service.ValidateAPILogCleanupSetting(bad); err == nil {
			t.Fatalf("invalid cleanup setting accepted: %+v", bad)
		}
	}
	svc, _ := newTestSettingsService(t, Deps{})
	input := settingsdto.AdminBasicSettingsPayload{APILog: settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Cron: "0 3 * * *", RetentionDays: 0}}}
	if _, err := svc.SaveAdminBasicSettings("admin-1", input); err == nil {
		t.Fatal("raw invalid retention must be rejected before normalization")
	}
}

func TestSettingsStrictJSONParsingErrorPropagates(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	if err := db.Exec("INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, ?, ?)", string(settingsdto.SettingKeyPrivate), "{invalid", "x", "x").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublicSettings(); err == nil {
		t.Fatal("corrupted private settings JSON must return error")
	}
	if err := db.Exec("DELETE FROM settings WHERE key = ?", string(settingsdto.SettingKeyPrivate)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, ?, ?)", string(settingsdto.SettingKeyPublic), "[]", "x", "x").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := settingsrepository.GetSettings(db); err == nil {
		t.Fatal("corrupted public settings JSON must return error")
	}
}

func TestSettingsConcurrentPartitionSavesDoNotOverwrite(t *testing.T) {
	svc, db := newTestSettingsService(t, Deps{})
	disabled := false
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, err := svc.SaveAdminSiteSettings("admin-1", settingsdto.PublicSiteSetting{
			HomeBanners: []settingsdto.SiteHomeBanner{{ImageURL: "https://img.example/concurrent.png", Enabled: true}},
		})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		<-start
		_, err := svc.SaveAdminBasicSettings("admin-2", settingsdto.AdminBasicSettingsPayload{
			APILog: settingsdto.APILogSetting{Cleanup: settingsdto.APICallLogCleanupSetting{Enabled: &disabled, Cron: "0 5 * * *", RetentionDays: 21}},
		})
		errs <- err
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, gorm.ErrInvalidTransaction) {
			t.Logf("concurrent save error (acceptable if refused, not overwrite): %v", err)
		}
	}
	saved, err := settingsrepository.GetSettings(db)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Private.APILog.Cleanup.RetentionDays != 21 || len(saved.Public.Site.HomeBanners) != 1 {
		t.Fatalf("concurrent partition saves lost data: apiLog=%+v site=%+v", saved.Private.APILog.Cleanup, saved.Public.Site.HomeBanners)
	}
}
