package repository

import (
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
)

func (store *Store) AnalyticsNames(ids []string) ([]usersdto.Name, error) {
	var rows []usersdto.Name
	err := store.DB().Model(&usersmodel.User{}).Select("id", "username").Where("id IN ?", ids).Find(&rows).Error
	return rows, err
}
