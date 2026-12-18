package model

import "gorm.io/gorm"

type VideoGenerationLog struct {
	ID           string `json:"id" gorm:"primaryKey"`
	UserID       string `json:"userId" gorm:"index;index:idx_video_generation_logs_user_deleted_created,priority:1;index:idx_video_generation_logs_user_storage,priority:1"`
	TaskID       string `json:"taskId" gorm:"index"`
	VideoID      string `json:"videoId" gorm:"index"`
	Status       string `json:"status" gorm:"index"`
	PayloadJSON  string `json:"payloadJson" gorm:"type:text"`
	CreatedAt    string `json:"createdAt" gorm:"index;index:idx_video_generation_logs_user_deleted_created,priority:3"`
	UpdatedAt    string `json:"updatedAt" gorm:"index"`
	DeletedAt    string `json:"deletedAt" gorm:"index;index:idx_video_generation_logs_user_deleted_created,priority:2"`
	StorageBytes int64  `json:"-" gorm:"not null;default:0;index:idx_video_generation_logs_user_storage,priority:2"`
}

func (l *VideoGenerationLog) BeforeCreate(tx *gorm.DB) error {
	l.syncCountedStorageBytes()
	return nil
}

func (l *VideoGenerationLog) BeforeSave(tx *gorm.DB) error {
	l.syncCountedStorageBytes()
	return nil
}

type ImageGenerationLog struct {
	ID           string `json:"id" gorm:"primaryKey"`
	UserID       string `json:"userId" gorm:"index;index:idx_image_generation_logs_user_deleted_created,priority:1;index:idx_image_generation_logs_user_storage,priority:1"`
	TaskID       string `json:"taskId" gorm:"index"`
	ImageID      string `json:"imageId" gorm:"index"`
	Status       string `json:"status" gorm:"index"`
	PayloadJSON  string `json:"payloadJson" gorm:"type:text"`
	CreatedAt    string `json:"createdAt" gorm:"index;index:idx_image_generation_logs_user_deleted_created,priority:3"`
	UpdatedAt    string `json:"updatedAt" gorm:"index"`
	DeletedAt    string `json:"deletedAt" gorm:"index;index:idx_image_generation_logs_user_deleted_created,priority:2"`
	StorageBytes int64  `json:"-" gorm:"not null;default:0;index:idx_image_generation_logs_user_storage,priority:2"`
}

func (l *ImageGenerationLog) BeforeCreate(tx *gorm.DB) error {
	l.syncCountedStorageBytes()
	return nil
}

func (l *ImageGenerationLog) BeforeSave(tx *gorm.DB) error {
	l.syncCountedStorageBytes()
	return nil
}