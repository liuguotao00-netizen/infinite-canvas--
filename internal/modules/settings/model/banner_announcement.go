package model

import "time"

// BannerAnnouncement 首页顶部常驻通知持久化表模型。
type BannerAnnouncement struct {
	ID            string     `gorm:"primaryKey;size:64"`
	Title         string     `gorm:"size:120"`
	TitleRunsJSON string     `gorm:"column:title_runs;type:text"`
	NoticeType    string     `gorm:"size:24"`
	Link          string     `gorm:"size:500"`
	Status        string     `gorm:"size:24;index"`
	SortOrder     int        `gorm:"index"`
	StartsAt      *time.Time `gorm:"index"`
	EndsAt        *time.Time `gorm:"index"`
	CreatedBy     string     `gorm:"size:64"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
