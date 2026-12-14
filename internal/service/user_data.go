package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

type UserConfigPayload struct {
	ModelConfig      json.RawMessage `json:"modelConfig,omitempty"`
	SyncCapabilities map[string]bool `json:"syncCapabilities,omitempty"`
}

type userModelConfigInput struct {
	LocalChannels []userLocalModelChannelInput `json:"localChannels"`
}

type userLocalModelCostInput struct {
	Model      string `json:"model"`
	Capability string `json:"capability"`
	Protocol   string `json:"protocol"`
}

type userLocalModelChannelInput struct {
	ID                string                     `json:"id"`
	Protocol          string                     `json:"protocol"`
	APIFormat         string                     `json:"apiFormat"`
	Name              string                     `json:"name"`
	BaseURL           string                     `json:"baseUrl"`
	APIKey            string                     `json:"apiKey"`
	Models            []string                   `json:"models"`
	ModelCapabilities map[string]string          `json:"modelCapabilities"`
	ModelCosts        []userLocalModelCostInput  `json:"modelCosts"`
}

func SelectUserLocalModelChannelForModel(userID string, modelName string, channelID string) (model.ModelChannel, error) {
	userID = strings.TrimSpace(userID)
	modelName = strings.TrimSpace(modelName)
	channelID = strings.TrimSpace(channelID)
	if userID == "" {
		return model.ModelChannel{}, errors.New(MsgLoginRequired)
	}
	user, ok, err := repository.GetUserByID(userID)
	if err != nil {
		return model.ModelChannel{}, err
	}
	if !ok || !UserCanUseLocalModelChannel(model.PublicUser(user)) {
		return model.ModelChannel{}, errors.New(MsgLocalChannelDenied)
	}
	if modelName == "" {
		return model.ModelChannel{}, errors.New("缺少模型名称")
	}
	if channelID == "" {
		return model.ModelChannel{}, errors.New("缺少模型渠道")
	}
	config, ok, err := repository.GetUserConfig(userID)
	if err != nil {
		return model.ModelChannel{}, err
	}
	if !ok || strings.TrimSpace(config.ModelConfig) == "" {
		return model.ModelChannel{}, errors.New("本地渠道不存在")
	}
	var modelConfig userModelConfigInput
	if err := json.Unmarshal([]byte(config.ModelConfig), &modelConfig); err != nil {
		return model.ModelChannel{}, err
	}
	for _, channel := range modelConfig.LocalChannels {
		if strings.TrimSpace(channel.ID) != channelID {
			continue
		}
		baseURL := strings.TrimSpace(channel.BaseURL)
		apiKey := strings.TrimSpace(channel.APIKey)
		if baseURL == "" || apiKey == "" {
			return model.ModelChannel{}, errors.New("本地渠道配置不完整")
		}
		models := userLocalChannelModels(channel.Models)
		if len(models) > 0 && !userLocalChannelHasModel(models, modelName) {
			return model.ModelChannel{}, errors.New("本地渠道不支持该模型")
		}
		apiFormat := normalizeChannelAPIFormat(channel.APIFormat)
		return model.ModelChannel{
			ID:        channelID,
			APIFormat: apiFormat,
			Name:      firstNonEmpty(strings.TrimSpace(channel.Name), "本地直连"),
			BaseURL:   baseURL,
			APIKey:    apiKey,
			Models:    models,
			Timeout:   600,
			Enabled:   true,
		}, nil
	}
	return model.ModelChannel{}, errors.New("本地渠道不存在")
}

func userLocalChannelModels(models []string) []string {
	result := make([]string, 0, len(models))
	seen := map[string]bool{}
	for _, item := range models {
		modelName := strings.TrimSpace(item)
		if modelName == "" || seen[modelName] {
			continue
		}
		result = append(result, modelName)
		seen[modelName] = true
	}
	return result
}

func userLocalChannelHasModel(models []string, modelName string) bool {
	for _, item := range models {
		if strings.EqualFold(strings.TrimSpace(item), modelName) {
			return true
		}
	}
	return false
}

func CurrentUserConfig(ctx context.Context) (UserConfigPayload, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return UserConfigPayload{}, errors.New(MsgLoginRequired)
	}
	config, ok, err := repository.GetUserConfig(user.ID)
	if err != nil {
		return UserConfigPayload{}, err
	}
	result := UserConfigPayload{
		SyncCapabilities: map[string]bool{
			"userData":  true,
			"workflows": true,
			"assets":    true,
		},
	}
	if !ok {
		return result, nil
	}
	if strings.TrimSpace(config.ModelConfig) != "" {
		result.ModelConfig = json.RawMessage(config.ModelConfig)
	}
	return result, nil
}

func SaveCurrentUserModelConfig(ctx context.Context, raw json.RawMessage) (UserConfigPayload, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return UserConfigPayload{}, errors.New(MsgLoginRequired)
	}
	config, _, err := repository.GetUserConfig(user.ID)
	if err != nil {
		return UserConfigPayload{}, err
	}
	current := now()
	if config.UserID == "" {
		config.UserID = user.ID
		config.CreatedAt = current
	}
	var incoming map[string]json.RawMessage
	if json.Unmarshal(raw, &incoming) == nil && incoming != nil {
		if json.Unmarshal(raw, new(userModelConfigInput)) != nil {
			return UserConfigPayload{}, errors.New("模型配置格式错误")
		}
		delete(incoming, "channelTranslations")
		raw, _ = json.Marshal(incoming)
	}
	previousModelConfig := config.ModelConfig
	config.ModelConfig = string(raw)
	config.UpdatedAt = current
	if _, err := repository.SaveUserConfig(config); err != nil {
		return UserConfigPayload{}, err
	}
	if err := syncUserLocalChannelModels(previousModelConfig, config.ModelConfig); err != nil {
		return UserConfigPayload{}, err
	}
	return CurrentUserConfig(ctx)
}

