package skills

import (
	context "context"
	usersdto "mfncanvas/internal/modules/users/dto"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	AgentSkillUseCases AgentSkillUseCases
}

type AgentSkillUseCases struct {
	ListEnabledSystemAgentSkills    func() ([]usersdto.AgentSkill, error)
	ReadEnabledSystemAgentSkillFile func(id string, filePath string) (usersdto.AgentSkillFile, error)
	ListCurrentUserAgentSkills      func(ctx context.Context) ([]usersdto.AgentSkill, error)
	SaveCurrentUserAgentSkill       func(ctx context.Context, input usersdto.AgentSkill) (usersdto.AgentSkill, error)
	DeleteCurrentUserAgentSkill     func(ctx context.Context, id string) error
	ListSystemAgentSkills           func() ([]usersdto.AgentSkill, error)
	ListSystemAgentSkillFiles       func(id string) ([]usersdto.AgentSkillFile, error)
	SaveSystemAgentSkill            func(input usersdto.AgentSkill) (usersdto.AgentSkill, error)
	DeleteSystemAgentSkill          func(id string) error
}
