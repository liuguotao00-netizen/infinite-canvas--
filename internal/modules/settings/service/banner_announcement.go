package service

import (
	"context"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	kernel "mfncanvas/internal/platform/kernel"

	"errors"
	"mfncanvas/internal/modules/settings/repository"
	"mfncanvas/internal/platform/audit"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct{ store *repository.Store }

func New(db *gorm.DB) Service { return Service{store: repository.NewStore(db)} }

// WithContext 返回绑定请求上下文的横幅公告服务副本，确保客户端断连或超时后及时取消在途 SQL。
func (svc Service) WithContext(ctx context.Context) Service {
	if svc.store == nil || ctx == nil {
		return svc
	}
	svc.store = svc.store.WithContext(ctx)
	return svc
}

type CreateBannerAnnouncementRequest struct {
	Title      string                       `json:"title"`
	TitleRuns  []settingsdto.BannerTitleRun `json:"titleRuns"`
	NoticeType string                       `json:"noticeType"`
	Link       string                       `json:"link"`
	Status     string                       `json:"status"`
	SortOrder  int                          `json:"sortOrder"`
	StartsAt   *time.Time                   `json:"startsAt"`
	EndsAt     *time.Time                   `json:"endsAt"`
}

type UpdateBannerAnnouncementRequest = CreateBannerAnnouncementRequest

type BannerAnnouncementPage struct {
	Banners []settingsdto.BannerAnnouncement `json:"banners"`
	Total   int64                            `json:"total"`
	Page    int                              `json:"page"`
	Limit   int                              `json:"pageSize"`
}

const (
	bannerTitleMinFontSize  = 10
	bannerTitleMaxFontSize  = 20
	bannerTitleMaxRuns      = 60
	bannerTitleMaxTextRunes = 120
	bannerNoticeDefaultType = "notice"
)

// isBannerTitleFontWeight 判断标题字重是否受支持。
func isBannerTitleFontWeight(value int) bool {
	switch value {
	case 400, 500, 600, 700:
		return true
	default:
		return false
	}
}

// isBannerTitleFontFamily 判断标题字体族是否受支持。
func isBannerTitleFontFamily(value string) bool {
	switch value {
	case "sans", "serif", "mono":
		return true
	default:
		return false
	}
}

// isBannerNoticeType 判断横幅通知类型是否受支持。
func isBannerNoticeType(value string) bool {
	switch value {
	case "notice", "activity", "update", "warning":
		return true
	default:
		return false
	}
}

func (svc Service) ActiveBannerAnnouncements() ([]settingsdto.BannerAnnouncement, error) {
	store := svc.store
	banners, err := store.ActiveBannerAnnouncements(time.Now())
	if err != nil {
		return nil, err
	}
	if banners == nil {
		banners = []settingsdto.BannerAnnouncement{}
	}
	return banners, nil
}

func (svc Service) AdminBannerAnnouncementPage(query kernel.Query) (*BannerAnnouncementPage, error) {
	store := svc.store
	page, limit := normalizeAdminPage(query.Page, query.PageSize)
	banners, total, err := store.AdminBannerAnnouncements(query.Keyword, query.Status, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	if banners == nil {
		banners = []settingsdto.BannerAnnouncement{}
	}
	return &BannerAnnouncementPage{Banners: banners, Total: total, Page: page, Limit: limit}, nil
}

func (svc Service) CreateBannerAnnouncement(actorID string, req CreateBannerAnnouncementRequest) (*settingsdto.BannerAnnouncement, error) {
	store := svc.store
	title, titleRuns, err := normalizeBannerTitle(req.Title, req.TitleRuns)
	if err != nil {
		return nil, err
	}
	link, err := normalizeBannerLink(req.Link)
	if err != nil {
		return nil, err
	}
	noticeType, err := normalizeBannerNoticeType(req.NoticeType)
	if err != nil {
		return nil, err
	}
	status := strings.TrimSpace(req.Status)
	if status != "active" && status != "disabled" {
		return nil, kernel.BadRequest("通知状态无效，仅支持 active 或 disabled")
	}
	if req.StartsAt != nil && req.EndsAt != nil && req.EndsAt.Before(*req.StartsAt) {
		return nil, kernel.BadRequest("有效期结束时间不能早于开始时间")
	}
	now := time.Now()
	banner := &settingsdto.BannerAnnouncement{
		ID:         "ban-" + uuid.NewString(),
		Title:      title,
		TitleRuns:  titleRuns,
		NoticeType: noticeType,
		Link:       link,
		Status:     status,
		SortOrder:  req.SortOrder,
		StartsAt:   req.StartsAt,
		EndsAt:     req.EndsAt,
		CreatedBy:  actorID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := repository.NewStore(tx).CreateBannerAnnouncement(banner); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actorID, "banner_announcement.create", "banner_announcement", banner.ID, "创建横幅公告："+banner.Title, nil)
	})
	if err != nil {
		return nil, err
	}
	return banner, nil
}

