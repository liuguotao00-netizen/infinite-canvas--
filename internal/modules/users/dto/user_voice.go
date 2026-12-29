package dto

// UserVoiceSourceType 表示个人音色记录的来源类型。
const (
	UserVoiceSourceFavorite  = "favorite"
	UserVoiceSourceDesigned  = "designed"
	UserVoiceSourceCloned    = "cloned"
	UserVoiceSourceReference = "reference"
)

// UserVoice 对外暴露的个人音色库项 DTO（零 GORM 标签）。
type UserVoice struct {
	ID                string `json:"id"`
	UserID            string `json:"userId"`
	Name              string `json:"name"`
	Provider          string `json:"provider"`
	VoiceID           string `json:"voiceId"`
	SourceType        string `json:"sourceType"`
	Description       string `json:"description"`
	PreviewText       string `json:"previewText"`
	SampleResourceKey string `json:"sampleResourceKey"`
	SampleURL         string `json:"sampleUrl"`
	IsFavorite        bool   `json:"isFavorite"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

// CreateUserVoiceRequest 创建个人音色记录请求载荷。
type CreateUserVoiceRequest struct {
	Name              string `json:"name"`
	Provider          string `json:"provider"`
	VoiceID           string `json:"voiceId"`
	SourceType        string `json:"sourceType"`
	Description       string `json:"description"`
	PreviewText       string `json:"previewText"`
	SampleResourceKey string `json:"sampleResourceKey"`
	SampleURL         string `json:"sampleUrl"`
	IsFavorite        *bool  `json:"isFavorite,omitempty"`
}

// UpdateUserVoiceRequest 局部更新个人音色记录请求载荷。
type UpdateUserVoiceRequest struct {
	Name              *string `json:"name,omitempty"`
	Provider          *string `json:"provider,omitempty"`
	VoiceID           *string `json:"voiceId,omitempty"`
	SourceType        *string `json:"sourceType,omitempty"`
	Description       *string `json:"description,omitempty"`
	PreviewText       *string `json:"previewText,omitempty"`
	SampleResourceKey *string `json:"sampleResourceKey,omitempty"`
	SampleURL         *string `json:"sampleUrl,omitempty"`
	IsFavorite        *bool   `json:"isFavorite,omitempty"`
}
