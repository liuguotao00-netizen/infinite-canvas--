package model

// StorageLocation 不可变对象存储地址。凭据可同 digest 原地轮换，对象始终绑 location ID。
type StorageLocation struct {
	ID             string `json:"id" gorm:"primaryKey;size:64"`
	Scope          string `json:"scope" gorm:"size:16;uniqueIndex:idx_storage_locations_identity,priority:1"`
	OwnerID        string `json:"ownerId" gorm:"size:64;uniqueIndex:idx_storage_locations_identity,priority:2"`
	Provider       string `json:"provider" gorm:"size:24;uniqueIndex:idx_storage_locations_identity,priority:3"`
	LocationDigest string `json:"-" gorm:"size:64;uniqueIndex:idx_storage_locations_identity,priority:4"`
	ValueJSON      string `json:"-" gorm:"type:text"`
	Active         bool   `json:"active"`
	CreatedAt      string `json:"createdAt" gorm:"size:64"`
	UpdatedAt      string `json:"updatedAt" gorm:"size:64"`
}

// StorageSetting 是 storage 模块自有的单行存储配置（ID 固定 platform），
// ValueJSON 保存加密后的 PrivateStorageSetting JSON，与 settings 聚合彻底解耦。
type StorageSetting struct {
	ID        string `json:"id" gorm:"primaryKey;size:32"`
	ValueJSON string `json:"-" gorm:"type:text"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}
