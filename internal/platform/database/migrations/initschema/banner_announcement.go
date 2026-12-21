package initschema

import "time"

// BannerTitleRun 常驻通知标题的样式分段。
type BannerTitleRun struct {
	Text       string `json:"text"`
	FontSize   *int   `json:"fontSize,omitempty"`
	FontWeight *int   `json:"fontWeight,omitempty"`
	FontFamily string `json:"fontFamily,omitempty"` // "" | "sans" | "serif" | "mono"
	Color      string `json:"color,omitempty"`      // #RRGGBB
}

// BannerAnnouncement 首页顶部常驻通知。
type BannerAnnouncement struct {
	ID            string           `json:"id" gorm:"primaryKey;size:64"`
	Title         string           `json:"title" gorm:"size:120"`
	TitleRuns     []BannerTitleRun `json:"titleRuns,omitempty" gorm:"-"`
	TitleRunsJSON string           `json:"-" gorm:"column:title_runs;type:text"`
	NoticeType    string           `json:"noticeType" gorm:"size:24"`
	Link          string           `json:"link" gorm:"size:500"`
	Status        string           `json:"status" gorm:"size:24;index"`
	SortOrder     int              `json:"sortOrder" gorm:"index"`
	StartsAt      *time.Time       `json:"startsAt,omitempty" gorm:"index"`
	EndsAt        *time.Time       `json:"endsAt,omitempty" gorm:"index"`
	CreatedBy     string           `json:"createdBy" gorm:"size:64"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
}
