package bootstrap

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	adminapp "mfncanvas/internal/modules/admin/application"
	admindto "mfncanvas/internal/modules/admin/dto"
	adminsvc "mfncanvas/internal/modules/admin/service"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/modules/channels"
	channelsapp "mfncanvas/internal/modules/channels/application"
	"mfncanvas/internal/modules/channels/provider"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	logsapp "mfncanvas/internal/modules/logs/application"
	paymenthost "mfncanvas/internal/modules/payment/service/gateway"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/billingrules"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/protocol"

	billingsvc "mfncanvas/internal/modules/billing/service"
	usersapp "mfncanvas/internal/modules/users/application"
)

// newSettingsApplication 构造 settings 域应用服务并注入跨域端口（存储设置已由 storage 模块自治）。
func newSettingsApplication(store *gorm.DB, refreshCleanup func()) settingsapp.Service {
	paymentRate := func(raw string) string {
		micros, err := paymenthost.ParseUSDCnyRateMicros(raw)
		if err != nil {
			return strings.TrimSpace(raw)
		}
		return paymenthost.FormatUSDCnyRate(micros)
	}
	return settingsapp.New(store, settingsapp.Deps{
		Channels: channelsapp.SettingsChannelAdapter{},
		NormalizePayment: func(value settingsdto.PrivatePaymentSetting) settingsdto.PrivatePaymentSetting {
			return settingsservice.NormalizePrivatePaymentSetting(value, paymentRate)
		},
		RefreshLogCleanup: refreshCleanup,
	})
}

type bootstrapUserPricing struct {
	store *gorm.DB
	users usersapp.Service
}

func (d bootstrapUserPricing) EffectiveGroupCode(tx *gorm.DB, userID string, at time.Time) (string, string, error) {
	db := tx
	if db == nil {
		db = d.store
	}
	return d.users.EffectiveGroupCodeForUserID(db, userID, at)
}

func (d bootstrapUserPricing) UserGroup(tx *gorm.DB, code string) (*billingdto.UserGroupPricing, error) {
	db := tx
	if db == nil {
		db = d.store
	}
	group, err := d.users.UserGroupPricingByCode(db, code)
	if err != nil || group == nil {
		return nil, err
	}
	return &billingdto.UserGroupPricing{
		Code: group.Code, RatioBasisPoints: group.RatioBasisPoints,
		PointsPerUSDMicrocredits: group.PointsPerUSDMicrocredits,
		PointsPerCNYMicrocredits: group.PointsPerCNYMicrocredits,
		ModelOverridesJSON:       group.ModelOverridesJSON,
	}, nil
}

func newBootstrapUserGroupAccess(store *gorm.DB, usersApp usersapp.Service, userID string) (channelsapp.UserGroupAccess, error) {
	access, err := usersApp.GroupAccessForUser(store, userID)
	if err != nil {
		return channelsapp.UserGroupAccess{}, err
	}
	out := channelsapp.UserGroupAccess{
		UserID: access.UserID, IsAdmin: access.IsAdmin,
		GroupCode: access.GroupCode, AllChannels: access.AllChannels,
		MultiplierBPS: access.MultiplierBPS, AllowedChannels: access.AllowedChannels,
	}
	if len(access.ModelOverrides) > 0 {
		out.ModelOverrides = make(map[string]channelsapp.GroupModelOverride, len(access.ModelOverrides))
		for key, value := range access.ModelOverrides {
			out.ModelOverrides[key] = channelsapp.GroupModelOverride{
				RatioBasisPoints:         value.RatioBasisPoints,
				PointsPerUSDMicrocredits: value.PointsPerUSDMicrocredits,
				PointsPerCNYMicrocredits: value.PointsPerCNYMicrocredits,
			}
		}
	}
	return out, nil
}

