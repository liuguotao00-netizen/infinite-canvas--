package model

import authdto "mfncanvas/internal/modules/auth/dto"

// SmsSendRecord 短信发送记录持久化表模型，手机号只保存密文与脱敏号。
type SmsSendRecord struct {
	ID            string                `gorm:"primaryKey"`
	RequestID     string                `gorm:"size:64;uniqueIndex"`
	UserID        string                `gorm:"size:64;index"`
	PhoneMasked   string                `gorm:"size:32"`
	PhoneCipher   string                `gorm:"type:text"`
	Scene         string                `gorm:"size:32;index"`
	Provider      string                `gorm:"size:32"`
	TemplateID    string                `gorm:"size:64"`
	Status        authdto.SmsSendStatus `gorm:"size:32;index"`
	Attempts      int
	LastErrorCode string `gorm:"size:64"`
	LastError     string `gorm:"size:512"`
	LatencyMs     int64
	IP            string `gorm:"size:64;index"`
	DeviceID      string `gorm:"size:128"`
	CreatedAt     string `gorm:"size:64;index"`
	UpdatedAt     string `gorm:"size:64"`
}
