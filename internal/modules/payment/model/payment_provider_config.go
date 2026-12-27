package model

// PaymentProviderConfig 不可变配置版本持久化表模型（纯模块内部表）；订单钉住 ProviderID + Version，密钥加密存放。
type PaymentProviderConfig struct {
	ID                string `gorm:"primaryKey;size:64"`
	ProviderID        string `gorm:"size:80;uniqueIndex:idx_payment_provider_version,priority:1"`
	PluginID          string `gorm:"size:120"`
	PluginVersion     string `gorm:"size:40"`
	Version           int64  `gorm:"uniqueIndex:idx_payment_provider_version,priority:2"`
	Enabled           bool
	CloseAfterMinutes int
	ConfigDigest      string `gorm:"size:64;index"`
	ConfigCipher      string `gorm:"type:text"`
	CreatedAt         string `gorm:"size:64;index"`
}
