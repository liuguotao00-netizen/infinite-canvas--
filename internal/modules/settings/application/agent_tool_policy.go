package application

import (
	"encoding/json"
	"strings"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

// AgentToolPolicy 读取平台级 Agent 工具开关配置。
func (svc Service) AgentToolPolicy() (settingsdto.AgentToolPolicy, error) {
	return settingsservice.GetAgentToolPolicy(svc.store)
}

// SaveAgentToolPolicy 在单事务内按 expectedRevision 校验版本、写入并强制记录管理端审计；
// 禁止空 actorID 静默跳过审计。
func (svc Service) SaveAgentToolPolicy(actorID string, expectedRevision int64, disabledTools []string) (settingsdto.AgentToolPolicy, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return settingsdto.AgentToolPolicy{}, kernel.Forbidden("缺少管理员身份标识")
	}
	if expectedRevision < settingsservice.DefaultAgentToolPolicyRevision {
		return settingsdto.AgentToolPolicy{}, kernel.BadRequest("expectedRevision 无效")
	}
	if disabledTools == nil {
		disabledTools = []string{}
	}
	var saved settingsdto.AgentToolPolicy
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		repository := settingsrepository.NewStore(tx)
		key := string(settingsdto.SettingKeyAgentToolPolicy)
		defaultRaw, err := json.Marshal(settingsservice.DefaultAgentToolPolicy())
		if err != nil {
			return err
		}
		if err := repository.EnsureSettingByKey(key, defaultRaw, kernel.Now()); err != nil {
			return err
		}
		raw, found, err := repository.GetSettingByKeyForUpdate(key)
		if err != nil {
			return err
		}
		current := settingsservice.DefaultAgentToolPolicy()
		if found && len(raw) > 0 {
			if err := json.Unmarshal(raw, &current); err != nil {
				return kernel.NewAppError(500, "Agent 工具配置格式无效")
			}
		}
		current = settingsservice.NormalizeAgentToolPolicy(current)
		if current.Revision != expectedRevision {
			return kernel.Conflict("Agent 工具配置已被其他管理员修改，请刷新后重新确认")
		}
		next := settingsservice.NormalizeAgentToolPolicy(settingsdto.AgentToolPolicy{
			Revision:      current.Revision + 1,
			DisabledTools: disabledTools,
		})
		if err := settingsservice.SaveAgentToolPolicy(tx, next); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actorID, "agent_tool_policy.update", "system_setting", key, "更新 Agent 工具配置", map[string]any{
			"before": current, "after": next, "revision": next.Revision,
		}); err != nil {
			return err
		}
		saved = next
		return nil
	})
	if err != nil {
		return settingsdto.AgentToolPolicy{}, err
	}
	return saved, nil
}
