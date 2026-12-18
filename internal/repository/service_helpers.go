package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"mfncanvas/internal/model"
)

// CreatePaymentReconciliationItems 批量写入对账明细。
func CreatePaymentReconciliationItems(items []model.PaymentReconciliationItem) error {
	if len(items) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(&items).Error
}

// UpdateUserCreditsDisplay 同步 users.credits 展示字段。
func UpdateUserCreditsDisplay(userID string, credits float64, updatedAt time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]any{
		"credits":    credits,
		"updated_at": updatedAt.UTC().Format(time.RFC3339),
	}).Error
}

// CanvasProjectDataBytes 返回指定画布项目 project_data 的字节数；项目不存在时返回 0。
func CanvasProjectDataBytes(projectID, userID string) (int64, error) {
	return CanvasProjectDataBytesTx(nil, projectID, userID)
}

func CanvasProjectDataBytesTx(tx *gorm.DB, projectID, userID string) (int64, error) {
	db, err := queryDB(tx)
	if err != nil {
		return 0, err
	}
	var project model.CanvasProject
	err = db.Select("project_data").Where("id = ? AND user_id = ?", projectID, userID).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return int64(len(project.ProjectData)), nil
}
