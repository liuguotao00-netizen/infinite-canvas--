package application

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminmodel "mfncanvas/internal/modules/admin/model"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	adminservice "mfncanvas/internal/modules/admin/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
)

func (svc Plugins) PluginStatesForUser(actor usersdto.Actor) (map[string]adminservice.PluginStateView, error) {
	store := svc.store
	items := svc.Plugins()
	result := make(map[string]adminservice.PluginStateView, len(items)+len(adminservice.OfficialApplicationPolicies()))
	ids := knownPluginIDsFromList(items)
	// 平台/用户状态各一次批量查询，避免按插件逐个查库（N+1）。
	platformRows, err := adminrepository.NewStore(store).PluginPlatformStates(ids)
	if err != nil {
		return nil, fmt.Errorf("读取插件平台状态：%w", err)
	}
	var userRows map[string]*adminmodel.UserPluginState
	if strings.TrimSpace(actor.ID) != "" {
		if userRows, err = adminrepository.NewStore(store).UserPluginStates(actor.ID, ids); err != nil {
			return nil, fmt.Errorf("读取用户插件状态：%w", err)
		}
	}
	for _, pluginID := range ids {
		state, err := buildPluginState(actor, pluginID, items, platformRows[pluginID], userRows[pluginID])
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

// PluginStateForUserInTx 在调用方事务/连接内查询单个插件对指定用户的生效状态，
// 避免加载全量插件状态，且防止事务内查询逃逸到外层连接池。
func (svc Plugins) PluginStateForUserInTx(store *gorm.DB, actor usersdto.Actor, pluginID string) (adminservice.PluginStateView, error) {
	if store == nil {
		store = svc.store
	}
	return svc.pluginStateForUser(store, actor, pluginID)
}

func pluginStateForUserWithItems(store *gorm.DB, actor usersdto.Actor, pluginID string, items []AdminPluginListItem) (adminservice.PluginStateView, error) {
	platformRow, err := adminrepository.NewStore(store).PluginPlatformState(pluginID)
	if err != nil {
		return adminservice.PluginStateView{}, fmt.Errorf("读取插件平台状态：%w", err)
	}
	var userRow *adminmodel.UserPluginState
	if strings.TrimSpace(actor.ID) != "" {
		if userRow, err = adminrepository.NewStore(store).UserPluginState(actor.ID, pluginID); err != nil {
			return adminservice.PluginStateView{}, fmt.Errorf("读取用户插件状态：%w", err)
		}
	}
	return buildPluginState(actor, pluginID, items, platformRow, userRow)
}

// buildPluginState 是纯计算：平台/用户状态行由调用方批量或单条读取后传入。
func buildPluginState(actor usersdto.Actor, pluginID string, items []AdminPluginListItem, platformRow *admindto.PluginPlatformState, userRow *adminmodel.UserPluginState) (adminservice.PluginStateView, error) {
	runtimePlugin, hasRuntime := runtimePluginByID(items, pluginID)
	source := "bundled"
	if hasRuntime {
		source = runtimePlugin.Source
	} else if !adminservice.IsKnownRuntimeOptionalPlugin(pluginID) {
		return adminservice.PluginStateView{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", pluginID))
	}
	policy := adminservice.PluginManagement(pluginID, source)
	platformAvailable := policy.Kind == adminservice.PluginKindApplication
	if hasRuntime && policy.ActivationScope == adminservice.PluginScopeSystem {
		platformAvailable = runtimePlugin.Status == "enabled"
	}
	if platformRow != nil {
		platformAvailable = platformRow.Available
	}
	userEnabled := false
	userConfigured := false
	if policy.ActivationScope == adminservice.PluginScopeUser && strings.TrimSpace(actor.ID) != "" {
		if userRow != nil {
			userEnabled, userConfigured = userRow.Enabled, true
		}
		if !userConfigured {
			if pluginID == adminservice.PluginMediaConversion || pluginID == adminservice.PluginUserFeedback {
				userEnabled = true
			} else if pluginID == adminservice.WorkflowPluginRunningHub {
				// RunningHub 工作流受平台可用性控制；当插件中心关闭（PluginCenterEnabled=false）且用户未显式配置时，
				// 默认与平台开放状态对齐，避免管理端开放模型而普通用户执行恒报 403 死锁。
				userEnabled = platformAvailable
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
		return adminservice.PluginStateView{}, kernel.Forbidden("请先登录")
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
		return adminservice.PluginStateView{}, kernel.Forbidden("系统插件只能由管理员统一管理")
	}
	if !current.PlatformAvailable {
		return adminservice.PluginStateView{}, kernel.Forbidden("管理员已停用该插件")
	}
	now := time.Now().UTC()
	if err := adminrepository.NewStore(store).SaveUserPluginState(&adminmodel.UserPluginState{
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

// AdminSetPluginPlatformAvailability 管理员切换插件平台可用性（两阶段事务外模式）：
// 阶段 1（PG 事务外）：只读校验存在性与策略，需要同步运行时则 StageSetEnabled 构建变更计划；
// 阶段 2（PG 事务外）：CommitPlan 单锁原子切换磁盘与内存快照；
// 阶段 3（纯短 PG 事务）：落库 plugin_platform_states 并强制写入 admin_audit_events；若 DB 失败则单锁 RestoreRecord 无损回滚。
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
		return adminservice.AdminPluginStateView{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", pluginID))
	}
	policy := adminservice.PluginManagement(pluginID, source)
	syncSystemRuntime := policy.ActivationScope == adminservice.PluginScopeSystem && (hasRuntime || pluginID != adminservice.PluginOfficialAssetLibrary)
	syncApplicationRuntime := policy.Kind == adminservice.PluginKindApplication && hasRuntime
	syncRuntime := syncSystemRuntime || syncApplicationRuntime

	var (
		plan             pluginruntime.StagedMutation
		previous         pluginruntime.RecordSnapshot
		runtimeCommitted bool
	)
	if syncRuntime {
		if syncSystemRuntime && !hasRuntime {
			return adminservice.AdminPluginStateView{}, kernel.Conflict(fmt.Sprintf("插件 %q 缺少运行时", pluginID))
		}
		var err error
		// 阶段 1：事务外只读构造启停变更计划。
		plan, _, err = svc.center.StageSetEnabled(pluginID, available)
		if err != nil {
			return adminservice.AdminPluginStateView{}, err
		}
		// 阶段 2：若存在实质状态切换，单锁原子提交注册表与内存快照。
		if plan.Changed() {
			if _, previous, err = svc.center.CommitPlan(plan); err != nil {
				return adminservice.AdminPluginStateView{}, err
			}
			runtimeCommitted = true
		}
	}

	// 阶段 3：纯短 PG 事务落库平台状态并强制写管理员审计。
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
		if runtimeCommitted {
			if restoreErr := svc.center.RestoreRecord(plan.PluginID(), previous); restoreErr != nil {
				slog.Error("插件可用性切换补偿回滚失败，磁盘/内存与数据库可能不一致", "plugin", plan.PluginID(), "err", restoreErr)
			}
		}
		return adminservice.AdminPluginStateView{}, err
	}
	states, err := svc.AdminPluginStates(store)
	if err != nil {
		return adminservice.AdminPluginStateView{}, err
	}
	return states[pluginID], nil
}
