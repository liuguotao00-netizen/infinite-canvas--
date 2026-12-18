package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func keepPrivateAPIKeys(settings *model.Settings, saved model.Settings) {
	for i := range settings.Private.Channels {
		current := &settings.Private.Channels[i]
		savedChannel, ok := savedChannelByID(current.ID, saved.Private.Channels)
		if !ok {
			savedChannel, ok = findSavedChannel(*current, saved.Private.Channels, i)
		}
		if !ok {
			continue
		}
		if strings.TrimSpace(current.APIKey) == "" {
			current.APIKey = savedChannel.APIKey
		}
		if strings.TrimSpace(current.UploadAPIKey) == "" {
			current.UploadAPIKey = savedChannel.UploadAPIKey
		}
	}
}

func savedChannelByID(id string, saved []model.ModelChannel) (model.ModelChannel, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.ModelChannel{}, false
	}
	for _, item := range saved {
		if item.ID == id {
			return item, true
		}
	}
	return model.ModelChannel{}, false
}

func findSavedChannel(channel model.ModelChannel, saved []model.ModelChannel, index int) (model.ModelChannel, bool) {
	for _, item := range saved {
		if item.Name == channel.Name && item.BaseURL == channel.BaseURL {
			return item, true
		}
	}
	if index >= 0 && index < len(saved) {
		return saved[index], true
	}
	return model.ModelChannel{}, false
}

func SelectModelChannel(modelName string) (model.ModelChannel, error) {
	return SelectModelChannelForModel(modelName, "", true)
}

func SelectModelChannelForModel(modelName string, channelID string, publicOnly bool) (model.ModelChannel, error) {
	_ = publicOnly
	modelName = strings.TrimSpace(modelName)
	channelID = strings.TrimSpace(channelID)
	if channelID != "" {
		channel, found, err := repository.GetModelChannel(channelID)
		if err != nil {
			return model.ModelChannel{}, err
		}
		if !found || !channel.Enabled {
			return model.ModelChannel{}, errors.New("指定模型渠道不可用")
		}
		if modelName != "" {
			row, ok, err := repository.GetChannelModel(channel.ID, modelName)
			if err != nil {
				return model.ModelChannel{}, err
			}
			if !ok || !row.Enabled {
				return model.ModelChannel{}, errors.New("指定模型渠道不可用")
			}
		}
		return channel, nil
	}
	if modelName == "" {
		return model.ModelChannel{}, errors.New("缺少模型")
	}
	enabled := true
	rows, err := repository.ListChannelModels(repository.ChannelModelListFilter{Enabled: &enabled})
	if err != nil {
		return model.ModelChannel{}, err
	}
	for _, row := range rows {
		if strings.TrimSpace(row.ModelKey) != modelName {
			continue
		}
		channel, found, err := repository.GetModelChannel(row.ChannelID)
		if err != nil {
			return model.ModelChannel{}, err
		}
		if found && channel.Enabled {
			return channel, nil
		}
	}
	return model.ModelChannel{}, errors.New("没有可用供应线路")
}

func HTTPClientForChannel(channel model.ModelChannel) *http.Client {
	timeout := channel.Timeout
	if timeout <= 0 {
		timeout = 600
	}
	return &http.Client{Timeout: time.Duration(timeout) * time.Second}
}

func BuildModelChannelURL(channel model.ModelChannel, path string) string {
	if IsGeminiChannel(channel) {
		return BuildGeminiChannelURL(channel, path)
	}
	return buildOpenAIModelChannelURL(channel, path)
}

func buildOpenAIModelChannelURL(channel model.ModelChannel, path string) string {
	baseURL := normalizeModelChannelBaseURL(channel.BaseURL)
	lowerBaseURL := strings.ToLower(baseURL)
	if !strings.HasSuffix(lowerBaseURL, "/v1") && !strings.HasSuffix(lowerBaseURL, "/api/v3") && !strings.HasSuffix(lowerBaseURL, "/api/plan/v3") && !strings.HasSuffix(lowerBaseURL, "/api/paas/v4") {
		baseURL += "/v1"
	}
	return baseURL + path
}

func normalizeModelChannelBaseURL(baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		path := strings.TrimRight(parsed.Path, "/")
		lowerPath := strings.ToLower(path)
		for _, versionPath := range []string{"/api/plan/v3", "/api/paas/v4"} {
			if index := strings.Index(lowerPath, versionPath); index >= 0 {
				end := index + len(versionPath)
				if len(lowerPath) == end || lowerPath[end] == '/' {
					parsed.Path = path[:end]
					parsed.RawPath = ""
					parsed.RawQuery = ""
					parsed.Fragment = ""
					return strings.TrimRight(parsed.String(), "/")
				}
			}
		}
	}
	return baseURL
}

