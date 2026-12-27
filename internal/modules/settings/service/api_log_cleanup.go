package service

import (
	"mfncanvas/internal/platform/kernel"
	"strings"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/modules/settings/repository"
)

const (
	defaultAPILogCron      = "0 3 * * *"
	defaultAPILogRetention = 14
)

// ValidateAPILogCleanupSetting 校验请求日志清理配置。
// 必须先校验原始值再默认化，非正数保留天数与非法/空 Cron 直接拒绝，不能用默认值掩盖非法输入。
func ValidateAPILogCleanupSetting(setting settingsdto.APICallLogCleanupSetting) error {
	if strings.TrimSpace(setting.Cron) == "" {
		return kernel.BadRequest("请求日志清理 Cron 表达式不能为空")
	}
	if _, err := cron.ParseStandard(strings.TrimSpace(setting.Cron)); err != nil {
		return kernel.BadRequest("请求日志清理 Cron 表达式无效")
	}
	if setting.RetentionDays <= 0 {
		return kernel.BadRequest("请求日志保留天数必须大于 0")
	}
	return nil
}

// NormalizeAPICallLogCleanupSetting 补齐请求日志清理默认值。
func NormalizeAPICallLogCleanupSetting(setting settingsdto.APICallLogCleanupSetting) settingsdto.APICallLogCleanupSetting {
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

// NormalizeAPILogSetting 归一化 API 日志配置。
func NormalizeAPILogSetting(setting settingsdto.APILogSetting) settingsdto.APILogSetting {
	setting.Cleanup = NormalizeAPICallLogCleanupSetting(setting.Cleanup)
	return setting
}

// CleanupSchedule 返回请求日志清理 cron 与保留天数；未启用时返回空。
func CleanupSchedule(store *gorm.DB) (string, int, error) {
	settings, err := repository.GetSettings(store)
	if err != nil {
		return "", 0, err
	}
	c := NormalizeAPICallLogCleanupSetting(settings.Private.APILog.Cleanup)
	if !*c.Enabled {
		return "", 0, nil
	}
	return c.Cron, c.RetentionDays, nil
}
