package dto

const (
	AgentSkillFileKindFolder = "folder"
	AgentSkillFileKindFile   = "file"
)

// AgentSkillFile 保存系统 Skill 的附属目录和文件；根 SKILL.md 继续使用 AgentSkill.Content。
type AgentSkillFile struct {
	SkillID   string `json:"-"`
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Content   string `json:"content"`
	Sort      int    `json:"sort"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}
