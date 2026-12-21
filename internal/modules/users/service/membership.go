package service

import (
	usersdto "mfncanvas/internal/modules/users/dto"

	"gorm.io/gorm"
)

func ApplyMembership(tx *gorm.DB, userID, endsAt, groupCode, updatedAt string) error {
	return tx.Model(&usersdto.User{}).Where("id = ?", userID).Updates(map[string]any{
		"membership_until": endsAt,
		"user_group":       groupCode,
		"updated_at":       updatedAt,
	}).Error
}
