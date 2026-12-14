package service

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// EnsureChannelModelsSynced 仅补齐缺失的 channel_models 行（不软删）。
// 库存真相源是 channel_models；model_channels.Models 只是反规范化缓存。
func EnsureChannelModelsSynced() error {
	channels, err := LoadSystemChannels()
	if err != nil {
		return err
	}
	for _, channel := range channels {
		if err := UpsertMissingChannelModels(channel); err != nil {
			return err
		}
		if err := refreshChannelModelsCache(channel.ID); err != nil {
			return err
		}
	}
	return nil
}

// UpsertMissingChannelModels 用渠道 Models 列表补缺失行，绝不按列表软删已有行。
func UpsertMissingChannelModels(channel model.ModelChannel) error {
	channelID := strings.TrimSpace(channel.ID)
	if channelID == "" {
		return nil
	}
	for _, modelKey := range channel.Models {
		modelKey = strings.TrimSpace(modelKey)
		if modelKey == "" {
			continue
		}
		if err := ensureChannelModelRow(channel, modelKey); err != nil {
			return err
		}
	}
	return nil
}

// SyncChannelModelsForChannel 只补缺，不软删。
func SyncChannelModelsForChannel(channel model.ModelChannel) error {
	if err := UpsertMissingChannelModels(channel); err != nil {
		return err
	}
	return refreshChannelModelsCache(strings.TrimSpace(channel.ID))
}

// ensureChannelModelRow 为单个模型补 channel_models 行。已有非空协议不覆盖。
func ensureChannelModelRow(channel model.ModelChannel, modelKey string) error {
	channelID := strings.TrimSpace(channel.ID)
	modelKey = strings.TrimSpace(modelKey)
	if channelID == "" || modelKey == "" {
		return nil
	}
	existing, found, err := repository.GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	capability := ""
	if channel.ModelCapabilities != nil {
		capability = strings.TrimSpace(channel.ModelCapabilities[modelKey])
	}
	now := time.Now()
	item := model.ChannelModel{
		ID: uuid.NewString(), ChannelID: channelID, ModelKey: modelKey,
		ProviderModelKey: modelKey, DisplayName: "未分类", Capability: capability,
		Protocol: "", Enabled: false, PriceConfigured: false, BillingMode: "fixed_request",
		PriceVersion: 1, CreatedAt: now, UpdatedAt: now,
	}
	_ = existing
	return repository.UpsertChannelModel(item)
}

// upsertUserLocalChannelModel 用户渠道硬切：按 modelCosts 写入协议并启用行（不覆盖已有站点价档）。
func upsertUserLocalChannelModel(channel model.ModelChannel, modelKey, protocolID, capability string) error {
	channelID := strings.TrimSpace(channel.ID)
	modelKey = strings.TrimSpace(modelKey)
	protocolID = strings.TrimSpace(protocolID)
	capability = strings.TrimSpace(capability)
	if channelID == "" || modelKey == "" || protocolID == "" {
		return nil
	}
	existing, found, err := repository.GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	now := time.Now()
	if found {
		existing.Protocol = protocolID
		if capability != "" {
			existing.Capability = capability
		}
		existing.Enabled = true
		existing.UpdatedAt = now
		if strings.TrimSpace(existing.CapabilityConfigJSON) == "" && capability != "" {
			if cfg := generation.DefaultModelCapabilityConfigForProtocol(protocolID, capability, modelKey); cfg != nil {
				if raw, marshalErr := json.Marshal(cfg); marshalErr == nil {
					existing.CapabilityConfigJSON = string(raw)
				}
			}
		}
		return repository.UpsertChannelModel(existing)
	}
	item := model.ChannelModel{
		ID: uuid.NewString(), ChannelID: channelID, ModelKey: modelKey,
		ProviderModelKey: modelKey, DisplayName: modelKey, Capability: capability,
		Protocol: protocolID, Enabled: true, PriceConfigured: false, BillingMode: "fixed_request",
		PriceVersion: 1, CreatedAt: now, UpdatedAt: now,
	}
	if capability != "" {
		if cfg := generation.DefaultModelCapabilityConfigForProtocol(protocolID, capability, modelKey); cfg != nil {
			if raw, marshalErr := json.Marshal(cfg); marshalErr == nil {
				item.CapabilityConfigJSON = string(raw)
			}
		}
	}
	return repository.UpsertChannelModel(item)
}

// hydrateChannelsFromChannelModels 运行时库存只读 channel_models；无行则 Models 为空。
func hydrateChannelsFromChannelModels(channels []model.ModelChannel) ([]model.ModelChannel, error) {
	out := make([]model.ModelChannel, len(channels))
	copy(out, channels)
	for i := range out {
		rows, err := repository.ListChannelModelsByChannelID(out[i].ID)
		if err != nil {
			return nil, err
		}
		models := make([]string, 0, len(rows))
		caps := map[string]string{}
		for _, row := range rows {
			if !row.Enabled {
				continue
			}
			key := strings.TrimSpace(row.ModelKey)
			if key == "" {
				continue
			}
			models = append(models, key)
			if capability := strings.TrimSpace(row.Capability); capability != "" {
				caps[key] = capability
			}
		}
		out[i].Models = models
		out[i].ModelCapabilities = caps
	}
	return out, nil
}

// AttachChannelModelInventoryStats 为 /api/admin/settings 附上各渠道 channel_models 统计。
// 管理端渠道页以 GET /api/admin/channels/models 聚合为准（见 web channel-inventory.ts）。
func AttachChannelModelInventoryStats(channels []model.ModelChannel) error {
	rows, err := repository.ListAllChannelModels()
	if err != nil {
		return err
	}
	type stat struct{ total, enabled int }
	stats := map[string]stat{}
	for _, row := range rows {
		channelID := strings.TrimSpace(row.ChannelID)
		if channelID == "" {
			continue
		}
		item := stats[channelID]
		item.total++
		if row.Enabled {
			item.enabled++
		}
		stats[channelID] = item
	}
	for i := range channels {
		channelID := strings.TrimSpace(channels[i].ID)
		if channelID == "" {
			continue
		}
		item := stats[channelID]
		channels[i].InventoryModelCount = item.total
		channels[i].EnabledModelCount = item.enabled
	}
	return nil
}

func refreshChannelModelsCache(channelID string) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil
	}
	channel, found, err := repository.GetModelChannel(channelID)
	if err != nil || !found {
		return err
	}
	hydrated, err := hydrateChannelsFromChannelModels([]model.ModelChannel{channel})
	if err != nil || len(hydrated) == 0 {
		return err
	}
	channel.Models = hydrated[0].Models
	channel.ModelCapabilities = hydrated[0].ModelCapabilities
	return repository.UpsertModelChannel(channel)
}

// ChannelModelProtocolBinding 返回渠道模型已绑定的协议。
func ChannelModelProtocolBinding(channel model.ModelChannel, modelKey string) (protocol, release string) {
	return channelModelProtocolBinding(channel, modelKey)
}

func channelModelProtocolBinding(channel model.ModelChannel, modelKey string) (protocol, release string) {
	modelKey = strings.TrimSpace(modelKey)
	channelID := strings.TrimSpace(channel.ID)
	if channelID == "" || modelKey == "" {
		return "", ""
	}
	if row, found, err := repository.GetChannelModel(channelID, modelKey); err != nil {
		return "", ""
	} else if found {
		return strings.TrimSpace(row.Protocol), strings.TrimSpace(row.ProtocolRelease)
	}
	return "", ""
}
