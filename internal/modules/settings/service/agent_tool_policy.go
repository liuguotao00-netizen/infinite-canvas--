package service

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsrepository "mfncanvas/internal/modules/settings/repository"
)

// DefaultAgentToolPolicyRevision 是缺配置时的初始版本号。
const DefaultAgentToolPolicyRevision int64 = 1

// DefaultAgentToolPolicy 返回默认值：全部服务端工具启用。
func DefaultAgentToolPolicy() settingsdto.AgentToolPolicy {
	return settingsdto.AgentToolPolicy{Revision: DefaultAgentToolPolicyRevision, DisabledTools: []string{}}
}

// NormalizeAgentToolPolicy 归一化版本号与禁用列表（去空白、去重、稳定排序）。
func NormalizeAgentToolPolicy(value settingsdto.AgentToolPolicy) settingsdto.AgentToolPolicy {
	if value.Revision < DefaultAgentToolPolicyRevision {
		value.Revision = DefaultAgentToolPolicyRevision
	}
	seen := make(map[string]bool, len(value.DisabledTools))
	disabled := make([]string, 0, len(value.DisabledTools))
	for _, name := range value.DisabledTools {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		disabled = append(disabled, name)
	}
	sort.Strings(disabled)
	value.DisabledTools = disabled
	return value
}

// GetAgentToolPolicy 读取平台级 Agent 工具策略，缺配置时返回默认值。
func GetAgentToolPolicy(store *gorm.DB) (settingsdto.AgentToolPolicy, error) {
	raw, found, err := settingsrepository.NewStore(store).GetSettingByKey(string(settingsdto.SettingKeyAgentToolPolicy))
	if err != nil {
		return settingsdto.AgentToolPolicy{}, err
	}
	if !found || len(raw) == 0 {
		return DefaultAgentToolPolicy(), nil
	}
	value := DefaultAgentToolPolicy()
	if json.Unmarshal(raw, &value) != nil {
		return settingsdto.AgentToolPolicy{}, errors.New("Agent 工具配置格式无效")
	}
	return NormalizeAgentToolPolicy(value), nil
}

// SaveAgentToolPolicy 写入策略 JSON；调用方负责事务与并发版本校验。
func SaveAgentToolPolicy(store *gorm.DB, value settingsdto.AgentToolPolicy) error {
	value = NormalizeAgentToolPolicy(value)
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return settingsrepository.NewStore(store).SaveSettingByKey(string(settingsdto.SettingKeyAgentToolPolicy), raw, time.Now().UTC().Format(time.RFC3339))
}
