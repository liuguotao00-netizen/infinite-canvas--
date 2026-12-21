package initschema

import "time"

// ChannelProtocolSelection 管理员显式绑定执行协议的选择记忆。
// 影策同表按 WebsiteID 作用域；本仓没有 ChannelWebsite，改用 ChannelID。
type ChannelProtocolSelection struct {
	ID               uint64    `json:"-" gorm:"primaryKey;autoIncrement"`
	ChannelID        string    `json:"-" gorm:"size:64;index:idx_channel_protocol_selection,priority:1"`
	ProviderModelKey string    `json:"-" gorm:"size:120;index:idx_channel_protocol_selection,priority:2"`
	Capability       string    `json:"-" gorm:"size:32;index:idx_channel_protocol_selection,priority:3"`
	Protocol         string    `json:"protocol" gorm:"size:64"`
	ChannelModelID   string    `json:"-" gorm:"size:64"`
	ActorID          string    `json:"-" gorm:"size:64"`
	SelectedAt       time.Time `json:"selectedAt"`
}
