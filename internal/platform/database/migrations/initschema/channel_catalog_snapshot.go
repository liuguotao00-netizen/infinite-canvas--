package initschema

import "time"

// ChannelCatalogSnapshot 渠道上游目录快照（表 channel_catalog_snapshots）。
type ChannelCatalogSnapshot struct {
	ChannelID    string    `json:"-" gorm:"primaryKey;size:64"`
	SourceDigest string    `json:"-" gorm:"size:64"`
	ModelsJSON   string    `json:"-" gorm:"type:text"`
	ReadAt       time.Time `json:"readAt"`
}
