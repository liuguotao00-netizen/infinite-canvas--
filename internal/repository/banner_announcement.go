package repository

import (
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/model"
)

func ActiveBannerAnnouncements(now time.Time) ([]model.BannerAnnouncement, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var banners []model.BannerAnnouncement
	err = db.Model(&model.BannerAnnouncement{}).
		Where("status = ?", "active").
		Where("starts_at IS NULL OR starts_at <= ?", now).
		Where("ends_at IS NULL OR ends_at >= ?", now).
		Order("sort_order asc, created_at desc").
		Find(&banners).Error
	decodeBannerTitleRuns(banners)
	return banners, err
}

func AdminBannerAnnouncements(keyword string, status string, limit int, offset int) ([]model.BannerAnnouncement, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	var banners []model.BannerAnnouncement
	var total int64
	query := db.Model(&model.BannerAnnouncement{})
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

func BannerAnnouncementByID(id string) (*model.BannerAnnouncement, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var banner model.BannerAnnouncement
	if err := db.First(&banner, "id = ?", id).Error; err != nil {
		return nil, err
	}
	banner.TitleRuns = bannerTitleRunsFromJSON(banner.TitleRunsJSON)
	return &banner, nil
}

func CreateBannerAnnouncement(banner *model.BannerAnnouncement) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if err := encodeBannerTitleRuns(banner); err != nil {
		return err
	}
	return db.Create(banner).Error
}

func UpdateBannerAnnouncement(banner *model.BannerAnnouncement) error {
	db, err := DB()
	if err != nil {
		return err
	}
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
	return db.Model(&model.BannerAnnouncement{}).Where("id = ?", banner.ID).Updates(updates).Error
}

func DeleteBannerAnnouncement(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("id = ?", id).Delete(&model.BannerAnnouncement{}).Error
}

func encodeBannerTitleRuns(banner *model.BannerAnnouncement) error {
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

func decodeBannerTitleRuns(banners []model.BannerAnnouncement) {
	for index := range banners {
		banners[index].TitleRuns = bannerTitleRunsFromJSON(banners[index].TitleRunsJSON)
	}
}

func bannerTitleRunsFromJSON(raw string) []model.BannerTitleRun {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var runs []model.BannerTitleRun
	if err := json.Unmarshal([]byte(raw), &runs); err != nil {
		return nil
	}
	return runs
}
