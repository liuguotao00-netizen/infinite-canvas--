package application

import (
	"encoding/json"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"strings"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func (svc Service) decorateAPICallLogs(store *gorm.DB, logs []logsdto.APICallLogView) error {
	if err := svc.decorateAPICallLogSummaries(store, logs); err != nil {
		return err
	}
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
	tasksByID := map[string]TaskInfo{}
	if svc.deps.TaskSnapshotsByIDs != nil {
		tasks, err := svc.deps.TaskSnapshotsByIDs(store, idList)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			tasksByID[task.ID] = task
		}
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
		if svc.deps.ResourceIDFromReference != nil {
			if resourceID := svc.deps.ResourceIDFromReference(previews[i].url); resourceID != "" {
				resourceIDs = append(resourceIDs, resourceID)
			}
		}
	}
	resourcesByID := map[string]storagedto.Resource{}
	if len(resourceIDs) > 0 && svc.deps.ResourcesByIDs != nil {
		if resources, err := svc.deps.ResourcesByIDs(store, resourceIDs); err == nil {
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
		logs[i].TaskStatus = taskstate.TaskStatus(task.Status)
		logs[i].MediaStage = task.MediaStage
		if logs[i].APICallProtocol.ProtocolPluginID == "" && strings.TrimSpace(task.ProtocolBindingJSON) != "" {
			if protocolMeta := svc.protocolAnalyticsMeta("", "", task.ProtocolBindingJSON); protocolMeta.ProtocolPluginID != "" || protocolMeta.ProtocolProviderID != "" {
				logs[i].APICallProtocol = protocolMeta
			}
		}
		previewURL, previewKind := previews[i].url, previews[i].kind
		if previewURL != "" {
			if strings.HasPrefix(previewURL, "/api/resources/") {
				logs[i].MediaPreviewURL = "/api/admin/api-logs/" + logs[i].ID + "/media"
				if svc.deps.ResourceIDFromReference != nil {
					if resourceID := svc.deps.ResourceIDFromReference(previewURL); resourceID != "" {
						if resource, ok := resourcesByID[resourceID]; ok && resource.UserID == logs[i].UserID {
							logs[i].MediaWidth, logs[i].MediaHeight = resource.Width, resource.Height
						}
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

func (svc Service) decorateAPICallLogSummaries(store *gorm.DB, logs []logsdto.APICallLogView) error {
	channelNames := map[string]string{}
	if svc.deps.HistoricalChannelNames != nil {
		channels, err := svc.deps.HistoricalChannelNames(store)
		if err != nil {
			return err
		}
		channelNames = channels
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
	users := map[string]UserInfo{}
	if svc.deps.UsersByIDs != nil {
		loaded, err := svc.deps.UsersByIDs(store, userIDs)
		if err != nil {
			return err
		}
		users = loaded
	}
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
	ordersByID := map[string]BillingOrderInfo{}
	if svc.deps.BillingOrdersByIDs != nil {
		loaded, err := svc.deps.BillingOrdersByIDs(store, orderIDs)
		if err != nil {
			return err
		}
		ordersByID = loaded
	}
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
		if order.Status == "settled" {
			settled := order.ActualAmountMicrocredits
			logs[i].BillingSettledAmount = &settled
		}
	}
	return nil
}

func taskMediaPreview(task TaskInfo) (string, string) {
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
				return logssvc.ResolveTaskMediaPreviewURL(text), kind
			}
		}
	}
	for _, key := range []string{"url", "video_url", "image_url", "audio_url"} {
		if text, _ := result[key].(string); strings.TrimSpace(text) != "" {
			return logssvc.ResolveTaskMediaPreviewURL(text), kind
		}
	}
	return "", kind
}
