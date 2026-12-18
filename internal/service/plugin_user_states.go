package service

import (
	"fmt"
	"mfncanvas/internal/service/audit"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func PluginStatesForUser(actor model.AuthUser) (map[string]PluginStateView, error) {
	items := Plugins()
	result := make(map[string]PluginStateView, len(items)+len(officialApplicationPolicies))
	for _, pluginID := range knownPluginIDsFromList(items) {
		state, err := pluginStateForUserWithItems(actor, pluginID, items)
		if err != nil {
			return nil, err
		}
		result[pluginID] = state
	}
	return result, nil
}

func knownPluginIDsFromList(items []AdminPluginListItem) []string {
	seen := make(map[string]struct{}, len(items)+len(officialApplicationPolicies)+len(systemPaymentPolicies))
	ids := make([]string, 0)
	for id := range officialApplicationPolicies {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range systemPaymentPolicies {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range systemSMSPolicies {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, item := range items {
		if _, ok := seen[item.Manifest.ID]; ok {
			continue
		}
		seen[item.Manifest.ID] = struct{}{}
		ids = append(ids, item.Manifest.ID)
	}
	return ids
}

func runtimePluginByID(items []AdminPluginListItem, pluginID string) (AdminPluginListItem, bool) {
	for _, item := range items {
		if item.Manifest.ID == pluginID {
			return item, true
		}
	}
	return AdminPluginListItem{}, false
}

func pluginStateForUser(actor model.AuthUser, pluginID string) (PluginStateView, error) {
	return pluginStateForUserWithItems(actor, pluginID, Plugins())
}

func pluginStateForUserWithItems(actor model.AuthUser, pluginID string, items []AdminPluginListItem) (PluginStateView, error) {
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !isKnownRuntimeOptionalPlugin(pluginID) {
		return PluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := pluginManagement(pluginID, source)
	platformAvailable := policy.Kind == PluginKindApplication
	if hasRuntime && policy.ActivationScope == PluginScopeSystem {
		platformAvailable = runtimePlugin.Status == "enabled"
	}
	if row, err := repository.PluginPlatformState(pluginID); err != nil {
		return PluginStateView{}, fmt.Errorf("读取插件平台状态：%w", err)
	} else if row != nil {
		platformAvailable = row.Available
	}
	userEnabled := false
	userConfigured := false
	if policy.ActivationScope == PluginScopeUser && strings.TrimSpace(actor.ID) != "" {
		if userState, err := repository.UserPluginState(actor.ID, pluginID); err != nil {
			return PluginStateView{}, fmt.Errorf("读取用户插件状态：%w", err)
		} else if userState != nil {
			userEnabled, userConfigured = userState.Enabled, true
		}
		if !userConfigured {
			if pluginID == PluginMediaConversion || pluginID == PluginUserFeedback {
				userEnabled = true
			} else if hasRuntime && pluginID == WorkflowPluginRunningHub {
				userEnabled = runtimePlugin.Status == "enabled"
			}
		}
	}
	effective := platformAvailable
	if policy.ActivationScope == PluginScopeUser {
		effective = platformAvailable && userEnabled
	}
	state := PluginStateView{
		PluginID: pluginID, PlatformAvailable: platformAvailable,
		UserEnabled: userEnabled, UserConfigured: userConfigured, EffectiveEnabled: effective,
		CanToggle:    policy.ActivationScope == PluginScopeUser && platformAvailable,
		CanConfigure: policy.ConfigurationScope == PluginConfigurationUser && platformAvailable,
	}
	if !platformAvailable {
		state.BlockedReason = "管理员已停用该插件"
	} else if policy.ActivationScope == PluginScopeSystem {
		state.BlockedReason = "系统插件由管理员统一管理"
	}
	return state, nil
}

func SetUserPluginEnabled(actor model.AuthUser, pluginID string, enabled bool) (PluginStateView, error) {
	if strings.TrimSpace(actor.ID) == "" {
		return PluginStateView{}, ForbiddenError("请先登录")
	}
	current, err := pluginStateForUser(actor, pluginID)
	if err != nil {
		return PluginStateView{}, err
	}
	runtimePlugin, hasRuntime := runtimePluginByID(Plugins(), pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	}
	if pluginManagement(pluginID, source).ActivationScope != PluginScopeUser {
		return PluginStateView{}, ForbiddenError("系统插件只能由管理员统一管理")
	}
	if !current.PlatformAvailable {
		return PluginStateView{}, ForbiddenError("管理员已停用该插件")
	}
	now := time.Now().UTC()
	if err := repository.SaveUserPluginState(&model.UserPluginState{
		ID: newID("ups"), UserID: actor.ID, PluginID: pluginID, Enabled: enabled, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return PluginStateView{}, fmt.Errorf("保存用户插件状态：%w", err)
	}
	return pluginStateForUser(actor, pluginID)
}

func AdminPluginStates() (map[string]AdminPluginStateView, error) {
	states, err := PluginStatesForUser(model.AuthUser{Role: model.UserRoleAdmin})
	if err != nil {
		return nil, err
	}
	counts, err := repository.EnabledPluginUserCounts()
	if err != nil {
		return nil, fmt.Errorf("统计插件启用用户数：%w", err)
	}
	result := make(map[string]AdminPluginStateView, len(states))
	for pluginID, state := range states {
		result[pluginID] = AdminPluginStateView{PluginStateView: state, EnabledUserCount: counts[pluginID]}
	}
	return result, nil
}

func AdminSetPluginPlatformAvailability(actor model.AuthUser, pluginID string, available bool) (AdminPluginStateView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminPluginStateView{}, err
	}
	items := Plugins()
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !isKnownRuntimeOptionalPlugin(pluginID) {
		return AdminPluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := pluginManagement(pluginID, source)
	previousRuntimeEnabled := false
	runtimeChanged := false
	syncSystemRuntime := policy.ActivationScope == PluginScopeSystem && (hasRuntime || pluginID != PluginOfficialAssetLibrary)
	syncApplicationRuntime := policy.Kind == PluginKindApplication && hasRuntime
	if syncSystemRuntime {
		if !hasRuntime {
			return AdminPluginStateView{}, fmt.Errorf("插件 %q 缺少运行时", pluginID)
		}
		center, err := mustPluginCenter()
		if err != nil {
			return AdminPluginStateView{}, err
		}
		previousRuntimeEnabled = runtimePlugin.Status == "enabled"
		if _, err := center.SetEnabled(pluginID, available); err != nil {
			return AdminPluginStateView{}, err
		}
		runtimeChanged = previousRuntimeEnabled != available
	} else if syncApplicationRuntime {
		center, err := mustPluginCenter()
		if err != nil {
			return AdminPluginStateView{}, err
		}
		previousRuntimeEnabled = runtimePlugin.Status == "enabled"
		if _, err := center.SetEnabled(pluginID, available); err != nil {
			return AdminPluginStateView{}, err
		}
		runtimeChanged = previousRuntimeEnabled != available
	}
	now := time.Now().UTC()
	if err := repository.SavePluginPlatformState(&model.PluginPlatformState{
		PluginID: pluginID, Available: available, UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		if runtimeChanged {
			if center, centerErr := mustPluginCenter(); centerErr == nil {
				_, _ = center.SetEnabled(pluginID, previousRuntimeEnabled)
			}
		}
		return AdminPluginStateView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	states, err := AdminPluginStates()
	if err != nil {
		return AdminPluginStateView{}, err
	}
	view := states[pluginID]
	_ = audit.AppendAdminAudit(actor.ID, "plugin.availability.update", "plugin", pluginID, "更新插件平台可用性", map[string]any{
		"available": available,
		"source":    source,
	})
	return view, nil
}
