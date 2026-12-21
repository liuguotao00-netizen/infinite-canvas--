package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"
)

// ReferenceVideoUsage 描述一次视频请求中的参考视频（用于报价/预授权）。
type ReferenceVideoUsage struct {
	Count             int64
	Seconds           int64 // 参考视频总秒数（毫秒向上取整）
	AllDurationsKnown bool
}

func ValidateReferenceVideoUsageForReserve(enabled bool, usage ReferenceVideoUsage) error {
	if !enabled || usage.Count <= 0 {
		return nil
	}
	if !usage.AllDurationsKnown {
		return settingssvc.BadRequest("参考视频时长无法确认，暂不能按参考视频计费提交，请确保参考视频已上传并包含时长信息")
	}
	return nil
}
