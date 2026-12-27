package dto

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
	ID         string           `json:"id"`
	Title      string           `json:"title"`
	TitleRuns  []BannerTitleRun `json:"titleRuns,omitempty"`
	NoticeType string           `json:"noticeType"`
	Link       string           `json:"link"`
	Status     string           `json:"status"`
	SortOrder  int              `json:"sortOrder"`
	StartsAt   *time.Time       `json:"startsAt,omitempty"`
	EndsAt     *time.Time       `json:"endsAt,omitempty"`
	CreatedBy  string           `json:"createdBy"`
	CreatedAt  time.Time        `json:"createdAt"`
	UpdatedAt  time.Time        `json:"updatedAt"`
}
