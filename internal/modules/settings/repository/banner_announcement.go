package repository

import (
	"encoding/json"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsmodel "mfncanvas/internal/modules/settings/model"
	"strings"
	"time"
)

func (store *Store) ActiveBannerAnnouncements(now time.Time) ([]settingsdto.BannerAnnouncement, error) {
	db := store.DB()
	var rows []settingsmodel.BannerAnnouncement
	err := db.Model(&settingsmodel.BannerAnnouncement{}).
		Where("status = ?", "active").
		Where("starts_at IS NULL OR starts_at <= ?", now).
		Where("ends_at IS NULL OR ends_at >= ?", now).
		Order("sort_order asc, created_at desc").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return bannersToDTO(rows), nil
}

func (store *Store) AdminBannerAnnouncements(keyword string, status string, limit int, offset int) ([]settingsdto.BannerAnnouncement, int64, error) {
	db := store.DB()
	var rows []settingsmodel.BannerAnnouncement
	var total int64
	query := db.Model(&settingsmodel.BannerAnnouncement{})
	if k := strings.TrimSpace(keyword); k != "" {
		query = query.Where("title LIKE ?", "%"+k+"%")
	}
	if status == "active" || status == "disabled" {
		query = query.Where("status = ?", status)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("sort_order asc, created_at desc").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return bannersToDTO(rows), total, nil
}

func (store *Store) BannerAnnouncementByID(id string) (*settingsdto.BannerAnnouncement, error) {
	db := store.DB()
	var row settingsmodel.BannerAnnouncement
	if err := db.First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	dto := bannerToDTO(row)
	return &dto, nil
}

func (store *Store) CreateBannerAnnouncement(banner *settingsdto.BannerAnnouncement) error {
	db := store.DB()
	row, err := bannerToModel(*banner)
	if err != nil {
		return err
	}
	return db.Create(&row).Error
}

func (store *Store) UpdateBannerAnnouncement(banner *settingsdto.BannerAnnouncement) error {
	db := store.DB()
	titleRunsJSON, err := encodeBannerTitleRuns(banner.TitleRuns)
	if err != nil {
		return err
	}
	updates := map[string]any{
		"title":       banner.Title,
		"title_runs":  titleRunsJSON,
		"notice_type": banner.NoticeType,
		"link":        banner.Link,
		"status":      banner.Status,
		"sort_order":  banner.SortOrder,
		"updated_at":  banner.UpdatedAt,
		"starts_at":   banner.StartsAt,
		"ends_at":     banner.EndsAt,
	}
	return db.Model(&settingsmodel.BannerAnnouncement{}).Where("id = ?", banner.ID).Updates(updates).Error
}

func (store *Store) DeleteBannerAnnouncement(id string) error {
	db := store.DB()
	return db.Where("id = ?", id).Delete(&settingsmodel.BannerAnnouncement{}).Error
}

func bannerToModel(item settingsdto.BannerAnnouncement) (settingsmodel.BannerAnnouncement, error) {
	titleRunsJSON, err := encodeBannerTitleRuns(item.TitleRuns)
	if err != nil {
		return settingsmodel.BannerAnnouncement{}, err
	}
	return settingsmodel.BannerAnnouncement{
		ID:            item.ID,
		Title:         item.Title,
		TitleRunsJSON: titleRunsJSON,
		NoticeType:    item.NoticeType,
		Link:          item.Link,
		Status:        item.Status,
		SortOrder:     item.SortOrder,
		StartsAt:      item.StartsAt,
		EndsAt:        item.EndsAt,
		CreatedBy:     item.CreatedBy,
		CreatedAt:     item.CreatedAt,
		UpdatedAt:     item.UpdatedAt,
	}, nil
}

func bannerToDTO(row settingsmodel.BannerAnnouncement) settingsdto.BannerAnnouncement {
	return settingsdto.BannerAnnouncement{
		ID:         row.ID,
		Title:      row.Title,
		TitleRuns:  bannerTitleRunsFromJSON(row.TitleRunsJSON),
		NoticeType: row.NoticeType,
		Link:       row.Link,
		Status:     row.Status,
		SortOrder:  row.SortOrder,
		StartsAt:   row.StartsAt,
		EndsAt:     row.EndsAt,
		CreatedBy:  row.CreatedBy,
		CreatedAt:  row.CreatedAt,
		UpdatedAt:  row.UpdatedAt,
	}
}

func bannersToDTO(rows []settingsmodel.BannerAnnouncement) []settingsdto.BannerAnnouncement {
	result := make([]settingsdto.BannerAnnouncement, len(rows))
	for index, row := range rows {
		result[index] = bannerToDTO(row)
	}
	return result
}

func encodeBannerTitleRuns(runs []settingsdto.BannerTitleRun) (string, error) {
	if len(runs) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(runs)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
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
