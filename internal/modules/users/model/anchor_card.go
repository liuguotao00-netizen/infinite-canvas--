package model

import "time"

// CharacterCard 持久化用户跨画布角色/模特档案卡（逻辑关联 user_voices，含乐观锁 revision）。
type CharacterCard struct {
	ID               string    `json:"id" gorm:"primaryKey;size:80"`
	UserID           string    `json:"userId" gorm:"size:64;not null;index:idx_character_cards_user_updated,priority:1"`
	Name             string    `json:"name" gorm:"size:120;not null"`
	Role             string    `json:"role" gorm:"size:120;not null;default:''"`
	CoverResourceKey string    `json:"coverResourceKey" gorm:"size:255;not null;default:''"`
	SelectedOutfitID string    `json:"selectedOutfitId" gorm:"size:80;not null;default:''"`
	VoiceID          string    `json:"voiceId" gorm:"size:80;not null;default:''"`
	DefinitionJSON   string    `json:"definitionJson" gorm:"type:text;not null;default:'{}'"`
	Revision         int       `json:"revision" gorm:"type:integer;not null;default:1"`
	CreatedAt        time.Time `json:"createdAt" gorm:"type:timestamptz;not null;default:CURRENT_TIMESTAMP"`
	UpdatedAt        time.Time `json:"updatedAt" gorm:"type:timestamptz;not null;default:CURRENT_TIMESTAMP;index:idx_character_cards_user_updated,priority:2"`
}

// ProductCard 持久化用户跨画布商品/SKU 事实卡（含透明抠图槽位与乐观锁 revision）。
type ProductCard struct {
	ID               string    `json:"id" gorm:"primaryKey;size:80"`
	UserID           string    `json:"userId" gorm:"size:64;not null;index:idx_product_cards_user_updated,priority:1"`
	Name             string    `json:"name" gorm:"size:120;not null"`
	CoverResourceKey string    `json:"coverResourceKey" gorm:"size:255;not null;default:''"`
	DefinitionJSON   string    `json:"definitionJson" gorm:"type:text;not null;default:'{}'"`
	Revision         int       `json:"revision" gorm:"type:integer;not null;default:1"`
	CreatedAt        time.Time `json:"createdAt" gorm:"type:timestamptz;not null;default:CURRENT_TIMESTAMP"`
	UpdatedAt        time.Time `json:"updatedAt" gorm:"type:timestamptz;not null;default:CURRENT_TIMESTAMP;index:idx_product_cards_user_updated,priority:2"`
}
