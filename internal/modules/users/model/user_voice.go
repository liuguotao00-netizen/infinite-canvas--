package model

// UserVoice 持久化用户个人音色库记录（涵盖收藏渠道音色、文字描述设计音色与参考录音克隆音色）。
type UserVoice struct {
	ID                string `json:"id" gorm:"primaryKey;size:80"`
	UserID            string `json:"userId" gorm:"size:64;not null;index:idx_user_voices_user_updated,priority:1"`
	Name              string `json:"name" gorm:"size:120;not null"`
	Provider          string `json:"provider" gorm:"size:64;not null;default:''"`
	VoiceID           string `json:"voiceId" gorm:"size:191;not null;default:''"`
	SourceType        string `json:"sourceType" gorm:"size:32;not null"`
	Description       string `json:"description" gorm:"type:text"`
	PreviewText       string `json:"previewText" gorm:"type:text"`
	SampleResourceKey string `json:"sampleResourceKey" gorm:"size:255;not null;default:''"`
	SampleURL         string `json:"sampleUrl" gorm:"type:text"`
	IsFavorite        bool   `json:"isFavorite" gorm:"not null;default:false"`
	CreatedAt         string `json:"createdAt" gorm:"size:64;not null"`
	UpdatedAt         string `json:"updatedAt" gorm:"size:64;not null;index:idx_user_voices_user_updated,priority:2"`
}
