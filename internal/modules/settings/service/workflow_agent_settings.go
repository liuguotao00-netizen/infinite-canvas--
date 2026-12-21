package service

import (
	"encoding/json"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/settings/repository"
)

// WorkflowAgentSettings 是工作流 Agent 草稿生成所需的系统提示词投影。
type WorkflowAgentSettings struct {
	SystemPrompt string
}

// ReadWorkflowAgentSettings 读取并归一化工作流 Agent 设置，不暴露 settings/model。
func ReadWorkflowAgentSettings(db *gorm.DB) (WorkflowAgentSettings, error) {
	s, err := repository.GetSettings[json.RawMessage](db)
	if err != nil {
		return WorkflowAgentSettings{}, err
	}
	public := NormalizePublicSetting(s.Public)
	return WorkflowAgentSettings{
		SystemPrompt: public.ModelChannel.SystemPrompts.WorkflowAgent,
	}, nil
}
