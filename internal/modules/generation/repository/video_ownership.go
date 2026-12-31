package repository

import (
	"encoding/json"
	"strings"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	"mfncanvas/internal/platform/kernel"
)

// UserOwnsVideoTask 判断视频任务是否归属该用户：id 可为本地任务 ID 或上游 provider_request_id。
func (store *Store) UserOwnsVideoTask(userID, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if strings.TrimSpace(userID) == "" || id == "" {
		return false, nil
	}
	var count int64
	err := userOwnedTaskQuery(store.DB().Model(&generationmodel.Task{}), userID).
		Where("type IN (?, ?) AND (id = ? OR provider_request_id = ?)", "video", "canvas_video", id, id).Count(&count).Error
	return count > 0, err
}

// ResolveOwnedVideoTaskTarget 校验视频任务归属并返回代理拉流所需的权威目标信息（渠道 ID、单 Key ID、模型键与上游任务号）。
// id 可为本地任务 ID 或上游 provider_request_id；未命中时返回 found=false。
func (store *Store) ResolveOwnedVideoTaskTarget(userID, id string) (generationdto.VideoProxyTarget, bool, error) {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if userID == "" || id == "" {
		return generationdto.VideoProxyTarget{}, false, nil
	}
	var rows []generationmodel.Task
	err := userOwnedTaskQuery(store.DB().Model(&generationmodel.Task{}), userID).
		Where("type IN (?, ?) AND (id = ? OR provider_request_id = ?)", "video", "canvas_video", id, id).
		Order("created_at desc, id desc").
		Limit(1).
		Find(&rows).Error
	if err != nil {
		return generationdto.VideoProxyTarget{}, false, err
	}
	if len(rows) == 0 {
		return generationdto.VideoProxyTarget{}, false, nil
	}
	row := rows[0]
	channelID, modelKey := extractVideoTaskChannelAndModel(row)
	return generationdto.VideoProxyTarget{
		ChannelID:         channelID,
		ChannelKeyID:      strings.TrimSpace(row.ChannelKeyID),
		ModelKey:          modelKey,
		ProviderRequestID: strings.TrimSpace(row.ProviderRequestID),
	}, true, nil
}

func extractVideoTaskChannelAndModel(row generationmodel.Task) (string, string) {
	var binding struct {
		ChannelID     string `json:"channelId"`
		UpstreamModel string `json:"upstreamModel"`
		ProfileModel  string `json:"profileModel"`
	}
	if raw := strings.TrimSpace(row.ProtocolBindingJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &binding)
	}
	var envelope struct {
		Config struct {
			ChannelID string `json:"channelId"`
			Model     string `json:"model"`
		} `json:"config"`
		Exec struct {
			ChannelID string `json:"channelId"`
			ModelKey  string `json:"modelKey"`
		} `json:"_exec"`
	}
	if raw := strings.TrimSpace(row.InputJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &envelope)
	}
	channelID := kernel.FirstNonBlankRaw(
		strings.TrimSpace(binding.ChannelID),
		strings.TrimSpace(envelope.Exec.ChannelID),
		strings.TrimSpace(envelope.Config.ChannelID),
	)
	modelKey := kernel.FirstNonBlankRaw(
		strings.TrimSpace(envelope.Exec.ModelKey),
		strings.TrimSpace(binding.ProfileModel),
		strings.TrimSpace(binding.UpstreamModel),
		strings.TrimSpace(envelope.Config.Model),
		strings.TrimSpace(row.Model),
	)
	return channelID, modelKey
}
