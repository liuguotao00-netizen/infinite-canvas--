package repository

import (
	"encoding/json"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"strings"
	"time"

	"gorm.io/gorm"
)

type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }
func (store *Store) ActiveBannerAnnouncements(now time.Time) ([]settingsdto.BannerAnnouncement, error) {
	db := store.db
	var err error
	var banners []settingsdto.BannerAnnouncement
	err = db.Model(&settingsdto.BannerAnnouncement{}).
		Where("status = ?", "active").
		Where("starts_at IS NULL OR starts_at <= ?", now).
		Where("ends_at IS NULL OR ends_at >= ?", now).
		Order("sort_order asc, created_at desc").
		Find(&banners).Error
	decodeBannerTitleRuns(banners)
	return banners, err
}

func (store *Store) AdminBannerAnnouncements(keyword string, status string, limit int, offset int) ([]settingsdto.BannerAnnouncement, int64, error) {
	db := store.db
	var banners []settingsdto.BannerAnnouncement
	var total int64
	query := db.Model(&settingsdto.BannerAnnouncement{})
	if k := strings.TrimSpace(keyword); k != "" {
		query = query.Where("title LIKE ?", "%"+k+"%")
	}
	if status == "active" || status == "disabled" {
		query = query.Where("status = ?", status)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("sort_order asc, created_at desc").Limit(limit).Offset(offset).Find(&banners).Error; err != nil {
		return nil, 0, err
	}
	decodeBannerTitleRuns(banners)
	return banners, total, nil
}

func (store *Store) BannerAnnouncementByID(id string) (*settingsdto.BannerAnnouncement, error) {
	db := store.db
	var banner settingsdto.BannerAnnouncement
	if err := db.First(&banner, "id = ?", id).Error; err != nil {
		return nil, err
	}
	banner.TitleRuns = bannerTitleRunsFromJSON(banner.TitleRunsJSON)
	return &banner, nil
}

func (store *Store) CreateBannerAnnouncement(banner *settingsdto.BannerAnnouncement) error {
	db := store.db
	if err := encodeBannerTitleRuns(banner); err != nil {
		return err
	}
	return db.Create(banner).Error
}

func (store *Store) UpdateBannerAnnouncement(banner *settingsdto.BannerAnnouncement) error {
	db := store.db
	if err := encodeBannerTitleRuns(banner); err != nil {
		return err
	}
	updates := map[string]any{
		"title":       banner.Title,
		"title_runs":  banner.TitleRunsJSON,
		"notice_type": banner.NoticeType,
		"link":        banner.Link,
		"status":      banner.Status,
		"sort_order":  banner.SortOrder,
		"updated_at":  banner.UpdatedAt,
		"starts_at":   banner.StartsAt,
		"ends_at":     banner.EndsAt,
	}
	return db.Model(&settingsdto.BannerAnnouncement{}).Where("id = ?", banner.ID).Updates(updates).Error
}

func (store *Store) DeleteBannerAnnouncement(id string) error {
	db := store.db
	return db.Where("id = ?", id).Delete(&settingsdto.BannerAnnouncement{}).Error
}

func encodeBannerTitleRuns(banner *settingsdto.BannerAnnouncement) error {
	if len(banner.TitleRuns) == 0 {
		banner.TitleRunsJSON = ""
		return nil
	}
	encoded, err := json.Marshal(banner.TitleRuns)
	if err != nil {
		return err
	}
	banner.TitleRunsJSON = string(encoded)
	return nil
}

func decodeBannerTitleRuns(banners []settingsdto.BannerAnnouncement) {
	for index := range banners {
		banners[index].TitleRuns = bannerTitleRunsFromJSON(banners[index].TitleRunsJSON)
	}
}

func bannerTitleRunsFromJSON(raw string) []settingsdto.BannerTitleRun {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var runs []settingsdto.BannerTitleRun
	if err := json.Unmarshal([]byte(raw), &runs); err != nil {
		return nil
	}
	return runs
}
