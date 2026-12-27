package model

// Models 返回 storage 模块全部持久化表模型（共 10 张表），供架构物理 schema 校验收集。
func Models() []any {
	return []any{
		&Resource{},
		&ResourceReference{},
		&StorageSetting{},
		&StorageLocation{},
		&UserStorageGrant{},
		&UserStorageState{},
		&UserDailyUploadUsage{},
		&UploadReservation{},
		&ResourceOffloadJob{},
		&ResourceDeletionJob{},
	}
}