func (svc Service) UpdateBannerAnnouncement(actorID, id string, req UpdateBannerAnnouncementRequest) (*settingsdto.BannerAnnouncement, error) {
	store := svc.store

	banner, err := store.BannerAnnouncementByID(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("常驻通知不存在")
		}
		return nil, err
	}
	title, titleRuns, err := normalizeBannerTitle(req.Title, req.TitleRuns)
	if err != nil {
		return nil, err
	}
	link, err := normalizeBannerLink(req.Link)
	if err != nil {
		return nil, err
	}
	noticeType, err := normalizeBannerNoticeType(req.NoticeType)
	if err != nil {
		return nil, err
	}
	status := strings.TrimSpace(req.Status)
	if status != "active" && status != "disabled" {
		return nil, kernel.BadRequest("通知状态无效，仅支持 active 或 disabled")
	}
	if req.StartsAt != nil && req.EndsAt != nil && req.EndsAt.Before(*req.StartsAt) {
		return nil, kernel.BadRequest("有效期结束时间不能早于开始时间")
	}
	banner.Title = title
	banner.TitleRuns = titleRuns
	banner.NoticeType = noticeType
	banner.Link = link
	banner.Status = status
	banner.SortOrder = req.SortOrder
	banner.StartsAt = req.StartsAt
	banner.EndsAt = req.EndsAt
	banner.UpdatedAt = time.Now()
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := repository.NewStore(tx).UpdateBannerAnnouncement(banner); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actorID, "banner_announcement.update", "banner_announcement", banner.ID, "更新横幅公告："+banner.Title, nil)
	})
	if err != nil {
		return nil, err
	}
	return banner, nil
}

func (svc Service) DeleteBannerAnnouncement(actorID, id string) error {
	store := svc.store
	banner, err := store.BannerAnnouncementByID(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("常驻通知不存在")
		}
		return err
	}
	return store.Transaction(func(tx *gorm.DB) error {
		if err := repository.NewStore(tx).DeleteBannerAnnouncement(banner.ID); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actorID, "banner_announcement.delete", "banner_announcement", banner.ID, "删除横幅公告："+banner.Title, nil)
	})
}

func normalizeBannerTitle(title string, runs []settingsdto.BannerTitleRun) (string, []settingsdto.BannerTitleRun, error) {
	normalized, err := normalizeBannerTitleRuns(runs)
	if err != nil {
		return "", nil, err
	}
	if len(normalized) == 0 {
		plain := strings.TrimSpace(title)
		if plain == "" {
			return "", nil, kernel.BadRequest("请填写通知标题")
		}
		if utf8.RuneCountInString(plain) > bannerTitleMaxTextRunes {
			return "", nil, kernel.BadRequest("通知标题不能超过 120 个字符")
		}
		return plain, nil, nil
	}
	plain := strings.TrimSpace(bannerTitleRunsText(normalized))
	if plain == "" {
		return "", nil, kernel.BadRequest("请填写通知标题")
	}
	if utf8.RuneCountInString(plain) > bannerTitleMaxTextRunes {
		return "", nil, kernel.BadRequest("通知标题不能超过 120 个字符")
	}
	return plain, normalized, nil
}

