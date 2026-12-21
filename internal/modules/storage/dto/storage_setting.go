package dto

// StorageSetting 是 storage 模块自有的单行存储配置（ID 固定 platform），
// ValueJSON 保存加密后的 PrivateStorageSetting JSON，与 settings 聚合彻底解耦。
type StorageSetting struct {
	ID        string `json:"id" gorm:"primaryKey;size:32"`
	ValueJSON string `json:"-" gorm:"type:text"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}

func (StorageSetting) TableName() string { return "storage_settings" }
