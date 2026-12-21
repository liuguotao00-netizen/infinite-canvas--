package application

import (
	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// SettingsChannelAdapter 实现 settings.ChannelSettingsPort，把 settings 聚合与 channels 持久化解耦。
// 主流程把它注入 settings/application.Deps.Channels 即可复用同一套系统渠道语义。
type SettingsChannelAdapter struct{}

// 编译期确认适配器满足 settings 模块的渠道端口契约。
var _ settingsapp.ChannelSettingsPort = SettingsChannelAdapter{}

func (SettingsChannelAdapter) NormalizeChannels(channels []settingsdto.ChannelConfig) []settingsdto.ChannelConfig {
	out := make([]settingsdto.ChannelConfig, 0, len(channels))
	for _, item := range channels {
		out = append(out, DTOFromModelChannel(channelssvc.NormalizeModelChannel(ModelChannelFromDTO(item))))
	}
	return out
}

func (SettingsChannelAdapter) ListChannels(tx *gorm.DB) ([]settingsdto.ChannelConfig, error) {
	rows, err := channelssvc.LoadSystemChannels(tx)
	if err != nil {
		return nil, err
	}
	out := make([]settingsdto.ChannelConfig, 0, len(rows))
	for _, row := range rows {
		out = append(out, DTOFromModelChannel(row))
	}
	return out, nil
}

func (SettingsChannelAdapter) HydrateChannels(tx *gorm.DB, channels []settingsdto.ChannelConfig) ([]settingsdto.ChannelConfig, error) {
	rows := make([]channelsdto.ModelChannel, 0, len(channels))
	for _, item := range channels {
		rows = append(rows, ModelChannelFromDTO(item))
	}
	hydrated, err := channelssvc.HydrateChannelsFromChannelModels(tx, rows)
	if err != nil {
		return nil, err
	}
	out := make([]settingsdto.ChannelConfig, 0, len(hydrated))
	for _, row := range hydrated {
		out = append(out, DTOFromModelChannel(row))
	}
	return out, nil
}

func (SettingsChannelAdapter) AttachInventoryStats(tx *gorm.DB, channels []settingsdto.ChannelConfig) error {
	rows := make([]channelsdto.ModelChannel, 0, len(channels))
	for _, item := range channels {
		rows = append(rows, ModelChannelFromDTO(item))
	}
	if err := channelssvc.AttachChannelModelInventoryStats(tx, rows); err != nil {
		return err
	}
	for i := range channels {
		channels[i].InventoryModelCount = rows[i].InventoryModelCount
		channels[i].EnabledModelCount = rows[i].EnabledModelCount
	}
	return nil
}

func (SettingsChannelAdapter) SaveChannels(tx *gorm.DB, channels []settingsdto.ChannelConfig) error {
	rows := make([]channelsdto.ModelChannel, 0, len(channels))
	for _, item := range channels {
		rows = append(rows, channelssvc.NormalizeModelChannel(ModelChannelFromDTO(item)))
	}
	if err := channelsrepository.NewStore(tx).ReplaceModelChannels(rows); err != nil {
		return err
	}
	for _, row := range rows {
		if err := channelssvc.SaveChannelMediaTransportSetting(tx, row.ID, row.MediaTransport); err != nil {
			return err
		}
		if err := channelssvc.RefreshChannelModelsCache(tx, row.ID); err != nil {
			return err
		}
	}
	return nil
}

// ModelChannelFromDTO 把 settings 渠道 DTO 映射为渠道模块模型（不读取 gorm 元数据）。
func ModelChannelFromDTO(item settingsdto.ChannelConfig) channelsdto.ModelChannel {
	models := item.Models
	if models == nil {
		models = []string{}
	}
	return channelsdto.ModelChannel{
		ID:                  item.ID,
		APIFormat:           item.APIFormat,
		Name:                item.Name,
		BaseURL:             item.BaseURL,
		APIKey:              item.APIKey,
		Models:              models,
		InventoryModelCount: item.InventoryModelCount,
		EnabledModelCount:   item.EnabledModelCount,
		Timeout:             item.Timeout,
		Enabled:             item.Enabled,
		Remark:              item.Remark,
		UploadAPIKey:        item.UploadAPIKey,
		BridgeID:            item.BridgeID,
		ModelCapabilities:   item.ModelCapabilities,
		RetiredModelsJSON:   item.RetiredModelsJSON,
		MediaTransport:      item.MediaTransport,
		RetiredModels:       item.RetiredModels,
		SortOrder:           item.SortOrder,
		CreatedAt:           item.CreatedAt,
		UpdatedAt:           item.UpdatedAt,
	}
}

// DTOFromModelChannel 把渠道模块模型映射为 settings 渠道 DTO。
func DTOFromModelChannel(row channelsdto.ModelChannel) settingsdto.ChannelConfig {
	models := row.Models
	if models == nil {
		models = []string{}
	}
	return settingsdto.ChannelConfig{
		ID:                  row.ID,
		APIFormat:           row.APIFormat,
		Name:                row.Name,
		BaseURL:             row.BaseURL,
		APIKey:              row.APIKey,
		Models:              models,
		InventoryModelCount: row.InventoryModelCount,
		EnabledModelCount:   row.EnabledModelCount,
		Timeout:             row.Timeout,
		Enabled:             row.Enabled,
		Remark:              row.Remark,
		UploadAPIKey:        row.UploadAPIKey,
		BridgeID:            row.BridgeID,
		ModelCapabilities:   row.ModelCapabilities,
		RetiredModelsJSON:   row.RetiredModelsJSON,
		MediaTransport:      row.MediaTransport,
		RetiredModels:       row.RetiredModels,
		SortOrder:           row.SortOrder,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}
}
