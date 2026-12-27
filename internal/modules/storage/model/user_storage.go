package model

// UserStorageGrant 账号文件扩容（管理员赠送或购买）。
type UserStorageGrant struct {
	ID             string `json:"id" gorm:"primaryKey"`
	UserID         string `json:"userId" gorm:"index;size:64"`
	Source         string `json:"source" gorm:"size:32;index"`
	Bytes          int64  `json:"bytes"`
	DurationDays   int    `json:"durationDays"`
	StartsAt       string `json:"startsAt" gorm:"size:64"`
	ExpiresAt      string `json:"expiresAt" gorm:"size:64"`
	Note           string `json:"note" gorm:"type:text"`
	CreatedBy      string `json:"createdBy" gorm:"size:64"`
	CreatedAt      string `json:"createdAt" gorm:"size:64"`
	RevokedAt      string `json:"revokedAt" gorm:"size:64"`
	RevokedBy      string `json:"revokedBy" gorm:"size:64"`
	RevokeReason   string `json:"revokeReason" gorm:"type:text"`
	PaymentOrderID string `json:"paymentOrderId" gorm:"index;size:64"`
	ProductID      string `json:"productId" gorm:"size:64"`
	ProductName    string `json:"productName" gorm:"size:191"`
	ReferenceKey   string `json:"referenceKey" gorm:"uniqueIndex;size:191"`
}

// UserStorageState 文件超额观察点（宽限→只读）。
type UserStorageState struct {
	UserID         string `json:"userId" gorm:"primaryKey;size:64"`
	OverLimitSince string `json:"overLimitSince" gorm:"size:64"`
	UpdatedAt      string `json:"updatedAt" gorm:"size:64"`
}

// UserDailyUploadUsage UTC 日上传累计。
type UserDailyUploadUsage struct {
	UserID    string `json:"userId" gorm:"primaryKey;size:64"`
	Day       string `json:"day" gorm:"primaryKey;size:16"`
	Bytes     int64  `json:"bytes"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}

// UploadReservation 整包/分片上传与生成结果占坑；active 状态按 reserved_bytes 计入配额预留。
type UploadReservation struct {
	ID                string `json:"id" gorm:"primaryKey"`
	UserID            string `json:"userId" gorm:"index;size:64"`
	Size              int64  `json:"size"`
	ReservedBytes     int64  `json:"reservedBytes"`
	Day               string `json:"day" gorm:"size:16"`
	Kind              string `json:"kind" gorm:"size:16"`
	Status            string `json:"status" gorm:"size:16;index"`
	ExpiresAt         string `json:"expiresAt" gorm:"size:64;index"`
	ConsumedAt        string `json:"consumedAt" gorm:"size:64"`
	ResourceID        string `json:"resourceId" gorm:"size:64"`
	StorageLocationID string `json:"storageLocationId,omitempty" gorm:"size:64"`
	ObjectKey         string `json:"objectKey,omitempty" gorm:"type:text"`
	MultipartUploadID string `json:"multipartUploadId,omitempty" gorm:"size:256"`
	PartsJSON         string `json:"-" gorm:"type:text"`
	CreatedAt         string `json:"createdAt" gorm:"size:64"`
}
