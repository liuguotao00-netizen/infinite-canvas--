package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func decorateAPICallLogs(logs []model.ApiCallLog) error {
	decorateAPICallLogSummaries(logs)
	taskIDs := map[string]bool{}
	for i := range logs {
		if strings.TrimSpace(logs[i].TaskID) != "" && (logs[i].Capability == "image" || logs[i].Capability == "video" || logs[i].Capability == "audio" || logs[i].Capability == "text") {
			taskIDs[logs[i].TaskID] = true
		}
	}
	idList := make([]string, 0, len(taskIDs))
	for id := range taskIDs {
		idList = append(idList, id)
	}
	tasks, err := repository.APICallLogTasks(idList)
	if err != nil {
		return err
	}
	tasksByID := map[string]model.Task{}
	for _, task := range tasks {
		tasksByID[task.ID] = task
	}
	type previewInfo struct {
		url  string
		kind string
	}
	previews := make([]previewInfo, len(logs))
	resourceIDs := make([]string, 0)
	for i := range logs {
		task, ok := tasksByID[logs[i].TaskID]
		if !ok || task.UserID != logs[i].UserID {
			continue
		}
		previews[i].url, previews[i].kind = taskMediaPreview(task)
		if resourceID := resourceIDFromPreviewURL(previews[i].url); resourceID != "" {
			resourceIDs = append(resourceIDs, resourceID)
		}
	}
	resourcesByID := map[string]model.Resource{}
	if len(resourceIDs) > 0 {
		if resources, err := repository.ResourcesByIDs(resourceIDs); err == nil {
			for _, resource := range resources {
				resourcesByID[resource.ID] = resource
			}
		}
	}
	for i := range logs {
		task, ok := tasksByID[logs[i].TaskID]
		if !ok || task.UserID != logs[i].UserID {
			continue
		}
		logs[i].TaskStatus = task.Status
		logs[i].MediaStage = task.MediaStage
		if logs[i].APICallProtocol.ProtocolPluginID == "" && strings.TrimSpace(task.ProtocolBindingJSON) != "" {
			if protocolMeta := protocolAnalyticsMeta("", "", task.ProtocolBindingJSON); protocolMeta.ProtocolPluginID != "" || protocolMeta.ProtocolProviderID != "" {
				logs[i].APICallProtocol = protocolMeta
			}
		}
		previewURL, previewKind := previews[i].url, previews[i].kind
		if previewURL != "" {
			if strings.HasPrefix(previewURL, "/api/resources/") {
				logs[i].MediaPreviewURL = "/api/admin/api-logs/" + logs[i].ID + "/media"
				if resourceID := resourceIDFromPreviewURL(previewURL); resourceID != "" {
					if resource, ok := resourcesByID[resourceID]; ok && resource.UserID == logs[i].UserID {
						logs[i].MediaWidth, logs[i].MediaHeight = resource.Width, resource.Height
					}
				}
			} else if strings.HasPrefix(previewURL, "https://") || strings.HasPrefix(previewURL, "http://") {
				logs[i].MediaPreviewURL = previewURL
			}
			logs[i].MediaPreviewKind = previewKind
		}
	}
	return nil
}

func decorateAPICallLogSummaries(logs []model.ApiCallLog) {
	channelNames := map[string]string{}
	if channels, err := repository.HistoricalSystemChannelReferences(); err == nil {
		for _, channel := range channels {
			channelNames[channel.ID] = channel.Name
		}
	}
	userIDs := make([]string, 0, len(logs))
	seenUsers := map[string]bool{}
	orderIDs := make([]string, 0, len(logs))
	seenOrders := map[string]bool{}
	for i := range logs {
		if logs[i].StartedAt.IsZero() {
			logs[i].StartedAt = logs[i].CreatedAt
		}
		if logs[i].UserID != "" && !seenUsers[logs[i].UserID] {
			seenUsers[logs[i].UserID] = true
			userIDs = append(userIDs, logs[i].UserID)
		}
		if logs[i].BillingOrderID != "" && !seenOrders[logs[i].BillingOrderID] {
			seenOrders[logs[i].BillingOrderID] = true
			orderIDs = append(orderIDs, logs[i].BillingOrderID)
		}
	}
	users, _ := repository.UsersByIDs(userIDs)
	for i := range logs {
		if logs[i].ChannelID == "" {
			if logs[i].ChannelName == "" {
				logs[i].ChannelName = "自定义渠道"
			}
		} else if name := channelNames[logs[i].ChannelID]; name != "" {
			logs[i].ChannelName = name
		} else if logs[i].ChannelName == "" {
			logs[i].ChannelName = "已删除渠道"
		}
		if user, ok := users[logs[i].UserID]; ok {
			if user.Username != "" {
				logs[i].UserAccount = user.Username
			}
			if logs[i].UserDisplayName == "" {
				logs[i].UserDisplayName = user.Username
			}
		}
	}
	ordersByID, _ := repository.BillingOrdersByIDs(orderIDs)
	for i := range logs {
		if strings.TrimSpace(logs[i].BillingOrderID) == "" {
			continue
		}
		order, ok := ordersByID[logs[i].BillingOrderID]
		if !ok || order.UserID != logs[i].UserID {
			continue
		}
		logs[i].BillingAvailable = true
		logs[i].BillingStatus = order.Status
		logs[i].BillingReservedAmount = order.ReservedAmountMicrocredits
		if order.Status == model.BillingStatusSettled {
			settled := order.ActualAmountMicrocredits
			logs[i].BillingSettledAmount = &settled
		}
	}
}

func taskMediaPreview(task model.Task) (string, string) {
	var result map[string]any
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil || result == nil {
		return "", ""
	}
	kind := ""
	switch {
	case strings.Contains(task.Type, "video"):
		kind = "video"
	case strings.Contains(task.Type, "image"):
		kind = "image"
	case strings.Contains(task.Type, "audio"):
		kind = "audio"
	}
	media, _ := result["media"].([]any)
	for _, entry := range media {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		if mediaType, _ := item["mediaType"].(string); mediaType != "" {
			kind = mediaType
		}
		for _, key := range []string{"url", "dataUrl", "storageKey"} {
			if text, _ := item[key].(string); strings.TrimSpace(text) != "" {
				return resolveTaskMediaPreviewURL(text), kind
			}
		}
	}
	for _, key := range []string{"url", "video_url", "image_url", "audio_url"} {
		if text, _ := result[key].(string); strings.TrimSpace(text) != "" {
			return resolveTaskMediaPreviewURL(text), kind
		}
	}
	return "", kind
}

func resolveTaskMediaPreviewURL(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "/api/resources/") || strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return value
	}
	if strings.HasPrefix(value, "resource:") {
		return "/api/resources/" + strings.TrimPrefix(value, "resource:") + "/file"
	}
	if strings.HasPrefix(value, "data:") {
		return ""
	}
	if id := resourceIDFromStorageKey(value); id != "" {
		return "/api/resources/" + id + "/file"
	}
	return ""
}

func resourceIDFromStorageKey(storageKey string) string {
	storageKey = strings.TrimSpace(storageKey)
	if strings.HasPrefix(storageKey, "resource:") {
		return strings.TrimPrefix(storageKey, "resource:")
	}
	return ""
}

func resourceIDFromPreviewURL(previewURL string) string {
	previewURL = strings.TrimSpace(previewURL)
	if !strings.HasPrefix(previewURL, "/api/resources/") {
		return ""
	}
	id := strings.TrimPrefix(previewURL, "/api/resources/")
	if index := strings.IndexAny(id, "/?"); index >= 0 {
		id = id[:index]
	}
	return strings.TrimSpace(id)
}
