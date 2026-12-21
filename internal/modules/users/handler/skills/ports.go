package skills

import (
	context "context"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	AgentSkillUseCases AgentSkillUseCases
}

type AgentSkillUseCases struct {
	ListEnabledSystemAgentSkills    func() ([]AgentSkill, error)
	ReadEnabledSystemAgentSkillFile func(id string, filePath string) (AgentSkillFile, error)
	ListCurrentUserAgentSkills      func(ctx context.Context) ([]AgentSkill, error)
	SaveCurrentUserAgentSkill       func(ctx context.Context, input AgentSkill) (AgentSkill, error)
	DeleteCurrentUserAgentSkill     func(ctx context.Context, id string) error
	ListSystemAgentSkills           func() ([]AgentSkill, error)
	ListSystemAgentSkillFiles       func(id string) ([]AgentSkillFile, error)
	SaveSystemAgentSkill            func(input AgentSkill) (AgentSkill, error)
	DeleteSystemAgentSkill          func(id string) error
}