func normalizeBannerTitleRuns(runs []settingsdto.BannerTitleRun) ([]settingsdto.BannerTitleRun, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	if len(runs) > bannerTitleMaxRuns {
		return nil, kernel.BadRequest("通知标题样式片段过多")
	}
	normalized := make([]settingsdto.BannerTitleRun, 0, len(runs))
	for _, run := range runs {
		if run.FontSize != nil {
			value := *run.FontSize
			if value < bannerTitleMinFontSize || value > bannerTitleMaxFontSize {
				return nil, kernel.BadRequest("标题字号需在 10 到 20 之间")
			}
			run.FontSize = &value
		}
		if run.FontWeight != nil {
			value := *run.FontWeight
			if !isBannerTitleFontWeight(value) {
				return nil, kernel.BadRequest("标题字重仅支持 400 / 500 / 600 / 700")
			}
			run.FontWeight = &value
		}
		family := strings.TrimSpace(run.FontFamily)
		if family != "" {
			if !isBannerTitleFontFamily(family) {
				return nil, kernel.BadRequest("标题字体仅支持默认、衬线或等宽")
			}
		}
		run.FontFamily = family
		color := strings.ToUpper(strings.TrimSpace(run.Color))
		if color != "" && !isBannerTitleHexColor(color) {
			return nil, kernel.BadRequest("标题颜色需为 #RRGGBB 格式")
		}
		run.Color = color
		if run.Text == "" {
			continue
		}
		normalized = append(normalized, run)
	}
	return mergeBannerTitleRuns(normalized), nil
}

func mergeBannerTitleRuns(runs []settingsdto.BannerTitleRun) []settingsdto.BannerTitleRun {
	merged := make([]settingsdto.BannerTitleRun, 0, len(runs))
	for _, run := range runs {
		if len(merged) > 0 && sameBannerTitleRunStyle(merged[len(merged)-1], run) {
			merged[len(merged)-1].Text += run.Text
			continue
		}
		merged = append(merged, run)
	}
	return merged
}

func sameBannerTitleRunStyle(left settingsdto.BannerTitleRun, right settingsdto.BannerTitleRun) bool {
	return equalIntPointer(left.FontSize, right.FontSize) &&
		equalIntPointer(left.FontWeight, right.FontWeight) &&
		left.FontFamily == right.FontFamily &&
		left.Color == right.Color
}

func equalIntPointer(left *int, right *int) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func isBannerTitleHexColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, char := range value[1:] {
		if (char >= '0' && char <= '9') || (char >= 'A' && char <= 'F') {
			continue
		}
		return false
	}
	return true
}

func bannerTitleRunsText(runs []settingsdto.BannerTitleRun) string {
	var text strings.Builder
	for _, run := range runs {
		text.WriteString(run.Text)
	}
	return text.String()
}

func normalizeBannerLink(link string) (string, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", nil
	}
	lower := strings.ToLower(link)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if utf8.RuneCountInString(link) > 500 {
			return "", kernel.BadRequest("跳转链接不能超过 500 个字符")
		}
		return link, nil
	}
	if strings.HasPrefix(link, "/") {
		if utf8.RuneCountInString(link) > 500 {
			return "", kernel.BadRequest("站内路径不能超过 500 个字符")
		}
		return link, nil
	}
	return "", kernel.BadRequest("跳转链接仅支持 http(s) 外链或以 / 开头的站内路径")
}

func normalizeBannerNoticeType(value string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return bannerNoticeDefaultType, nil
	}
	if !isBannerNoticeType(normalized) {
		return "", kernel.BadRequest("通知类型无效，仅支持公告、活动、更新或警告")
	}
	return normalized, nil
}

func normalizeAdminPage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	return page, limit
}