// syncUserLocalChannelModels 把用户本地模型渠道种进 channel_models。
// 硬切：每模型必须有 modelCosts[].protocol，且协议须在 user.custom-channel 目录内。
// 与系统渠道 ID 冲突的本地渠道跳过，避免覆盖系统 channel_models。
func syncUserLocalChannelModels(previousRaw, nextRaw string) error {
	systemIDs, err := systemChannelIDSet()
	if err != nil {
		return err
	}
	allowedProtocols := userCustomChannelProtocolSet()
	nextIDs := map[string]struct{}{}
	for _, channel := range parseUserLocalChannels(nextRaw) {
		stored, ok := modelChannelFromUserLocal(channel)
		if !ok {
			continue
		}
		if _, reserved := systemIDs[stored.ID]; reserved {
			continue
		}
		nextIDs[stored.ID] = struct{}{}
		if len(stored.Models) == 0 {
			if err := repository.SoftDeleteChannelModelsNotIn(stored.ID, nil); err != nil {
				return err
			}
			continue
		}
		costsByModel := userLocalModelCostIndex(channel)
		for _, modelKey := range stored.Models {
			cost := costsByModel[modelKey]
			protocolID := strings.TrimSpace(cost.Protocol)
			if protocolID == "" {
				return errors.New("本地渠道模型未绑定协议：" + modelKey)
			}
			if _, ok := allowedProtocols[protocolID]; !ok {
				return errors.New("协议不在用户渠道目录内：" + protocolID)
			}
			capability := strings.TrimSpace(cost.Capability)
			if capability == "" && channel.ModelCapabilities != nil {
				capability = strings.TrimSpace(channel.ModelCapabilities[modelKey])
			}
			if err := upsertUserLocalChannelModel(stored, modelKey, protocolID, capability); err != nil {
				return err
			}
		}
		if err := repository.SoftDeleteChannelModelsNotIn(stored.ID, stored.Models); err != nil {
			return err
		}
		if err := refreshChannelModelsCache(stored.ID); err != nil {
			return err
		}
	}
	for _, channel := range parseUserLocalChannels(previousRaw) {
		id := strings.TrimSpace(channel.ID)
		if id == "" {
			continue
		}
		if _, kept := nextIDs[id]; kept {
			continue
		}
		if _, reserved := systemIDs[id]; reserved {
			continue
		}
		if err := repository.SoftDeleteChannelModelsNotIn(id, nil); err != nil {
			return err
		}
	}
	return nil
}

func userCustomChannelProtocolSet() map[string]struct{} {
	out := map[string]struct{}{}
	for _, item := range PluginProviderCatalog(string(protocol.SurfaceUserCustomChannel), "", false) {
		id := strings.TrimSpace(item.ID)
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func userLocalModelCostIndex(channel userLocalModelChannelInput) map[string]userLocalModelCostInput {
	out := map[string]userLocalModelCostInput{}
	for _, item := range channel.ModelCosts {
		key := strings.TrimSpace(item.Model)
		if key == "" {
			continue
		}
		out[key] = item
	}
	return out
}

func parseUserLocalChannels(raw string) []userLocalModelChannelInput {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var modelConfig userModelConfigInput
	if json.Unmarshal([]byte(raw), &modelConfig) != nil {
		return nil
	}
	return modelConfig.LocalChannels
}

func modelChannelFromUserLocal(channel userLocalModelChannelInput) (model.ModelChannel, bool) {
	id := strings.TrimSpace(channel.ID)
	if id == "" {
		return model.ModelChannel{}, false
	}
	return model.ModelChannel{
		ID:        id,
		APIFormat: normalizeChannelAPIFormat(channel.APIFormat),
		Name:      firstNonEmpty(strings.TrimSpace(channel.Name), "本地直连"),
		BaseURL:   strings.TrimSpace(channel.BaseURL),
		APIKey:    strings.TrimSpace(channel.APIKey),
		Models:    userLocalChannelModels(channel.Models),
		Enabled:   true,
		Timeout:   600,
	}, true
}

func systemChannelIDSet() (map[string]struct{}, error) {
	settings, err := AdminSettings()
	if err != nil {
		return nil, err
	}
	ids := map[string]struct{}{}
	for _, channel := range settings.Private.Channels {
		id := strings.TrimSpace(channel.ID)
		if id != "" {
			ids[id] = struct{}{}
		}
	}
	return ids, nil
}

func currentUserConfig(ctx context.Context) (model.UserConfig, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return model.UserConfig{}, errors.New(MsgLoginRequired)
	}
	config, _, err := repository.GetUserConfig(user.ID)
	if err != nil {
		return model.UserConfig{}, err
	}
	if config.UserID == "" {
		config.UserID = user.ID
	}
	return config, nil
}

func saveCurrentUserConfigField(ctx context.Context, patch func(config *model.UserConfig)) (model.UserConfig, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return model.UserConfig{}, errors.New(MsgLoginRequired)
	}
	config, _, err := repository.GetUserConfig(user.ID)
	if err != nil {
		return model.UserConfig{}, err
	}
	current := now()
	if config.UserID == "" {
		config.UserID = user.ID
		config.CreatedAt = current
	}
	patch(&config)
	config.UpdatedAt = current
	return repository.SaveUserConfig(config)
}
