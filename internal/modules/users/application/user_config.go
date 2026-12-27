package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	usersrepository "mfncanvas/internal/modules/users/repository"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// CurrentUserConfig 返回当前用户模型配置与同步能力。
func (svc Service) CurrentUserConfig(ctx context.Context) (userssvc.UserConfigPayload, error) {
	store := svc.store
	user, ok := userssvc.UserFromContext(ctx)
	if !ok || user.ID == "" {
		return userssvc.UserConfigPayload{}, errors.New(kernel.MsgLoginRequired)
	}
	config, ok, err := usersrepository.NewStore(store).WithContext(ctx).GetUserConfig(user.ID)
	if err != nil {
		return userssvc.UserConfigPayload{}, err
	}
	result := userssvc.UserConfigPayload{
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

// SaveCurrentUserModelConfig 保存当前用户模型配置；禁止包含渠道地址或密钥字段。
func (svc Service) SaveCurrentUserModelConfig(ctx context.Context, raw json.RawMessage) (userssvc.UserConfigPayload, error) {
	store := svc.store
	user, ok := userssvc.UserFromContext(ctx)
	if !ok || user.ID == "" {
		return userssvc.UserConfigPayload{}, errors.New(kernel.MsgLoginRequired)
	}
	var incoming map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &incoming) != nil || incoming == nil {
		return userssvc.UserConfigPayload{}, errors.New("模型配置格式错误")
	}
	for _, forbidden := range []string{"baseUrl", "apiKey", "secretKey", "headers"} {
		if _, exists := incoming[forbidden]; exists {
			return userssvc.UserConfigPayload{}, errors.New("模型配置不允许包含渠道地址或密钥字段")
		}
	}
	delete(incoming, "channelTranslations")
	normalized, err := json.Marshal(incoming)
	if err != nil {
		return userssvc.UserConfigPayload{}, errors.New("模型配置格式错误")
	}
	repo := usersrepository.NewStore(store).WithContext(ctx)
	config, _, err := repo.GetUserConfig(user.ID)
	if err != nil {
		return userssvc.UserConfigPayload{}, err
	}
	current := kernel.Now()
	if config.UserID == "" {
		config.UserID = user.ID
		config.CreatedAt = current
	}
	config.ModelConfig = string(normalized)
	config.UpdatedAt = current
	if _, err := repo.SaveUserConfig(config); err != nil {
		return userssvc.UserConfigPayload{}, err
	}
	return svc.CurrentUserConfig(ctx)
}
