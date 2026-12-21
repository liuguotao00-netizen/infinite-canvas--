package application

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	adminservice "mfncanvas/internal/modules/admin/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

func (svc Plugins) PluginStatesForUser(actor usersdto.Actor) (map[string]adminservice.PluginStateView, error) {
	store := svc.store
	items := svc.Plugins()
	result := make(map[string]adminservice.PluginStateView, len(items)+len(adminservice.OfficialApplicationPolicies()))
	for _, pluginID := range knownPluginIDsFromList(items) {
		state, err := pluginStateForUserWithItems(store, actor, pluginID, items)
		if err != nil {
			return nil, err
		}
		result[pluginID] = state
	}
	return result, nil
}

func knownPluginIDsFromList(items []AdminPluginListItem) []string {
	seen := make(map[string]struct{}, len(items)+len(adminservice.OfficialApplicationPolicies())+len(adminservice.SystemPaymentPolicies()))
	ids := make([]string, 0)
	for id := range adminservice.OfficialApplicationPolicies() {
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range adminservice.SystemPaymentPolicies() {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for id := range adminservice.SystemSMSPolicies() {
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

func (svc Plugins) pluginStateForUser(store *gorm.DB, actor usersdto.Actor, pluginID string) (adminservice.PluginStateView, error) {
	return pluginStateForUserWithItems(store, actor, pluginID, svc.Plugins())
}

func pluginStateForUserWithItems(store *gorm.DB, actor usersdto.Actor, pluginID string, items []AdminPluginListItem) (adminservice.PluginStateView, error) {
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !adminservice.IsKnownRuntimeOptionalPlugin(pluginID) {
		return adminservice.PluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := adminservice.PluginManagement(pluginID, source)
	platformAvailable := policy.Kind == adminservice.PluginKindApplication
	if hasRuntime && policy.ActivationScope == adminservice.PluginScopeSystem {
		platformAvailable = runtimePlugin.Status == "enabled"
	}
	if row, err := adminrepository.NewStore(store).PluginPlatformState(pluginID); err != nil {
		return adminservice.PluginStateView{}, fmt.Errorf("读取插件平台状态：%w", err)
	} else if row != nil {
		platformAvailable = row.Available
	}
	userEnabled := false
	userConfigured := false
	if policy.ActivationScope == adminservice.PluginScopeUser && strings.TrimSpace(actor.ID) != "" {
		if userState, err := adminrepository.NewStore(store).UserPluginState(actor.ID, pluginID); err != nil {
			return adminservice.PluginStateView{}, fmt.Errorf("读取用户插件状态：%w", err)
		} else if userState != nil {
			userEnabled, userConfigured = userState.Enabled, true
		}
		if !userConfigured {
			if pluginID == adminservice.PluginMediaConversion || pluginID == adminservice.PluginUserFeedback {
				userEnabled = true
			} else if hasRuntime && pluginID == adminservice.WorkflowPluginRunningHub {
				userEnabled = runtimePlugin.Status == "enabled"
			}
		}
	}
	effective := platformAvailable
	if policy.ActivationScope == adminservice.PluginScopeUser {
		effective = platformAvailable && userEnabled
	}
	state := adminservice.PluginStateView{
		PluginID: pluginID, PlatformAvailable: platformAvailable,
		UserEnabled: userEnabled, UserConfigured: userConfigured, EffectiveEnabled: effective,
		CanToggle:    policy.ActivationScope == adminservice.PluginScopeUser && platformAvailable,
		CanConfigure: policy.ConfigurationScope == adminservice.PluginConfigurationUser && platformAvailable,
	}
	if !platformAvailable {
		state.BlockedReason = "管理员已停用该插件"
	} else if policy.ActivationScope == adminservice.PluginScopeSystem {
		state.BlockedReason = "系统插件由管理员统一管理"
	}
	return state, nil
}

func (svc Plugins) SetUserPluginEnabled(actor usersdto.Actor, pluginID string, enabled bool) (adminservice.PluginStateView, error) {
	store := svc.store
	if strings.TrimSpace(actor.ID) == "" {
		return adminservice.PluginStateView{}, settingssvc.ForbiddenError("请先登录")
	}
	current, err := svc.pluginStateForUser(store, actor, pluginID)
	if err != nil {
		return adminservice.PluginStateView{}, err
	}
	runtimePlugin, hasRuntime := runtimePluginByID(svc.Plugins(), pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	}
	if adminservice.PluginManagement(pluginID, source).ActivationScope != adminservice.PluginScopeUser {
		return adminservice.PluginStateView{}, settingssvc.ForbiddenError("系统插件只能由管理员统一管理")
	}
	if !current.PlatformAvailable {
		return adminservice.PluginStateView{}, settingssvc.ForbiddenError("管理员已停用该插件")
	}
	now := time.Now().UTC()
	if err := adminrepository.NewStore(store).SaveUserPluginState(&admindto.UserPluginState{
		ID: kernel.PrefixedID("ups"), UserID: actor.ID, PluginID: pluginID, Enabled: enabled, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		return adminservice.PluginStateView{}, fmt.Errorf("保存用户插件状态：%w", err)
	}
	return svc.pluginStateForUser(store, actor, pluginID)
}

func (svc Plugins) AdminPluginStates(store *gorm.DB) (map[string]adminservice.AdminPluginStateView, error) {
	states, err := svc.PluginStatesForUser(usersdto.Actor{Role: "admin"})
	if err != nil {
		return nil, err
	}
	counts, err := adminrepository.NewStore(store).EnabledPluginUserCounts()
	if err != nil {
		return nil, fmt.Errorf("统计插件启用用户数：%w", err)
	}
	result := make(map[string]adminservice.AdminPluginStateView, len(states))
	for pluginID, state := range states {
		result[pluginID] = adminservice.AdminPluginStateView{PluginStateView: state, EnabledUserCount: counts[pluginID]}
	}
	return result, nil
}

func (svc Plugins) AdminSetPluginPlatformAvailability(actor usersdto.Actor, pluginID string, available bool) (adminservice.AdminPluginStateView, error) {
	store := svc.store
	if err := requirePluginAdmin(actor); err != nil {
		return adminservice.AdminPluginStateView{}, err
	}
	items := svc.Plugins()
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !adminservice.IsKnownRuntimeOptionalPlugin(pluginID) {
		return adminservice.AdminPluginStateView{}, fmt.Errorf("插件 %q 不存在", pluginID)
	}
	policy := adminservice.PluginManagement(pluginID, source)
	previousRuntimeEnabled := false
	runtimeChanged := false
	syncSystemRuntime := policy.ActivationScope == adminservice.PluginScopeSystem && (hasRuntime || pluginID != adminservice.PluginOfficialAssetLibrary)
	syncApplicationRuntime := policy.Kind == adminservice.PluginKindApplication && hasRuntime
	if syncSystemRuntime {
		if !hasRuntime {
			return adminservice.AdminPluginStateView{}, fmt.Errorf("插件 %q 缺少运行时", pluginID)
		}
		center := svc.center
		previousRuntimeEnabled = runtimePlugin.Status == "enabled"
		if _, err := center.SetEnabled(pluginID, available); err != nil {
			return adminservice.AdminPluginStateView{}, err
		}
		runtimeChanged = previousRuntimeEnabled != available
	} else if syncApplicationRuntime {
		center := svc.center
		previousRuntimeEnabled = runtimePlugin.Status == "enabled"
		if _, err := center.SetEnabled(pluginID, available); err != nil {
			return adminservice.AdminPluginStateView{}, err
		}
		runtimeChanged = previousRuntimeEnabled != available
	}
	now := time.Now().UTC()
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := adminrepository.NewStore(tx).SavePluginPlatformState(&admindto.PluginPlatformState{
			PluginID: pluginID, Available: available, UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("保存插件平台状态：%w", err)
		}
		return audit.AppendAdminAudit(tx, actor.ID, "plugin.availability.update", "plugin", pluginID, "更新插件平台可用性", map[string]any{
			"available": available,
			"source":    source,
		})
	}); err != nil {
		if runtimeChanged {
			if center := svc.center; center != nil {
				_, _ = center.SetEnabled(pluginID, previousRuntimeEnabled)
			}
		}
		return adminservice.AdminPluginStateView{}, err
	}
	states, err := svc.AdminPluginStates(store)
	if err != nil {
		return adminservice.AdminPluginStateView{}, err
	}
	view := states[pluginID]
	return view, nil
}
