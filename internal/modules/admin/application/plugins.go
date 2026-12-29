package application

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	adminservice "mfncanvas/internal/modules/admin/service"
	channelsapp "mfncanvas/internal/modules/channels/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/modules/payment"
	settingssvc "mfncanvas/internal/modules/settings/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"
)

// Plugins 承载插件运行时管理、目录投影与用户插件状态用例。
type Plugins struct {
	store          *gorm.DB
	center         *pluginruntime.Center
	payment        *payment.Lifecycle
	featureEnabled func(store *gorm.DB, name string) (bool, error)
}

func NewPlugins(store *gorm.DB, center *pluginruntime.Center, lifecycle *payment.Lifecycle, featureEnabled func(store *gorm.DB, name string) (bool, error)) Plugins {
	return Plugins{store: store, center: center, payment: lifecycle, featureEnabled: featureEnabled}
}

func requirePluginAdmin(actor usersdto.Actor) error {
	if actor.Role != "admin" {
		return kernel.Forbidden("权限不足")
	}
	return nil
}

type AdminPluginListItem struct {
	pluginruntime.PluginView
	Management adminservice.PluginManagementView `json:"management"`
}

func (svc Plugins) Plugins() []AdminPluginListItem {
	items := svc.center.List()
	out := make([]AdminPluginListItem, 0, len(items))
	for _, item := range items {
		out = append(out, enrichPluginItem(item))
	}
	return out
}

func enrichPluginItem(item pluginruntime.PluginView) AdminPluginListItem {
	return AdminPluginListItem{PluginView: item, Management: PluginManagementFromView(item)}
}

func PluginManagementFromView(item pluginruntime.PluginView) adminservice.PluginManagementView {
	policy := adminservice.PluginManagement(item.Manifest.ID, item.Source)
	if policy.Kind != adminservice.PluginKindProtocol || len(item.Manifest.Contributes.PaymentProviders) == 0 {
		return policy
	}
	origin := strings.TrimSpace(item.Source)
	if origin == "" {
		origin = adminservice.PluginOriginOfficial
	}
	return adminservice.PluginManagementView{
		Origin: origin, Kind: adminservice.PluginKindPayment,
		ActivationScope: adminservice.PluginScopeSystem, ConfigurationScope: adminservice.PluginConfigurationSystem,
	}
}

// AdminPluginListView 管理端插件列表与状态。
type AdminPluginListView struct {
	Plugins []AdminPluginListItem                        `json:"plugins"`
	States  map[string]adminservice.AdminPluginStateView `json:"states"`
}

func (svc Plugins) AdminListPlugins() (AdminPluginListView, error) {
	store := svc.store
	if err := svc.center.ResyncBundledPluginsIfStale(); err != nil {
		return AdminPluginListView{}, err
	}
	states, err := svc.AdminPluginStates(store)
	if err != nil {
		return AdminPluginListView{}, err
	}
	return AdminPluginListView{Plugins: svc.Plugins(), States: states}, nil
}

