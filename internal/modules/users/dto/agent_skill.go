package dto

const (
	AgentSkillSourceSystem = "system"
	AgentSkillSourceUser   = "user"
)

// AgentSkill 可由用户主动选择的 Agent 工作流说明。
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
