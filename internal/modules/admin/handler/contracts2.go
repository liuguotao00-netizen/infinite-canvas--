package admin

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。
type ApiCallStatus string

type APICallGenerationContent struct {
	Prompt     string                       `json:"prompt"`
	References []APICallGenerationReference `json:"references"`
	Source     string                       `json:"source"`
	Incomplete bool                         `json:"incomplete"`
	Note       string                       `json:"note,omitempty"`
}

type APICallGenerationReference struct {
	ID                string `json:"id"`
	Kind              string `json:"kind"`
	Label             string `json:"label"`
	Name              string `json:"name"`
	Role              string `json:"role,omitempty"`
	Available         bool   `json:"available"`
	UnavailableReason string `json:"unavailableReason,omitempty"`
	MediaURL          string `json:"mediaUrl,omitempty"`
}

type ProviderTaskRecoveryItem struct {
	LogID          string `json:"logId"`
	Recovered      bool   `json:"recovered"`
	ProviderStatus string `json:"providerStatus,omitempty"`
	Error          string `json:"error,omitempty"`
}
