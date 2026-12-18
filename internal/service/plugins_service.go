package service

import (
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/pluginruntime"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

type AdminPluginListItem struct {
	pluginruntime.PluginView
	Management PluginManagementView `json:"management"`
}

func Plugins() []AdminPluginListItem {
	items, _ := PluginRuntimeList()
	out := make([]AdminPluginListItem, 0, len(items))
	for _, item := range items {
		out = append(out, enrichPluginItem(item))
	}
	return out
}

func enrichPluginItem(item pluginruntime.PluginView) AdminPluginListItem {
	return AdminPluginListItem{PluginView: item, Management: pluginManagementFromView(item)}
}

func pluginManagementFromView(item pluginruntime.PluginView) PluginManagementView {
	policy := pluginManagement(item.Manifest.ID, item.Source)
	if policy.Kind != PluginKindProtocol || len(item.Manifest.Contributes.PaymentProviders) == 0 {
		return policy
	}
	origin := strings.TrimSpace(item.Source)
	if origin == "" {
		origin = PluginOriginOfficial
	}
	return PluginManagementView{
		Origin: origin, Kind: PluginKindPayment,
		ActivationScope: PluginScopeSystem, ConfigurationScope: PluginConfigurationSystem,
	}
}

// AdminPluginListView 管理端插件列表与状态。
type AdminPluginListView struct {
	Plugins []AdminPluginListItem           `json:"plugins"`
	States  map[string]AdminPluginStateView `json:"states"`
}

func AdminListPlugins() (AdminPluginListView, error) {
	if err := pluginruntime.ResyncBundledPluginsIfStale(); err != nil {
		return AdminPluginListView{}, err
	}
	states, err := AdminPluginStates()
	if err != nil {
		return AdminPluginListView{}, err
	}
	return AdminPluginListView{Plugins: Plugins(), States: states}, nil
}

func PluginsForUser(actor model.AuthUser) ([]AdminPluginListItem, error) {
	items := Plugins()
	if actor.Role == model.UserRoleAdmin {
		return items, nil
	}
	visible, err := FeatureEnabled(FeatureSystemPlugins)
	if err != nil {
		return nil, err
	}
	if visible {
		return items, nil
	}
	filtered := make([]AdminPluginListItem, 0, len(items))
	for _, item := range items {
		if item.Management.ActivationScope == PluginScopeUser {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

type providerReleaseOption struct {
	protocol.ProviderRelease
	Create          string                               `json:"create"`
	Poll            string                               `json:"poll,omitempty"`
	ImageParameters []protocol.ImageParameter            `json:"imageParameters,omitempty"`
	VideoModes      protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs    map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

// PluginProviderCatalog 影策同构：一次 Plugins()+注册表投影；重字段挂 Releases。
func PluginProviderCatalog(scope, capability string, includeUnavailable bool) []PluginProviderCatalogItem {
	wantScope := protocol.Surface(strings.TrimSpace(scope))
	wantCapability := protocol.Capability(strings.TrimSpace(capability))
	items := make([]PluginProviderCatalogItem, 0)
	center, err := pluginruntime.Default()
	if err != nil {
		return items
	}
	registry := center.ProtocolRegistry()
	for _, plugin := range Plugins() {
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
				items[index].Releases = append(items[index].Releases, providerReleaseOption{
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
	Releases          []providerReleaseOption   `json:"releases,omitempty"`
	// 非 admin 发行版路径可能仍带顶层画面字段；admin.system-channel 以 Releases 为准。
	VideoModes   protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

func PluginProviderCatalogItemByID(id string) (PluginProviderCatalogItem, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return PluginProviderCatalogItem{}, false
	}
	for _, item := range PluginProviderCatalog("", "", true) {
		if strings.TrimSpace(item.ID) == id {
			return item, true
		}
	}
	return PluginProviderCatalogItem{}, false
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

func InstallPluginForAdmin(actor model.AuthUser, data []byte, fileName string) (AdminPluginListItem, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminPluginListItem{}, err
	}
	center, err := mustPluginCenter()
	if err != nil {
		return AdminPluginListItem{}, err
	}
	result, err := center.Install(data, fileName, func(manifest protocol.Manifest) error {
		if err := ensurePaymentPluginLifecycleManifest(manifest); err != nil {
			return err
		}
		if _, reserved := officialApplicationPolicies[manifest.Metadata.ID]; reserved {
			return NewAppError(CodeConflict, "该插件 ID 由官方应用保留。")
		}
		if _, reserved := systemPaymentPolicies[manifest.Metadata.ID]; reserved && !isPaymentPluginManifest(manifest) {
			return NewAppError(CodeConflict, "该插件 ID 由系统支付插件保留。")
		}
		return nil
	})
	if err != nil {
		return AdminPluginListItem{}, err
	}
	item := enrichPluginItem(result.Plugin)
	if result.Changed {
		now := time.Now().UTC()
		_ = repository.SavePluginPlatformState(&model.PluginPlatformState{
			PluginID: item.Manifest.ID, Available: item.Status == "enabled",
			UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now,
		})
	}
	return item, nil
}

func isPaymentPluginManifest(manifest protocol.Manifest) bool {
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	return len(manifest.Contributes.PaymentProviders) > 0 && (backend == "rpc" || backend == "wasm")
}

func ensurePaymentPluginLifecycleManifest(manifest protocol.Manifest) error {
	if len(manifest.Contributes.PaymentProviders) == 0 {
		return nil
	}
	center, err := mustPluginCenter()
	if err != nil {
		return err
	}
	for _, rec := range center.ExportSnapshot() {
		if rec.Metadata.ID != manifest.Metadata.ID {
			continue
		}
		return EnsurePaymentPluginLifecycle(
			PaymentPluginManifest{PluginID: rec.Metadata.ID, PluginVersion: rec.Metadata.Version, ProviderCount: 1},
			PaymentPluginManifest{PluginID: manifest.Metadata.ID, PluginVersion: manifest.Metadata.Version, ProviderCount: 1},
		)
	}
	return nil
}

func PluginPackage(id string) ([]byte, string, error) {
	center, err := mustPluginCenter()
	if err != nil {
		return nil, "", err
	}
	return center.PackageBytes(id)
}

func UninstallPluginForAdmin(actor model.AuthUser, id string) error {
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	if err := EnsurePaymentPluginCanBeRemoved(id); err != nil {
		return err
	}
	center, err := mustPluginCenter()
	if err != nil {
		return err
	}
	if err := center.Uninstall(id); err != nil {
		return err
	}
	_ = repository.DeleteUserPluginStates(id)
	return repository.DeletePluginPlatformState(id)
}

func RequirePluginCenterAccess(actor model.AuthUser) error {
	if actor.Role == model.UserRoleAdmin {
		return nil
	}
	enabled, err := pluginCenterEnabled()
	if err != nil {
		return err
	}
	if !enabled {
		return ForbiddenError("插件中心未开放")
	}
	return nil
}

func pluginCenterEnabled() (bool, error) {
	return FeatureEnabled(FeaturePluginCenter)
}

// PluginCenterEnabledForPublic 对外公开开关（默认 false）。
func PluginCenterEnabledForPublic() bool {
	enabled, err := pluginCenterEnabled()
	if err != nil {
		return false
	}
	return enabled
}

func RequirePluginForUser(userID, pluginID string) error {
	state, err := pluginStateForUser(model.AuthUser{ID: userID}, pluginID)
	if err != nil {
		return err
	}
	if !state.EffectiveEnabled {
		if state.BlockedReason != "" {
			return ForbiddenError(state.BlockedReason)
		}
		return ForbiddenError("插件未启用")
	}
	return nil
}
