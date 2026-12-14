package repository

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
)

type ToolListFilter struct {
	Page     int
	PageSize int
	Scope    string
	Type     string
	Tag      string
	Search   string
}

type ToolWithFavorite struct {
	model.Tool
	Favorited bool
}

func ClearBuiltinTools() error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var ids []int64
		if err := tx.Model(&model.Tool{}).Where("source = ?", "builtin").Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := tx.Where("tool_id IN ?", ids).Delete(&model.ToolFavorite{}).Error; err != nil {
				return err
			}
		}
		return tx.Where("source = ?", "builtin").Delete(&model.Tool{}).Error
	})
}

func UpsertBuiltinTools(tools []model.Tool) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if len(tools) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		ids := make([]int64, 0, len(tools))
		for _, tool := range tools {
			ids = append(ids, tool.ID)
		}
		var collisions int64
		if err := tx.Model(&model.Tool{}).Where("id IN ? AND source <> ?", ids, "builtin").Count(&collisions).Error; err != nil {
			return err
		}
		if collisions > 0 {
			return errors.New("内置工具 ID 与用户工具冲突，拒绝覆盖")
		}
		result := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			Where:   clause.Where{Exprs: []clause.Expression{clause.Eq{Column: clause.Column{Table: "tools", Name: "source"}, Value: "builtin"}}},
			DoUpdates: clause.AssignmentColumns([]string{
				"type", "label_en", "label", "desc", "tag", "cover", "extra_info_json", "prompt", "ratio",
				"media_url", "owner_id", "source", "enabled", "visibility", "sort_weight", "updated_at",
			}),
		}).Create(&tools)
		return result.Error
	})
}

func ListTools(userID string, filter ToolListFilter) ([]ToolWithFavorite, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	base := db.Table("tools").Where("enabled = ? AND (tools.visibility = ? OR tools.owner_id = ?)", true, "public", userID)
	switch filter.Scope {
	case "favorites":
		base = base.Joins("JOIN tool_favorites tf ON tf.tool_id = tools.id AND tf.user_id = ?", userID)
	default:
		base = base.Joins("LEFT JOIN tool_favorites tf ON tf.tool_id = tools.id AND tf.user_id = ?", userID)
	}
	switch filter.Scope {
	case "public":
		base = base.Where("tools.visibility = ?", "public")
	case "favorites":
		base = base.Where("tf.user_id = ?", userID)
	case "custom":
		base = base.Where("tools.owner_id = ? AND tools.source = ?", userID, "user")
	}
	if filter.Type != "" {
		base = base.Where("tools.type = ?", filter.Type)
	}
	if filter.Tag != "" {
		base = base.Where("tools.tag = ?", filter.Tag)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + search + "%"
		base = base.Where("tools.label LIKE ? OR tools.label_en LIKE ? OR tools.desc LIKE ?", like, like, like)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	size := filter.PageSize
	if size < 1 {
		size = 20
	}
	type row struct {
		model.Tool
		Favorited bool `gorm:"column:favorited"`
	}
	var rows []row
	query := base.Select("tools.*, CASE WHEN tf.user_id IS NULL THEN 0 ELSE 1 END AS favorited").
		Order("tools.sort_weight DESC, tools.id DESC").
		Offset((page - 1) * size).Limit(size)
	if err := query.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]ToolWithFavorite, 0, len(rows))
	for _, item := range rows {
		out = append(out, ToolWithFavorite{Tool: item.Tool, Favorited: item.Favorited})
	}
	return out, total, nil
}

func ToolForUser(userID string, toolID int64) (model.Tool, error) {
	db, err := DB()
	if err != nil {
		return model.Tool{}, err
	}
	var tool model.Tool
	if err := db.Where("id = ? AND enabled = ? AND (visibility = ? OR owner_id = ?)", toolID, true, "public", userID).First(&tool).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.Tool{}, kernel.NotFound("工具不存在")
		}
		return model.Tool{}, err
	}
	return tool, nil
}

func AddToolFavorite(userID string, toolID int64) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.ToolFavorite{UserID: userID, ToolID: toolID, CreatedAt: time.Now()}).Error
}

func RemoveToolFavorite(userID string, toolID int64) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("user_id = ? AND tool_id = ?", userID, toolID).Delete(&model.ToolFavorite{}).Error
}

func ToolExtraInfo(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	return values
}
