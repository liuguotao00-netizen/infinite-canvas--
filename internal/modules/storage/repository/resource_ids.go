package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
)

func (store *Store) ResourcesByIDs(resourceIDs []string) ([]storagedto.Resource, error) {
	if len(resourceIDs) == 0 {
		return []storagedto.Resource{}, nil
	}
	db := store.DB()
	var err error
	var rows []storagemodel.Resource
	// 内部批量资源引用查询限制 2000 条，避免异常入参无界扫描。
	err = db.Where("id IN ?", resourceIDs).Limit(2000).Find(&rows).Error
	resources := make([]storagedto.Resource, len(rows))
	for i := range rows {
		resources[i] = storagedto.Resource(rows[i])
	}
	return resources, err
}