func uniqueModelNames(models []string) []string {
	result := []string{}
	seen := map[string]bool{}
	for _, item := range models {
		name := strings.TrimSpace(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		result = append(result, name)
	}
	return result
}

func repairDefaultModel(current string, models []string, preferred func(string) bool) string {
	current = strings.TrimSpace(current)
	for _, item := range models {
		if item == current {
			return current
		}
	}
	if preferred != nil {
		for _, item := range models {
			if preferred(item) {
				return item
			}
		}
	}
	if len(models) > 0 {
		return models[0]
	}
	return ""
}

func normalizeModelChannel(channel model.ModelChannel) model.ModelChannel {
	channel.APIFormat = normalizeChannelAPIFormat(channel.APIFormat)
	if channel.ID == "" {
		channel.ID = stableModelChannelID(channel)
	}
	if channel.Models == nil {
		channel.Models = []string{}
	}
	if channel.Timeout <= 0 {
		channel.Timeout = 600
	}
	if strings.TrimSpace(channel.RetiredModelsJSON) != "" {
		var retired []string
		if err := json.Unmarshal([]byte(channel.RetiredModelsJSON), &retired); err == nil {
			channel.RetiredModels = retired
		}
	} else if len(channel.RetiredModels) > 0 {
		if encoded, err := json.Marshal(channel.RetiredModels); err == nil {
			channel.RetiredModelsJSON = string(encoded)
		}
	}
	if channel.MediaTransport == nil {
		channel.MediaTransport = &model.ReferenceMediaTransport{}
	}
	return channel
}

func resolveAdminChannel(index *int, channel model.ModelChannel) (model.ModelChannel, error) {
	resolved := normalizeModelChannel(channel)
	if strings.TrimSpace(resolved.APIKey) == "" {
		saved, err := LoadSystemChannels()
		if err != nil {
			return model.ModelChannel{}, err
		}
		if index != nil && *index >= 0 && *index < len(saved) {
			if resolved.APIKey == "" {
				resolved.APIKey = saved[*index].APIKey
			}
			if resolved.BaseURL == "" {
				resolved.BaseURL = saved[*index].BaseURL
			}
			if resolved.Name == "" {
				resolved.Name = saved[*index].Name
			}
		}
		if resolved.APIKey == "" {
			if savedChannel, ok := findSavedChannel(resolved, saved, -1); ok {
				resolved.APIKey = savedChannel.APIKey
			}
		}
	}
	if strings.TrimSpace(resolved.BaseURL) == "" {
		return model.ModelChannel{}, safeMessageError{message: "缺少接口地址"}
	}
	if strings.TrimSpace(resolved.APIKey) == "" {
		return model.ModelChannel{}, safeMessageError{message: "缺少 API Key"}
	}
	return resolved, nil
}

func readAdminChannelError(body []byte, statusCode int, fallback string) error {
	var payload struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg string `json:"msg"`
	}
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil {
		if payload.Error != nil && strings.TrimSpace(payload.Error.Message) != "" {
			return safeMessageError{message: payload.Error.Message}
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return safeMessageError{message: payload.Msg}
		}
	}
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return safeMessageError{message: fmt.Sprintf("上游接口鉴权失败（%d），请检查 API Key、套餐权限或模型权限", statusCode)}
	}
	if statusCode == http.StatusTooManyRequests {
		return safeMessageError{message: "上游接口限流或额度不足（429），请稍后重试或检查额度"}
	}
	if statusCode > 0 {
		return safeMessageError{message: fmt.Sprintf("%s：%d", fallback, statusCode)}
	}
	return safeMessageError{message: fallback}
}

func stableModelChannelID(channel model.ModelChannel) string {
	return "channel-" + providerSecureHash([]string{channel.Name, channel.BaseURL})
}

func providerSecureHash(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}

func publicChannelInfos(channels []model.ModelChannel) []model.PublicModelChannelInfo {
	result := []model.PublicModelChannelInfo{}
	for _, channel := range channels {
		if !channel.Enabled || channel.BaseURL == "" || len(channel.Models) == 0 {
			continue
		}
		models := append([]string{}, channel.Models...)
		result = append(result, model.PublicModelChannelInfo{
			ID:        channel.ID,
			APIFormat: channel.APIFormat,
			Name:      channel.Name,
			BaseURL:   channel.BaseURL,
			Models:    models,
			Timeout:   channel.Timeout,
			Enabled:   channel.Enabled,
			Remark:    channel.Remark,
		})
	}
	return result
}
