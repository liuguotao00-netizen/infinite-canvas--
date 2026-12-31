package model

import "time"

// ChannelAPIKey 系统渠道密钥池持久化实体（表 channel_api_keys）。
// 归属 channels 模块自治，是渠道 API Key 的唯一权威存储（单 Key 渠道 = 1 行，多 Key 渠道 = N 行）。
type ChannelAPIKey struct {
	ID                 string     `gorm:"primaryKey;size:64"`
	ChannelID          string     `gorm:"size:64;not null;index:idx_channel_api_keys_channel_sort,priority:1"`
	Name               string     `gorm:"size:80;not null;default:''"`
	MaskedKey          string     `gorm:"size:40;not null;default:''"`
	APIKeyCipher       string     `gorm:"type:text;not null"`
	Status             string     `gorm:"size:24;not null;default:'active';index:idx_channel_api_keys_status"`
	DisabledCode       string     `gorm:"size:32;not null;default:''"`
	DisabledReason     string     `gorm:"size:500;not null;default:''"`
	DisabledAt         *time.Time `gorm:""`
	LastCheckedAt      *time.Time `gorm:""`
	LastProbeOK        bool       `gorm:"not null;default:false"`
	LastProbeLatencyMs int64      `gorm:"not null;default:0"`
	LastError          string     `gorm:"size:500;not null;default:''"`
	SortOrder          int        `gorm:"not null;default:0;index:idx_channel_api_keys_channel_sort,priority:2"`
	CreatedAt          time.Time  `gorm:"not null;index:idx_channel_api_keys_channel_sort,priority:3"`
	UpdatedAt          time.Time  `gorm:"not null"`
}
