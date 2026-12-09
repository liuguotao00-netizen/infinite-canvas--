package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/model"
	"gorm.io/gorm"
)

func ListUserAssets(userID string, query model.Query) ([]model.UserAsset, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query.Normalize()
	q := db.Model(&model.UserAsset{}).Where("user_id = ?", userID)
	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		q = q.Where("title LIKE ? OR category LIKE ?", like, like)
	}
	if query.Type != "" {
		q = q.Where("kind = ?", query.Type)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.UserAsset
	err = q.Order("updated_at desc").Offset(query.Offset()).Limit(query.PageSize).Find(&items).Error
	return items, total, err
}

func GetUserAsset(userID, id string) (*model.UserAsset, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.UserAsset
	if err := db.Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("素材不存在")
		}
		return nil, err
	}
	return &item, nil
}

func SaveUserAsset(item *model.UserAsset) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(item).Error
}

func DeleteUserAssets(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("user_id = ? AND id IN ?", userID, ids).Delete(&model.UserAsset{}).Error
}

func CountUserAssets(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.UserAsset{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func SumUserAssetPayloadBytes(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.UserAsset{}).Select("COALESCE(SUM(LENGTH(payload)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func SumCanvasProjectDataBytes(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.CanvasProject{}).Select("COALESCE(SUM(LENGTH(project_data)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func CountCanvasProjects(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.CanvasProject{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

type legacyAssetSnapshot struct {
	Assets []json.RawMessage `json:"assets"`
}

type legacyAssetRow struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Name      string          `json:"name"`
	CoverURL  string          `json:"coverUrl"`
	Category  string          `json:"category"`
	Tags      []string        `json:"tags"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
	Payload   json.RawMessage `json:"-"`
}

// MigrateAssetDataHardCut 一次性把 user_configs.asset_data 拆行写入 user_assets 后清空。
func MigrateAssetDataHardCut(db *gorm.DB) error {
	var configs []model.UserConfig
	if err := db.Where("asset_data <> '' AND asset_data IS NOT NULL").Find(&configs).Error; err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, cfg := range configs {
		raw := strings.TrimSpace(cfg.AssetData)
		if raw == "" || raw == "{}" || raw == `{"assets":[]}` {
			if err := db.Model(&model.UserConfig{}).Where("user_id = ?", cfg.UserID).Update("asset_data", "").Error; err != nil {
				return err
			}
			continue
		}
		var existing int64
		if err := db.Model(&model.UserAsset{}).Where("user_id = ?", cfg.UserID).Count(&existing).Error; err != nil {
			return err
		}
		if existing == 0 {
			var snap legacyAssetSnapshot
			if err := json.Unmarshal([]byte(raw), &snap); err != nil {
				// 非标准包：整包作为一条 payload
				item := model.UserAsset{
					ID: "ua-" + uuid.NewString(), UserID: cfg.UserID, Kind: "legacy",
					Title: "迁移素材包", Payload: raw, CreatedAt: now, UpdatedAt: now,
				}
				if err := db.Create(&item).Error; err != nil {
					return err
				}
			} else {
				for _, assetRaw := range snap.Assets {
					var row legacyAssetRow
					_ = json.Unmarshal(assetRaw, &row)
					id := strings.TrimSpace(row.ID)
					if id == "" {
						id = "ua-" + uuid.NewString()
					}
					kind := row.Kind
					if kind == "" {
						kind = row.Type
					}
					if kind == "" {
						kind = "file"
					}
					title := row.Title
					if title == "" {
						title = row.Name
					}
					created := row.CreatedAt
					if created == "" {
						created = now
					}
					updated := row.UpdatedAt
					if updated == "" {
						updated = now
					}
					item := model.UserAsset{
						ID: id, UserID: cfg.UserID, Kind: kind, Title: title,
						CoverURL: row.CoverURL, Category: row.Category, Tags: row.Tags,
						Payload: string(assetRaw), CreatedAt: created, UpdatedAt: updated,
					}
					if err := db.Create(&item).Error; err != nil {
						return err
					}
				}
			}
		}
		if err := db.Model(&model.UserConfig{}).Where("user_id = ?", cfg.UserID).Update("asset_data", "").Error; err != nil {
			return err
		}
	}
	return nil
}
