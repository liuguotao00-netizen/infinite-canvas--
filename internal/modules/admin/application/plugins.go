package application

import (
	"strings"
	"time"

	"gorm.io/gorm"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	adminservice "mfncanvas/internal/modules/admin/service"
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
	Create          string                               `json:"create"`
	Poll            string                               `json:"poll,omitempty"`
	ImageParameters []protocol.ImageParameter            `json:"imageParameters,omitempty"`
	VideoModes      protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs    map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

// PluginProviderCatalog 影策同构：一次 Plugins()+注册表投影；重字段挂 Releases。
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
			}
			item.Create = operationSummary(provider.Create)
			item.Poll = operationSummaryPtr(provider.Poll)
			item.ContentType = provider.Create.ContentType
			if registry != nil {
				if adapter, ok := registry.Resolve(provider.ID); ok {
					metadata := adapter.Metadata()
					item.Create, item.Poll, item.ContentType = metadata.Create, metadata.Poll, metadata.ContentType
					item.TextWire = metadata.TextWire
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
						TextWire: info.TextWire,
					})
				}
				items[index].Releases = append(items[index].Releases, ProviderReleaseOption{
					ProviderRelease: release,
					Create:          info.Create,
					Poll:            info.Poll,
					ImageParameters: info.ImageParameters,
					VideoModes:      info.VideoModes,
					VideoOutputs:    info.VideoOutputs,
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
	VideoModes   protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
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

func (svc Plugins) InstallPluginForAdmin(actor usersdto.Actor, data []byte, fileName string) (AdminPluginListItem, error) {
	store := svc.store
	if err := requirePluginAdmin(actor); err != nil {
		return AdminPluginListItem{}, err
	}
	center := svc.center
	result, err := center.Install(data, fileName, func(manifest protocol.Manifest) error {
		if err := svc.ensurePaymentPluginLifecycleManifest(store, manifest); err != nil {
			return err
		}
		if _, reserved := adminservice.OfficialApplicationPolicies()[manifest.Metadata.ID]; reserved {
			return settingssvc.NewAppError(settingssvc.CodeConflict, "该插件 ID 由官方应用保留。")
		}
		if _, reserved := adminservice.SystemPaymentPolicies()[manifest.Metadata.ID]; reserved && !isPaymentPluginManifest(manifest) {
			return settingssvc.NewAppError(settingssvc.CodeConflict, "该插件 ID 由系统支付插件保留。")
		}
		return nil
	})
	if err != nil {
		return AdminPluginListItem{}, err
	}
	item := enrichPluginItem(result.Plugin)
	if result.Changed {
		now := time.Now().UTC()
		if err := store.Transaction(func(tx *gorm.DB) error {
			if err := adminrepository.NewStore(tx).SavePluginPlatformState(&admindto.PluginPlatformState{
				PluginID: item.Manifest.ID, Available: item.Status == "enabled",
				UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return err
			}
			return audit.AppendAdminAudit(tx, actor.ID, "plugin.install", "plugin", item.Manifest.ID, "安装或更新插件", map[string]any{
				"version": item.Manifest.Version, "enabled": item.Status == "enabled",
			})
		}); err != nil {
			return AdminPluginListItem{}, err
		}
	}
	return item, nil
}

func isPaymentPluginManifest(manifest protocol.Manifest) bool {
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	return len(manifest.Contributes.PaymentProviders) > 0 && (backend == "" || strings.EqualFold(backend, "rpc"))
}

func (svc Plugins) ensurePaymentPluginLifecycleManifest(store *gorm.DB, manifest protocol.Manifest) error {
	if len(manifest.Contributes.PaymentProviders) == 0 {
		return nil
	}
	center := svc.center
	for _, rec := range center.ExportSnapshot() {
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
	center := svc.center
	return center.PackageBytes(id)
}

func (svc Plugins) UninstallPluginForAdmin(actor usersdto.Actor, id string) error {
	store := svc.store
	if err := requirePluginAdmin(actor); err != nil {
		return err
	}
	if err := svc.payment.CheckRemoval(id); err != nil {
		return err
	}
	center := svc.center
	if err := center.Uninstall(id); err != nil {
		return err
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := adminrepository.NewStore(tx).DeleteUserPluginStates(id); err != nil {
			return err
		}
		if err := adminrepository.NewStore(tx).DeletePluginPlatformState(id); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "plugin.uninstall", "plugin", id, "卸载插件", nil)
	}); err != nil {
		return err
	}
	return nil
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
		return settingssvc.ForbiddenError("插件中心未开放")
	}
	return nil
}

func (svc Plugins) pluginCenterEnabled(store *gorm.DB) (bool, error) {
	return svc.featureEnabled(store, settingssvc.FeaturePluginCenter)
}

func (svc Plugins) RequirePluginForUser(userID, pluginID string) error {
	store := svc.store
	state, err := svc.pluginStateForUser(store, usersdto.Actor{ID: userID}, pluginID)
	if err != nil {
		return err
	}
	if !state.EffectiveEnabled {
		if state.BlockedReason != "" {
			return settingssvc.ForbiddenError(state.BlockedReason)
		}
		return settingssvc.ForbiddenError("插件未启用")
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
