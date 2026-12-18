package service

import (
	"log"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	defaultAPILogCron      = "0 3 * * *"
	defaultAPILogRetention = 14
)

var (
	apiLogCleanupCron *cron.Cron
	apiLogCleanupMu   sync.Mutex
)

func DeleteAPICallLogsOlderThan(days int) (int, error) {
	if days <= 0 {
		days = defaultAPILogRetention
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	return repository.DeleteAPICallLogsBefore(cutoff)
}

func StartAPICallLogCleanupScheduler() {
	apiLogCleanupMu.Lock()
	if apiLogCleanupCron == nil {
		apiLogCleanupCron = cron.New()
		apiLogCleanupCron.Start()
	}
	apiLogCleanupMu.Unlock()
	RefreshAPICallLogCleanupScheduler()
}

// StopAPICallLogCleanupScheduler 停止清理调度器，供测试或进程关闭使用。
func StopAPICallLogCleanupScheduler() {
	apiLogCleanupMu.Lock()
	defer apiLogCleanupMu.Unlock()
	if apiLogCleanupCron != nil {
		apiLogCleanupCron.Stop()
		apiLogCleanupCron = nil
	}
}

func validateAPILogCleanupSetting(setting model.APICallLogCleanupSetting) error {
	setting = normalizeAPICallLogCleanupSetting(setting)
	if _, err := cron.ParseStandard(setting.Cron); err != nil {
		return BadAuthRequest("请求日志清理 Cron 表达式无效")
	}
	if setting.RetentionDays <= 0 {
		return BadAuthRequest("请求日志保留天数必须大于 0")
	}
	return nil
}

func RefreshAPICallLogCleanupScheduler() {
	apiLogCleanupMu.Lock()
	defer apiLogCleanupMu.Unlock()
	if apiLogCleanupCron == nil {
		return
	}
	for _, entry := range apiLogCleanupCron.Entries() {
		apiLogCleanupCron.Remove(entry.ID)
	}
	settings, err := repository.GetSettings()
	if err != nil {
		log.Printf("load ai log cleanup setting failed err=%v", err)
		return
	}
	setting := normalizeAPICallLogCleanupSetting(settings.Private.APILog.Cleanup)
	if setting.Enabled == nil || !*setting.Enabled {
		return
	}
	if _, err := apiLogCleanupCron.AddFunc(setting.Cron, func() {
		removed, err := DeleteAPICallLogsOlderThan(setting.RetentionDays)
		if err != nil {
			log.Printf("scheduled ai log cleanup failed err=%v", err)
			return
		}
		log.Printf("scheduled ai log cleanup done removed=%d retentionDays=%d", removed, setting.RetentionDays)
	}); err != nil {
		log.Printf("add ai log cleanup cron failed cron=%s err=%v", setting.Cron, err)
	}
}

func normalizeAPICallLogCleanupSetting(setting model.APICallLogCleanupSetting) model.APICallLogCleanupSetting {
	if setting.Cron == "" {
		setting.Cron = defaultAPILogCron
	}
	if setting.RetentionDays <= 0 {
		setting.RetentionDays = defaultAPILogRetention
	}
	if setting.Enabled == nil {
		enabled := false
		setting.Enabled = &enabled
	}
	return setting
}

func normalizeAPILogSetting(setting model.APILogSetting) model.APILogSetting {
	setting.Cleanup = normalizeAPICallLogCleanupSetting(setting.Cleanup)
	return setting
}
