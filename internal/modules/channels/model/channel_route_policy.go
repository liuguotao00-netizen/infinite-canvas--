package model

import "time"

// ChannelRoutePolicy 存储渠道亲和性、上游容错熔断与自动巡检策略的单行配置（表 channel_route_policies）。
// 归属 channels 模块自治，严禁混入 settings 表或跨模块导入本实体。
type ChannelRoutePolicy struct {
	ID               string `gorm:"primaryKey;size:32"`
	PolicyJSON       string `gorm:"type:text;not null"`
	UpdatedBy        string `gorm:"size:64;not null;default:''"`
	LastMonitorRunAt *time.Time
	UpdatedAt        time.Time
}
