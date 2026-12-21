package skills

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。
type AgentSkill struct {
	ID              string           `json:"id"`
	OwnerUserID     string           `json:"ownerUserId"`
	Source          string           `json:"source"`
	Name            string           `json:"name"`
	Description     string           `json:"description"`
	CoverURL        string           `json:"coverUrl"`
	CoverStorageKey string           `json:"coverStorageKey"`
	Content         string           `json:"content"`
	Enabled         bool             `json:"enabled"`
	Sort            int              `json:"sort"`
	CreatedAt       string           `json:"createdAt"`
	UpdatedAt       string           `json:"updatedAt"`
	HasFiles        bool             `json:"hasFiles"`
	Files           []AgentSkillFile `json:"files,omitempty"`
}

type AgentSkillFile struct {
	SkillID   string `json:"-"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
	Sort      int    `json:"sort"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}
