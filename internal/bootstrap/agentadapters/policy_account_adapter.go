package agentadapters

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	userssvc "mfncanvas/internal/modules/users/service"
)

func dbWithContext(store *gorm.DB, ctx context.Context) *gorm.DB {
	if store == nil || ctx == nil {
		return store
	}
	return store.WithContext(ctx)
}

// AccountGuardAdapter 通过 users 模块公开只读能力校验账号是否仍可用于 Agent 副作用。
// 查询失败显式返回错误，不得当作仍活跃或已停用。
type AccountGuardAdapter struct {
	Store *gorm.DB
}

// IsUserActive 检查指定账号当前是否处于活跃状态（fail-closed）。
func (a AccountGuardAdapter) IsUserActive(ctx context.Context, userID string) (bool, error) {
	if a.Store == nil {
		return false, errors.New("用户状态检查未配置")
	}
	return userssvc.UserActive(dbWithContext(a.Store, ctx), strings.TrimSpace(userID))
}

// RuntimePolicyAdapter 读取 settings 运行时策略窄投影。
type RuntimePolicyAdapter struct {
	Store *gorm.DB
}

// ReadRuntimePolicy 返回 Agent 单步输出上限、超时与历史容量上限配置。
func (a RuntimePolicyAdapter) ReadRuntimePolicy(ctx context.Context) (agentdto.RuntimePolicyInfo, error) {
	policy, err := settingssvc.ReadRuntimePolicy(dbWithContext(a.Store, ctx))
	if err != nil {
		return agentdto.RuntimePolicyInfo{}, err
	}
	return agentdto.RuntimePolicyInfo{
		AgentStepMaxOutputTokens: policy.Resource.AgentStepMaxOutputTokens,
		AgentStepTimeoutSeconds:  policy.Resource.AgentStepTimeoutSeconds,
		AgentHistoryMB:           policy.Resource.AgentHistoryMB,
	}, nil
}

// ToolPolicyAdapter 将 settings 中的平台级 Agent 工具策略适配为 Agent 端口。
type ToolPolicyAdapter struct {
	Settings settingsapp.Service
}

// ReadToolPolicy 读取平台级工具禁用列表与当前版本号。
func (a ToolPolicyAdapter) ReadToolPolicy(ctx context.Context) (agentdto.ToolPolicy, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return agentdto.ToolPolicy{}, err
		}
	}
	policy, err := a.Settings.AgentToolPolicy()
	if err != nil {
		return agentdto.ToolPolicy{}, err
	}
	return agentdto.ToolPolicy{Revision: policy.Revision, DisabledTools: append([]string{}, policy.DisabledTools...)}, nil
}

// SaveToolPolicy 带乐观锁版本保存平台级工具禁用列表。
func (a ToolPolicyAdapter) SaveToolPolicy(ctx context.Context, actorID string, expectedRevision int64, disabledTools []string) (agentdto.ToolPolicy, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return agentdto.ToolPolicy{}, err
		}
	}
	saved, err := a.Settings.SaveAgentToolPolicy(actorID, expectedRevision, disabledTools)
	if err != nil {
		return agentdto.ToolPolicy{}, err
	}
	return agentdto.ToolPolicy{Revision: saved.Revision, DisabledTools: append([]string{}, saved.DisabledTools...)}, nil
}

// TurnUsageAdapter 将 billing 与 generation 的轮次占用统计适配为 Agent TurnUsagePort，
// Agent 模块不直接依赖其他业务模块；统计失败必须显式返回，不得当作零占用。
type TurnUsageAdapter struct {
	Store *gorm.DB
}

// TurnUsage 返回同一账号在指定 Agent 轮次内已占用的可信积分与媒体用量。
func (a TurnUsageAdapter) TurnUsage(ctx context.Context, userID, agentTurnID string) (agentdto.TurnUsage, error) {
	db := dbWithContext(a.Store, ctx)
	held, err := billingsvc.HeldCreditsForAgentTurn(db, userID, agentTurnID)
	if err != nil {
		return agentdto.TurnUsage{}, err
	}
	tasks, videoSeconds, err := generationsvc.TurnMediaUsage(db, userID, agentTurnID)
	if err != nil {
		return agentdto.TurnUsage{}, err
	}
	return agentdto.TurnUsage{HeldCreditsMicrocredits: held, MediaTasks: tasks, VideoSeconds: videoSeconds}, nil
}

// SkillAdapter 使用 users 模块批量 Skill 目录与按需读文件能力实现 SkillPort（无 N+1 查表）。
type SkillAdapter struct {
	Store *gorm.DB
}

// ListAvailableSkills 批量加载当前用户可用的全部已启用系统与个人 Skill 元数据及附属文件路径索引。
func (a SkillAdapter) ListAvailableSkills(ctx context.Context, userID string) ([]agentdto.SkillCatalogEntry, error) {
	items, filePathsByID, err := userssvc.ListAvailableAgentSkillCatalog(dbWithContext(a.Store, ctx), userID)
	if err != nil {
		return nil, err
	}
	result := make([]agentdto.SkillCatalogEntry, 0, len(items))
	for _, item := range items {
		result = append(result, agentdto.SkillCatalogEntry{
			ID:          item.ID,
			Name:        item.Name,
			Source:      item.Source,
			Description: item.Description,
			UpdatedAt:   item.UpdatedAt,
			FilePaths:   filePathsByID[item.ID],
		})
	}
	return result, nil
}

// ReadSkillFile 按需读取本轮可用技能的 SKILL.md 主正文或附属参考文件。
func (a SkillAdapter) ReadSkillFile(ctx context.Context, userID, skillID, filePath string) (string, error) {
	file, err := userssvc.ReadAvailableAgentSkillFile(dbWithContext(a.Store, ctx), userID, skillID, filePath)
	if err != nil {
		return "", err
	}
	return file.Content, nil
}
