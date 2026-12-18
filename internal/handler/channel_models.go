package handler

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"mfncanvas/internal/service"
)

type channelModelRate struct {
	count int
	start time.Time
}

var (
	channelModelRateMu sync.Mutex
	channelModelRates  = map[string]channelModelRate{}
)

func enforceChannelModelRate(userID string, limit int, window time.Duration) bool {
	channelModelRateMu.Lock()
	defer channelModelRateMu.Unlock()
	now := time.Now()
	entry, ok := channelModelRates[userID]
	if !ok || now.Sub(entry.start) >= window {
		channelModelRates[userID] = channelModelRate{count: 1, start: now}
		return true
	}
	if entry.count >= limit {
		return false
	}
	entry.count++
	channelModelRates[userID] = entry
	return true
}

// UserChannelModels POST /api/v1/ai/models — 代拉用户本地渠道模型目录。
func UserChannelModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		FailWithStatus(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录或权限不足")
		return
	}
	if enabled, err := service.FeatureEnabled(service.FeatureCustomChannels); err != nil || !enabled {
		Fail(w, "自定义渠道未开放")
		return
	}
	if !service.UserCanUseLocalModelChannel(user) {
		Fail(w, service.MsgLocalChannelDenied)
		return
	}
	if !enforceChannelModelRate(user.ID, 30, time.Minute) {
		FailWithStatus(w, http.StatusTooManyRequests, "模型目录读取过于频繁，请稍后再试")
		return
	}
	var input service.ChannelModelsRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Fail(w, "模型渠道参数格式错误")
		return
	}
	catalog, err := service.FetchChannelModelCatalog(input)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, channelModelCatalogResponse{Models: catalog})
}
