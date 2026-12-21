package service

import (
	gorm "gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	"strings"
	"time"

	"github.com/google/uuid"
)

// UpsertMissingChannelModels 用渠道 Models 列表补缺失行，绝不按列表软删已有行。
func UpsertMissingChannelModels(store *gorm.DB, channel channelsdto.ModelChannel) error {
	channelID := strings.TrimSpace(channel.ID)
	if channelID == "" {
		return nil
	}
	for _, modelKey := range channel.Models {
		modelKey = strings.TrimSpace(modelKey)
		if modelKey == "" {
			continue
		}
		if err := ensureChannelModelRow(store, channel, modelKey); err != nil {
			return err
		}
	}
	return nil
}

// SyncChannelModelsForChannel 只补缺，不软删。
func SyncChannelModelsForChannel(store *gorm.DB, channel channelsdto.ModelChannel) error {
	if err := UpsertMissingChannelModels(store, channel); err != nil {
		return err
	}
	return RefreshChannelModelsCache(store, strings.TrimSpace(channel.ID))
}

// ensureChannelModelRow 为单个模型补 channel_models 行。已有非空协议不覆盖。
func ensureChannelModelRow(store *gorm.DB, channel channelsdto.ModelChannel, modelKey string) error {
	channelID := strings.TrimSpace(channel.ID)
	modelKey = strings.TrimSpace(modelKey)
	if channelID == "" || modelKey == "" {
		return nil
	}
	existing, found, err := channelsrepository.NewStore(store).GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	now := time.Now()
	item := channelsdto.ChannelModel{
		ID: uuid.NewString(), ChannelID: channelID, ModelKey: modelKey,
		ProviderModelKey: modelKey, DisplayName: "未分类", Capability: "",
		Protocol: "", Enabled: false, PriceConfigured: false, BillingMode: "fixed_request",
		PriceVersion: 1, CreatedAt: now, UpdatedAt: now,
	}
	_ = existing
	return channelsrepository.NewStore(store).UpsertChannelModel(item)
}

// hydrateChannelsFromChannelModels 运行时库存只读 channel_models；无行则 Models 为空。
func HydrateChannelsFromChannelModels(store *gorm.DB, channels []channelsdto.ModelChannel) ([]channelsdto.ModelChannel, error) {
	out := make([]channelsdto.ModelChannel, len(channels))
	copy(out, channels)
	for i := range out {
		rows, err := channelsrepository.NewStore(store).ListChannelModelsByChannelID(out[i].ID)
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
func AttachChannelModelInventoryStats(store *gorm.DB, channels []channelsdto.ModelChannel) error {
	rows, err := channelsrepository.NewStore(store).ListAllChannelModels()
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

func RefreshChannelModelsCache(store *gorm.DB, channelID string) error {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil
	}
	channel, found, err := channelsrepository.NewStore(store).GetModelChannel(channelID)
	if err != nil || !found {
		return err
	}
	hydrated, err := HydrateChannelsFromChannelModels(store, []channelsdto.ModelChannel{channel})
	if err != nil || len(hydrated) == 0 {
		return err
	}
	channel.Models = hydrated[0].Models
	return channelsrepository.NewStore(store).UpsertModelChannel(channel)
}

func BuildChannelModelProtocolBinding(store *gorm.DB, channel channelsdto.ModelChannel, modelKey string) (protocol, release string) {
	modelKey = strings.TrimSpace(modelKey)
	channelID := strings.TrimSpace(channel.ID)
	if channelID == "" || modelKey == "" {
		return "", ""
	}
	if row, found, err := channelsrepository.NewStore(store).GetChannelModel(channelID, modelKey); err != nil {
		return "", ""
	} else if found {
		return strings.TrimSpace(row.Protocol), strings.TrimSpace(row.ProtocolRelease)
	}
	return "", ""
}
