package model

import "time"

// GenerationPolicy 持久化单行生成前置安全与图像压缩策略（表 generation_policies，归属 generation 模块自治）。
type GenerationPolicy struct {
	ID         string    `gorm:"primaryKey;size:32"`
	PolicyJSON string    `gorm:"type:text;not null"`
	UpdatedBy  string    `gorm:"size:64;not null;default:''"`
	UpdatedAt  time.Time `gorm:"not null"`
}

func (GenerationPolicy) TableName() string { return "generation_policies" }