func (svc Plugins) PluginsForUser(actor usersdto.Actor) ([]AdminPluginListItem, error) {

	items := svc.Plugins()
	if actor.Role == "admin" {
		return items, nil
	}
	visible, err := svc.featureEnabled(svc.store, settingssvc.FeatureSystemPlugins)
	if err != nil {
		return nil, err
	}
	if visible {
		return items, nil
	}
	filtered := make([]AdminPluginListItem, 0, len(items))
	for _, item := range items {
		if item.Management.ActivationScope == adminservice.PluginScopeUser {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

type ProviderReleaseOption struct {
	protocol.ProviderRelease
	Create          string                                   `json:"create"`
	Poll            string                                   `json:"poll,omitempty"`
	ImageParameters []protocol.ImageParameter                `json:"imageParameters,omitempty"`
	VideoModes      protocol.VideoModelModes                 `json:"videoModes,omitempty"`
	VideoOutputs    map[string]protocol.VideoOutputLimit     `json:"videoOutputs,omitempty"`
	VideoDrafts     map[string]protocol.VideoDraftCapability `json:"videoDrafts,omitempty"`
}

// PluginProviderCatalog 一次 Plugins+注册表投影；重字段挂 Releases。
func (svc Plugins) PluginProviderCatalog(scope, capability string, includeUnavailable bool) []PluginProviderCatalogItem {
	wantScope := protocol.Surface(strings.TrimSpace(scope))
	wantCapability := protocol.Capability(strings.TrimSpace(capability))
	items := make([]PluginProviderCatalogItem, 0)
	center := svc.center
	registry := center.ProtocolRegistry()
	for _, plugin := range svc.Plugins() {
		for _, provider := range plugin.Manifest.Contributes.Providers {
			if !containsPluginSurface(provider.Scopes, wantScope) {
				continue
			}
			if wantCapability != "" && !containsPluginCapability(provider.Capabilities, wantCapability) {
				continue
			}
			item := PluginProviderCatalogItem{
				ID: provider.ID, Version: plugin.Manifest.Version, Name: provider.Label,
				Vendor: plugin.Manifest.Author, Categories: provider.Capabilities, Scopes: provider.Scopes,
				BaseURL: provider.BaseURL, Enabled: plugin.Status == "enabled", UnavailableReason: plugin.Error,
				Parameters: provider.Parameters, ImageParameters: provider.ImageParameters,
				VideoDrafts: provider.VideoDrafts,
			}
			item.Create = operationSummary(provider.Create)
			item.Poll = operationSummaryPtr(provider.Poll)
			item.ContentType = provider.Create.ContentType
			if registry != nil {
				if adapter, ok := registry.Resolve(provider.ID); ok {
					metadata := adapter.Metadata()
					item.Create, item.Poll, item.ContentType = metadata.Create, metadata.Poll, metadata.ContentType
					item.TextWire = metadata.TextWire
					if len(metadata.VideoDrafts) > 0 {
						item.VideoDrafts = metadata.VideoDrafts
					}
				}
			}
			if includeUnavailable || item.Enabled {
				items = append(items, item)
			}
		}
	}
	if wantScope == protocol.SurfaceAdminSystemChannel && registry != nil {
		byID := make(map[string]int, len(items))
		for index, item := range items {
			byID[item.ID] = index
		}
		for _, id := range registry.ReleaseProviderIDs() {
			for _, release := range registry.Releases(id) {
				adapter, ok := release.Registry.Get(id)
				if !ok || adapter == nil {
					continue
				}
				info := adapter.Metadata()
				if !release.Selectable || !containsPluginSurface(info.Scopes, wantScope) {
					continue
				}
				if wantCapability != "" && !containsPluginCapability(info.Categories, wantCapability) {
					continue
				}
				index, exists := byID[id]
				if !exists {
					index = len(items)
					byID[id] = index
					items = append(items, PluginProviderCatalogItem{
						ID: id, Version: release.Version, Name: info.Name, Vendor: info.Vendor,
						Categories: info.Categories, Scopes: info.Scopes,
						Create: info.Create, Poll: info.Poll, ContentType: info.ContentType, Enabled: true,
						TextWire: info.TextWire, VideoDrafts: info.VideoDrafts,
					})
				}
				items[index].Releases = append(items[index].Releases, ProviderReleaseOption{
					ProviderRelease: release,
					Create:          info.Create,
					Poll:            info.Poll,
					ImageParameters: info.ImageParameters,
					VideoModes:      info.VideoModes,
					VideoOutputs:    info.VideoOutputs,
					VideoDrafts:     info.VideoDrafts,
				})
			}
		}
	}
	return items
}

func operationSummary(operation protocol.ManifestOperation) string {
	path := strings.ReplaceAll(operation.Path, "{{model}}", "{model}")
	path = strings.ReplaceAll(path, "{{taskId}}", "{task_id}")
	method := strings.ToUpper(strings.TrimSpace(operation.Method))
	if method == "" {
		method = "POST"
	}
	return method + " " + path
}

func operationSummaryPtr(operation *protocol.ManifestOperation) string {
	if operation == nil {
		return ""
	}
	return operationSummary(*operation)
}

type PluginProviderCatalogItem struct {
	ID                string                    `json:"id"`
	Version           string                    `json:"version"`
	Name              string                    `json:"name"`
	Vendor            string                    `json:"vendor"`
	Categories        []protocol.Capability     `json:"categories"`
	Scopes            []protocol.Surface        `json:"scopes"`
	Create            string                    `json:"create,omitempty"`
	Poll              string                    `json:"poll,omitempty"`
	ContentType       string                    `json:"contentType,omitempty"`
	BaseURL           string                    `json:"baseUrl,omitempty"`
	Enabled           bool                      `json:"enabled"`
	UnavailableReason string                    `json:"unavailableReason,omitempty"`
	Parameters        []protocol.Parameter      `json:"parameters,omitempty"`
	ImageParameters   []protocol.ImageParameter `json:"imageParameters,omitempty"`
	TextWire          string                    `json:"textWire,omitempty"`
	Releases          []ProviderReleaseOption   `json:"releases,omitempty"`
	// 非 admin 发行版路径可能仍带顶层画面字段；admin.system-channel 以 Releases 为准。
	VideoModes   protocol.VideoModelModes                 `json:"videoModes,omitempty"`
	VideoOutputs map[string]protocol.VideoOutputLimit     `json:"videoOutputs,omitempty"`
	VideoDrafts  map[string]protocol.VideoDraftCapability `json:"videoDrafts,omitempty"`
}

// FilterUserPluginProviderCatalog 过滤普通用户不可见的内部目录项（如 admin.system-channel、不可用项与管理发行版）。
func FilterUserPluginProviderCatalog(items []PluginProviderCatalogItem) []PluginProviderCatalogItem {
	filtered := make([]PluginProviderCatalogItem, 0, len(items))
	for _, item := range items {
		if !item.Enabled {
			continue
		}
		publicScopes := make([]protocol.Surface, 0, len(item.Scopes))
		for _, scope := range item.Scopes {
			if scope == protocol.SurfaceAdminSystemChannel {
				continue
			}
			publicScopes = append(publicScopes, scope)
		}
		if len(publicScopes) == 0 {
			continue
		}
		item.Scopes = publicScopes
		item.UnavailableReason = ""
		item.Releases = nil
		filtered = append(filtered, item)
	}
	return filtered
}

func containsPluginSurface(items []protocol.Surface, want protocol.Surface) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return want == ""
}

func containsPluginCapability(items []protocol.Capability, want protocol.Capability) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func validateReservedPluginID(manifest protocol.Manifest) error {
	if _, reserved := adminservice.OfficialApplicationPolicies()[manifest.Metadata.ID]; reserved {
		return kernel.NewAppError(kernel.CodeConflict, "该插件 ID 由官方应用保留。")
	}
	if _, reserved := adminservice.SystemPaymentPolicies()[manifest.Metadata.ID]; reserved {
		return kernel.NewAppError(kernel.CodeConflict, "该插件 ID 由系统支付插件保留。")
	}
	return nil
}

func (svc Plugins) validatePluginInstallManifest(manifest protocol.Manifest) error {
	if err := validateReservedPluginID(manifest); err != nil {
		return err
	}
	return svc.ensurePaymentPluginLifecycleManifest(manifest)
}

// InstallPluginForAdmin 管理员安装或升级插件（两阶段事务外模式）：
// 阶段 1（PG 事务外）：StageInstall 只读解析、验签、保留 ID 与支付升级生命周期检查，并落盘不可变内容寻址包；
// 阶段 2（PG 事务外）：CommitPlan 在单一 mutationMu 锁下原子切换 plugin_registry.json 与内存快照；
// 阶段 3（纯短 PG 事务）：落库 plugin_platform_states 并强制写入 admin_audit_events；若 DB 失败则事务外单锁 RestoreRecord 无损回滚。
func (svc Plugins) InstallPluginForAdmin(actor usersdto.Actor, data []byte, fileName string) (AdminPluginListItem, error) {
	if err := requirePluginAdmin(actor); err != nil {
		return AdminPluginListItem{}, err
	}
	// 阶段 1：事务外只读解析、业务生命周期校验与内容寻址暂存，绝不修改 plugin_registry.json 与 c.snap。
	plan, _, err := svc.center.StageInstall(data, fileName, func(manifest protocol.Manifest) error {
		return svc.validatePluginInstallManifest(manifest)
	})
	if err != nil {
		return AdminPluginListItem{}, err
	}
	if !plan.Changed() {
		return enrichPluginItem(plan.NoopView()), nil
	}

	// 阶段 2：单锁原子切换磁盘注册表与运行时快照。
	installed, previous, err := svc.center.CommitPlan(plan)
	if err != nil {
		svc.center.DiscardStaged(plan)
		return AdminPluginListItem{}, err
	}
	item := enrichPluginItem(installed)

	// 阶段 3：纯短 PG 事务（零磁盘解压/零进程重启）落库平台状态并强制审计。
	now := time.Now().UTC()
	available := item.Status == "enabled"
	if err := svc.store.Transaction(func(tx *gorm.DB) error {
		if err := adminrepository.NewStore(tx).SavePluginPlatformState(&admindto.PluginPlatformState{
			PluginID:  item.Manifest.ID,
			Available: available,
			UpdatedBy: actor.ID,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("保存插件平台状态：%w", err)
		}
		return audit.AppendAdminAudit(tx, actor.ID, "plugin.install", "plugin", item.Manifest.ID, "安装或更新插件", map[string]any{
			"version": item.Manifest.Version,
			"enabled": available,
		})
	}); err != nil {
		if restoreErr := svc.center.RestoreRecord(item.Manifest.ID, previous); restoreErr != nil {
			slog.Error("插件安装补偿回滚失败，磁盘/内存与数据库可能不一致", "plugin", item.Manifest.ID, "err", restoreErr)
		}
		return AdminPluginListItem{}, err
	}
	svc.center.CleanupCommittedPlan(plan)
	return item, nil
}

func (svc Plugins) ensurePaymentPluginLifecycleManifest(manifest protocol.Manifest) error {
	if len(manifest.Contributes.PaymentProviders) == 0 || svc.payment == nil {
		return nil
	}
	for _, rec := range svc.center.ExportSnapshot() {
		if rec.Metadata.ID != manifest.Metadata.ID {
			continue
		}
		return svc.payment.CheckUpgrade(
			payment.PaymentPluginManifest{PluginID: rec.Metadata.ID, PluginVersion: rec.Metadata.Version, ProviderCount: 1},
			payment.PaymentPluginManifest{PluginID: manifest.Metadata.ID, PluginVersion: manifest.Metadata.Version, ProviderCount: 1},
		)
	}
	return nil
}

func (svc Plugins) PluginPackage(id string) ([]byte, string, error) {
	return svc.center.PackageBytes(id)
}

// UninstallPluginForAdmin 管理员卸载插件（两阶段事务外模式）：
// 阶段 1（PG 事务外）：StageUninstall 只读校验存在性、非内置与支付插件移除前置条件；
// 阶段 2（PG 事务外）：CommitPlan 单锁原子更新注册表与内存快照（保留包文件直至 DB 提交）；
// 阶段 3（纯短 PG 事务）：删除用户/平台状态并强制写管理员审计；若 DB 失败则单锁 RestoreRecord 无损恢复。
func (svc Plugins) UninstallPluginForAdmin(actor usersdto.Actor, id string) error {
	if err := requirePluginAdmin(actor); err != nil {
		return err
	}
	// 阶段 1：事务外只读校验存在性、非内置与支付移除生命周期约束。
	plan, _, err := svc.center.StageUninstall(id, func(view pluginruntime.PluginView) error {
		if svc.payment == nil {
			return nil
		}
		return svc.payment.CheckRemoval(view.Manifest.ID)
	})
	if err != nil {
		return err
	}

	// 阶段 2：单锁原子切换磁盘注册表与内存快照。
	_, previous, err := svc.center.CommitPlan(plan)
	if err != nil {
		return err
	}

	// 阶段 3：纯短 PG 事务清理平台/用户状态并强制写入管理员审计。
	if err := svc.store.Transaction(func(tx *gorm.DB) error {
		if err := adminrepository.NewStore(tx).DeleteUserPluginStates(plan.PluginID()); err != nil {
			return err
		}
		if err := adminrepository.NewStore(tx).DeletePluginPlatformState(plan.PluginID()); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "plugin.uninstall", "plugin", plan.PluginID(), "卸载插件", nil)
	}); err != nil {
		if restoreErr := svc.center.RestoreRecord(plan.PluginID(), previous); restoreErr != nil {
			slog.Error("插件卸载补偿回滚失败，磁盘/内存与数据库可能不一致", "plugin", plan.PluginID(), "err", restoreErr)
		}
		return err
	}
	svc.center.CleanupCommittedPlan(plan)
	return nil
}

// RequestProtocolRecords 返回插件运行时中全部请求协议插件的快照投影（含可编辑判定与倒序历史发行版），
// 供渠道域管理端协议列表消费。
func (svc Plugins) RequestProtocolRecords() []channelsapp.RequestProtocolRecord {
	if svc.center == nil {
		return nil
	}
	out := []channelsapp.RequestProtocolRecord{}
	for _, record := range svc.center.ExportSnapshot() {
		management := PluginManagementFromView(record.View)
		if management.Kind != adminservice.PluginKindProtocol {
			continue
		}
		var manifest protocol.Manifest
		if json.Unmarshal(record.Raw, &manifest) != nil {
			continue
		}
		editable := record.Source == adminservice.PluginOriginUploaded && channelssvc.IsEditableDeclarativeProtocolManifest(manifest)
		history := make([]channelsapp.RequestProtocolHistoryRecord, 0, len(record.History))
		for index := len(record.History) - 1; index >= 0; index-- {
			release := record.History[index]
			verified, err := svc.center.VerifiedRequestManifest(record.Metadata.ID, release, record.Metadata.Enabled)
			if err != nil {
				continue
			}
			history = append(history, channelsapp.RequestProtocolHistoryRecord{
				Version: release.Version, SHA256: release.SHA256, Manifest: *verified,
			})
		}
		out = append(out, channelsapp.RequestProtocolRecord{
			Raw: record.Raw, SHA256: record.SHA256, Source: record.Source, Status: record.Status,
			UpdatedAt: record.UpdatedAt, Editable: editable,
			UpstreamKind: adminservice.ProtocolUpstreamKind(manifest.Metadata.ID, record.Source),
			History:      history,
		})
	}
	return out
}

// PublishDeclarativeProtocolForAdmin 管理员发布声明式请求协议插件（两阶段事务外模式）：
// 阶段 1（PG 事务外）：StagePublishDeclarativeProtocol 校验标识与乐观并发摘要、构建新版本包并落盘内容寻址缓存；
// 阶段 2（PG 事务外）：CommitPlan 单锁原子切换磁盘与内存快照；
// 阶段 3（纯短 PG 事务）：落库 plugin_platform_states 并强制写入 admin_audit_events；若 DB 失败则单锁 RestoreRecord 无损回滚。
func (svc Plugins) PublishDeclarativeProtocolForAdmin(actorID, id, expectedSHA256 string, build func(nextVersion string) ([]byte, error)) (channelsapp.PublishedRequestProtocol, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return channelsapp.PublishedRequestProtocol{}, kernel.Forbidden("权限不足")
	}
	// 阶段 1：事务外校验、生成协议包并落盘不可变内容寻址缓存。
	plan, _, err := svc.center.StagePublishDeclarativeProtocol(id, expectedSHA256, build)
	if err != nil {
		return channelsapp.PublishedRequestProtocol{}, err
	}
	if !plan.Changed() {
		view := plan.NoopView()
		return channelsapp.PublishedRequestProtocol{
			ID: view.Manifest.ID, Version: view.Manifest.Version, SHA256: view.SHA256, Status: view.Status,
		}, nil
	}

	// 阶段 2：单锁原子切换注册表与内存快照。
	installed, previous, err := svc.center.CommitPlan(plan)
	if err != nil {
		svc.center.DiscardStaged(plan)
		return channelsapp.PublishedRequestProtocol{}, err
	}

	// 阶段 3：纯短 PG 事务落库平台状态并强制审计。
	now := time.Now().UTC()
	available := installed.Status == "enabled"
	if err := svc.store.Transaction(func(tx *gorm.DB) error {
		if err := adminrepository.NewStore(tx).SavePluginPlatformState(&admindto.PluginPlatformState{
			PluginID:  installed.Manifest.ID,
			Available: available,
			UpdatedBy: actorID,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			return fmt.Errorf("保存插件平台状态：%w", err)
		}
		return audit.AppendAdminAudit(tx, actorID, "plugin.protocol.publish", "plugin", installed.Manifest.ID, "发布声明式请求协议插件", map[string]any{
			"version": installed.Manifest.Version,
			"sha256":  installed.SHA256,
			"enabled": available,
		})
	}); err != nil {
		if restoreErr := svc.center.RestoreRecord(installed.Manifest.ID, previous); restoreErr != nil {
			slog.Error("声明式协议发布补偿回滚失败，磁盘/内存与数据库可能不一致", "plugin", installed.Manifest.ID, "err", restoreErr)
		}
		return channelsapp.PublishedRequestProtocol{}, err
	}
	svc.center.CleanupCommittedPlan(plan)
	return channelsapp.PublishedRequestProtocol{
		ID: installed.Manifest.ID, Version: installed.Manifest.Version,
		SHA256: installed.SHA256, Status: installed.Status,
	}, nil
}

func (svc Plugins) RequirePluginCenterAccess(actor usersdto.Actor) error {
	store := svc.store
	if actor.Role == "admin" {
		return nil
	}
	enabled, err := svc.pluginCenterEnabled(store)
	if err != nil {
		return err
	}
	if !enabled {
		return kernel.Forbidden("插件中心未开放")
	}
	return nil
}

func (svc Plugins) pluginCenterEnabled(store *gorm.DB) (bool, error) {
	return svc.featureEnabled(store, settingssvc.FeaturePluginCenter)
}

func (svc Plugins) RequirePluginForUser(userID, pluginID string) error {
	return svc.RequirePluginForUserInTx(svc.store, userID, pluginID)
}

// RequirePluginForUserInTx 在调用方事务/连接内校验指定用户是否启用单个插件。
func (svc Plugins) RequirePluginForUserInTx(store *gorm.DB, userID, pluginID string) error {
	if store == nil {
		store = svc.store
	}
	state, err := svc.pluginStateForUser(store, usersdto.Actor{ID: userID}, pluginID)
	if err != nil {
		return err
	}
	if !state.EffectiveEnabled {
		if state.BlockedReason != "" {
			return kernel.Forbidden(state.BlockedReason)
		}
		return kernel.Forbidden("插件未启用")
	}
	return nil
}

// WorkflowPluginStatuses 返回管理员视角工作流插件可用状态，供渠道目录复用。
func (svc Plugins) WorkflowPluginStatuses(store *gorm.DB) map[string]string {
	status := "disabled"
	if state, err := svc.pluginStateForUser(store, usersdto.Actor{Role: "admin"}, "runninghub-workflow-provider"); err == nil && state.PlatformAvailable {
		status = "enabled"
	}
	return map[string]string{"runninghub-workflow-provider": status}
}
