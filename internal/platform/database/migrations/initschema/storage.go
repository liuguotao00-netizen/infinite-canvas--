package initschema

// StorageObject 仅作 in-memory 定位辅助（如按 LocationID/ProviderID 匹配厂商）。
// 媒体真相源是 Resource；不再迁移/写入 storage_objects 表。
type StorageObject struct {
	ID         string `json:"id" gorm:"primaryKey"`
	LocationID string `json:"locationId" gorm:"index;size:64"`
	ProviderID string `json:"providerId" gorm:"index"`
	Vendor     string `json:"vendor" gorm:"size:32;index"`
	Endpoint   string `json:"endpoint" gorm:"size:512"`
	Bucket     string `json:"bucket" gorm:"size:191"`
	ObjectKey  string `json:"objectKey" gorm:"size:1024"`
	Kind       string `json:"kind" gorm:"size:24;index"`
	MimeType   string `json:"mimeType" gorm:"size:191"`
	Bytes      int64  `json:"bytes"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	SHA256     string `json:"sha256" gorm:"size:64"`
	Direct     bool   `json:"direct"`
	CreatedBy  string `json:"createdBy" gorm:"index"`
	CreatedAt  string `json:"createdAt" gorm:"size:64"`
	DeletedAt  string `json:"deletedAt" gorm:"size:64"`
}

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

// StorageSetting 是 storage 模块自有的存储设置行（ID 固定 platform），凭据加密后存 ValueJSON。
type StorageSetting struct {
	ID        string `json:"id" gorm:"primaryKey;size:32"`
	ValueJSON string `json:"-" gorm:"type:text"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}

func (StorageSetting) TableName() string { return "storage_settings" }