func newChannelsApplication(
	store *gorm.DB, pool *outbound.Pool, health *channels.Health, catalog *channels.Catalog[channelssvc.RouteSnapshot],
	providers *provider.Registry, pluginsApp adminapp.Plugins, logsApp logsapp.Service,
	usersApp usersapp.Service, center *pluginruntime.Center, pricing billingsvc.Pricing,
	presets *channelssvc.PresetCatalog,
) channelsapp.Service {
	protocols := protocolRegistryLoader(center)
	return channelsapp.New(store, channelsapp.Deps{
		VideoModelPresets: presets,
		Pool:              pool,
		Health:            health,
		Catalog:           catalog,
		ProviderDiscovery: func(baseURL, apiFormat string, headers map[string]string) []channelsapp.PluginCatalogModel {
			if !channelssvc.IsProviderCatalogPluginsEnabled() || providers == nil {
				return nil
			}
			discovery := providers.MatchProvider(baseURL, headers)
			if discovery == nil {
				return nil
			}
			models := discovery.AdditionalModels(provider.DiscoveryConfig{
				BaseURL: baseURL, APIFormat: apiFormat, Headers: headers, Region: channelssvc.ModelCatalogRegion(baseURL),
			})
			out := make([]channelsapp.PluginCatalogModel, 0, len(models))
			for _, item := range models {
				out = append(out, channelsapp.PluginCatalogModel{
					ID: item.ID, DisplayName: item.DisplayName, ModelType: channelssvc.PluginCatalogModelType(item.Capability),
					SupportedEndpointTypes: append([]string(nil), item.SupportedEndpointTypes...),
				})
			}
			return out
		},
		ProtocolRegistry: protocols,
		PluginProtocolCatalog: func(capability string) ([]channelsapp.PluginProtocolItem, error) {
			items := pluginsApp.PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), capability, true)
			out := make([]channelsapp.PluginProtocolItem, 0, len(items))
			for _, item := range items {
				caps := make([]string, 0, len(item.Categories))
				for _, category := range item.Categories {
					caps = append(caps, string(category))
				}
				entry := channelsapp.PluginProtocolItem{
					ID: item.ID, Name: item.Name, Version: item.Version, Enabled: item.Enabled,
					UnavailableReason: item.UnavailableReason, Categories: caps,
					ImageParameters: item.ImageParameters, VideoModes: item.VideoModes, VideoOutputs: item.VideoOutputs,
				}
				for _, release := range item.Releases {
					entry.Releases = append(entry.Releases, channelsapp.PluginProtocolRelease{
						PluginID: release.PluginID, Version: release.Version, Current: release.Current,
						ImageParameters: release.ImageParameters, VideoModes: release.VideoModes, VideoOutputs: release.VideoOutputs,
					})
				}
				out = append(out, entry)
			}
			return out, nil
		},
		WorkflowPluginStatuses: pluginsApp.WorkflowPluginStatuses,
		AppendAudit:            audit.AppendAdminAudit,
		ModelHealthSamples: func(from, to time.Time, channelIDs []string) ([]channels.Sample, bool, error) {
			rows, truncated, err := logsApp.ChannelHealthSamples(from, to, channelIDs)
			if err != nil {
				return nil, false, err
			}
			samples := make([]channels.Sample, len(rows))
			for i, item := range rows {
				samples[i] = channels.Sample{
					ChannelID: item.ChannelID, Model: item.Model, CreatedAt: item.CreatedAt,
					DurationMs: item.DurationMs, Error: item.Error, ErrorCode: item.ErrorCode,
					Succeeded: item.Succeeded,
				}
			}
			return samples, truncated, nil
		},
		RequireChannelAccess: usersApp.RequireChannelAccessByUserID,
		ResolveUserGroupAccess: func(store *gorm.DB, userID string) (channelsapp.UserGroupAccess, error) {
			return newBootstrapUserGroupAccess(store, usersApp, userID)
		},
		GroupPricing: func(store *gorm.DB, userID, currency, modelKey string) (channelsapp.GroupPricing, error) {
			got, err := pricing.GroupPricing(userID, currency, modelKey)
			if err != nil {
				return channelsapp.GroupPricing{}, err
			}
			return channelsapp.GroupPricing{GroupCode: got.GroupCode, Currency: got.Currency, RateMicrocredits: got.RateMicrocredits, MultiplierBPS: got.MultiplierBPS}, nil
		},
		CreditPolicyMultiplier: billingsvc.CreditPolicyMultiplier,
		NormalizePriceCurrency: billingsvc.NormalizePriceCurrency,
		CombineMultipliers:     billingsvc.CombineMultiplierBPS,
		ConvertPrice: func(rateMicrocredits int64, raw int64) (int64, error) {
			return billingsvc.GroupPricing{RateMicrocredits: rateMicrocredits}.ConvertPrice(raw)
		},
		CreditAmount:        billingrules.CreditAmount,
		NormalizeResolution: billingsvc.NormalizeBillingResolution,
		QuoteModelPrice:     modelPriceQuoteAdapter(pricing),
		ApplyProtocolAuth:   generationapp.ApplyProtocolAuth,
		RequestProtocolRecords: func() []channelsapp.RequestProtocolRecord {
			return buildRequestProtocolRecords(center)
		},
		PublishDeclarativeProtocol: func(actorID, id, expectedSHA256 string, build func(nextVersion string) ([]byte, error)) (channelsapp.PublishedRequestProtocol, error) {
			return publishDeclarativeProtocol(store, center, actorID, id, expectedSHA256, build)
		},
	})
}

func buildRequestProtocolRecords(center *pluginruntime.Center) []channelsapp.RequestProtocolRecord {
	if center == nil {
		return nil
	}
	out := []channelsapp.RequestProtocolRecord{}
	for _, record := range center.ExportSnapshot() {
		management := adminapp.PluginManagementFromView(record.View)
		if management.Kind != adminsvc.PluginKindProtocol {
			continue
		}
		var manifest protocol.Manifest
		if json.Unmarshal(record.Raw, &manifest) != nil {
			continue
		}
		editable := record.Source == adminsvc.PluginOriginUploaded && channelssvc.IsEditableDeclarativeProtocolManifest(manifest)
		history := make([]channelsapp.RequestProtocolHistoryRecord, 0, len(record.History))
		for index := len(record.History) - 1; index >= 0; index-- {
			release := record.History[index]
			verified, err := center.VerifiedRequestManifest(record.Metadata.ID, release, record.Metadata.Enabled)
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
			UpstreamKind: adminsvc.ProtocolUpstreamKind(manifest.Metadata.ID, record.Source),
			History:      history,
		})
	}
	return out
}

func publishDeclarativeProtocol(store *gorm.DB, center *pluginruntime.Center, actorID, id, expectedSHA256 string, build func(nextVersion string) ([]byte, error)) (channelsapp.PublishedRequestProtocol, error) {
	installed, err := center.PublishDeclarativeProtocol(id, expectedSHA256, build)
	if err != nil {
		return channelsapp.PublishedRequestProtocol{}, err
	}
	now := time.Now().UTC()
	state := &admindto.PluginPlatformState{
		PluginID: installed.Manifest.ID, Available: installed.Status == "enabled",
		UpdatedBy: actorID, CreatedAt: now, UpdatedAt: now,
	}
	if err := adminsvc.SavePluginPlatformState(store, state); err != nil {
		return channelsapp.PublishedRequestProtocol{}, err
	}
	return channelsapp.PublishedRequestProtocol{
		ID: installed.Manifest.ID, Version: installed.Manifest.Version,
		SHA256: installed.SHA256, Status: installed.Status,
	}, nil
}
