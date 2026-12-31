package application

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func (svc APILogs) decorateAPICallLogs(store *gorm.DB, logs []logsdto.APICallLogView) error {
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
	tasksByID := map[string]generationsvc.TaskLogSnapshot{}
	if len(idList) > 0 {
		tasks, err := generationsvc.APICallLogTaskLogSnapshots(store, idList)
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
		if resourceID := storagesvc.ResourceIDFromLogReference(previews[i].url); resourceID != "" {
			resourceIDs = append(resourceIDs, resourceID)
		}
	}
	resourcesByID := map[string]storagedto.Resource{}
	if len(resourceIDs) > 0 {
		if resources, err := storagesvc.ResourcesForLog(store, resourceIDs); err == nil {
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
			resolved := svc.protocolMeta.ProtocolAnalyticsMeta("", "", task.ProtocolBindingJSON)
			if resolved.PluginID != "" || resolved.ProviderID != "" {
				logs[i].APICallProtocol = logsdto.APICallProtocol{
					ProtocolPluginID:      strings.TrimSpace(resolved.PluginID),
					ProtocolPluginName:    strings.TrimSpace(resolved.PluginName),
					ProtocolPluginVersion: strings.TrimSpace(resolved.PluginVersion),
					ProtocolProviderID:    strings.TrimSpace(resolved.ProviderID),
				}
			}
		}
		previewURL, previewKind := previews[i].url, previews[i].kind
		if previewURL != "" {
			if strings.HasPrefix(previewURL, "/api/resources/") {
				logs[i].MediaPreviewURL = "/api/admin/api-logs/" + logs[i].ID + "/media"
				if resourceID := storagesvc.ResourceIDFromLogReference(previewURL); resourceID != "" {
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

func (svc APILogs) decorateAPICallLogSummaries(store *gorm.DB, logs []logsdto.APICallLogView) error {
	channelNames, err := channelssvc.HistoricalSystemChannelNames(store)
	if err != nil {
		return err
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
	users, err := userssvc.AuthAccountsByIDs(store, userIDs)
	if err != nil {
		return err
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
	ordersByID, err := billingsvc.BillingOrderLogSnapshotsByIDs(store, orderIDs)
	if err != nil {
		return err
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

func (svc APILogs) decorateAPILogGeneration(store *gorm.DB, log *logsdto.APICallLogView) {
	if log == nil {
		return
	}
	snapshot, source := svc.apiLogGenerationSnapshotFor(store, log)
	if snapshot == nil {
		return
	}
	content := &logsdto.APICallGenerationContent{
		Prompt:     safeAdminLogText(snapshot.Prompt, 64<<10),
		Source:     source,
		Incomplete: snapshot.Incomplete,
		References: []logsdto.APICallGenerationReference{},
	}
	taskOwnershipInvalid := false
	if log.TaskID != "" {
		if task, err := generationsvc.TaskLogSnapshotByID(store, log.TaskID); err == nil && task != nil && task.UserID != log.UserID {
			taskOwnershipInvalid = true
		}
	}
	resourceIDs := make([]string, 0, len(snapshot.References))
	for _, ref := range snapshot.References {
		if ref.ResourceID != "" {
			resourceIDs = append(resourceIDs, ref.ResourceID)
		}
	}
	resourcesByID := map[string]storagedto.Resource{}
	if !taskOwnershipInvalid && len(resourceIDs) > 0 {
		if resources, err := storagesvc.ResourcesForLog(store, resourceIDs); err == nil {
			for _, resource := range resources {
				resourcesByID[resource.ID] = resource
			}
		}
	}
	for _, ref := range snapshot.References {
		item := logsdto.APICallGenerationReference{
			ID:    ref.ID,
			Kind:  ref.Kind,
			Label: safeAdminLogText(ref.Label, 80),
			Name:  safeAdminLogText(ref.Name, 256),
			Role:  ref.Role,
		}
		if adminLogReferenceAvailable(log, ref.ResourceID, ref.Kind, taskOwnershipInvalid, resourcesByID) {
			item.Available = true
			item.MediaURL = "/api/admin/api-logs/" + url.PathEscape(log.ID) + "/references/" + url.PathEscape(ref.ID) + "/media"
		} else {
			item.UnavailableReason = "原始媒体不存在或不可访问"
			if strings.TrimSpace(ref.ResourceID) == "" {
				item.UnavailableReason = "该请求未保存可验证的原始媒体"
			}
			content.Incomplete = true
		}
		content.References = append(content.References, item)
	}
	if content.Incomplete {
		content.Note = "部分历史内容或原始媒体未保存，无法完整还原；仅展示可验证的请求内容。"
	}
	log.GenerationContent = content
}

func (svc APILogs) apiLogGenerationSnapshotFor(store *gorm.DB, log *logsdto.APICallLogView) (*logssvc.ApiLogGenerationSnapshot, string) {
	if log == nil || log.RequestKind != logsdto.ApiCallRequestKindCreate {
		return nil, ""
	}
	if log.GenerationContentJSON != "" && len(log.GenerationContentJSON) <= logssvc.MaxGenerationSnapshotBytes {
		var snapshot logssvc.ApiLogGenerationSnapshot
		if json.Unmarshal([]byte(log.GenerationContentJSON), &snapshot) == nil && snapshot.Version == 1 && len(snapshot.References) <= logssvc.MaxGenerationReferences {
			return &snapshot, "snapshot"
		}
	}
	if log.TaskID != "" {
		if task, err := generationsvc.TaskLogSnapshotByID(store, log.TaskID); err == nil && task != nil && task.UserID == log.UserID {
			if input, ok := generationInputFromTaskSnapshot(*task); ok {
				snapshot := buildAdminGenerationSnapshot(log.ID, input)
				snapshot.Incomplete = true
				return &snapshot, "task"
			}
		}
	}
	input, ok := logssvc.GenerationInputFromRequestBody(log.RequestBody)
	if !ok {
		return nil, ""
	}
	snapshot := buildAdminGenerationSnapshot(log.ID, input)
	snapshot.Incomplete = true
	return &snapshot, "request"
}

func (svc APILogs) apiLogReferenceResource(store *gorm.DB, log *logsdto.APICallLogView, ref logssvc.ApiLogGenerationReference) (*storagedto.Resource, error) {
	if log == nil || ref.ResourceID == "" || log.UserID == "" {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	if log.TaskID != "" {
		if task, err := generationsvc.TaskLogSnapshotByID(store, log.TaskID); err == nil && task != nil && task.UserID != log.UserID {
			return nil, errors.New("原始媒体不存在或不可访问")
		}
	}
	resource, err := storagesvc.ResourceForLogUser(store, log.UserID, ref.ResourceID)
	if err != nil || resource.Status != "ready" || (ref.Kind != "image" && ref.Kind != "video" && ref.Kind != "audio") || !strings.HasPrefix(strings.ToLower(resource.MimeType), ref.Kind+"/") {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	return &resource, nil
}

func adminLogReferenceAvailable(log *logsdto.APICallLogView, resourceID, kind string, taskOwnershipInvalid bool, resourcesByID map[string]storagedto.Resource) bool {
	if log == nil || resourceID == "" || log.UserID == "" || taskOwnershipInvalid {
		return false
	}
	if kind != "image" && kind != "video" && kind != "audio" {
		return false
	}
	resource, ok := resourcesByID[resourceID]
	return ok && resource.UserID == log.UserID && resource.Status == "ready" && strings.HasPrefix(strings.ToLower(resource.MimeType), kind+"/")
}

func buildAdminGenerationSnapshot(seed string, input logssvc.GenerationSnapshotInput) logssvc.ApiLogGenerationSnapshot {
	snapshot := logssvc.ApiLogGenerationSnapshot{
		Version:    1,
		Prompt:     safeAdminLogText(input.Prompt, 64<<10),
		References: []logssvc.ApiLogGenerationReference{},
	}
	if len([]rune(input.Prompt)) > 64<<10 {
		snapshot.Incomplete = true
	}
	groups := []struct {
		kind, label string
		refs        []string
	}{
		{"image", "图片", input.ReferenceImages},
		{"video", "视频", input.ReferenceVideos},
		{"audio", "音频", input.ReferenceAudios},
	}
	for _, group := range groups {
		for i, ref := range group.refs {
			if len(snapshot.References) >= logssvc.MaxGenerationReferences {
				snapshot.Incomplete = true
				break
			}
			label := group.label + strconv.Itoa(i+1)
			item := logssvc.ApiLogGenerationReference{
				ID:         logssvc.GenerationReferenceID(seed, group.kind, i+1),
				Kind:       group.kind,
				Label:      label,
				Name:       label,
				ResourceID: storagesvc.ResourceIDFromLogReference(ref),
			}
			snapshot.References = append(snapshot.References, item)
		}
	}
	logssvc.AddMissingGenerationMentions(&snapshot, seed)
	return snapshot
}

func generationInputFromTaskSnapshot(task generationsvc.TaskLogSnapshot) (logssvc.GenerationSnapshotInput, bool) {
	payload := generationsvc.ParseTaskInputMap(task.InputJSON)
	input := logssvc.GenerationSnapshotInput{Prompt: strings.TrimSpace(task.Prompt)}
	if prompt, _ := payload["prompt"].(string); input.Prompt == "" && strings.TrimSpace(prompt) != "" {
		input.Prompt = strings.TrimSpace(prompt)
	}
	for _, key := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		items, _ := payload[key].([]any)
		for _, item := range items {
			ref := ""
			switch typed := item.(type) {
			case string:
				ref = typed
			case map[string]any:
				for _, field := range []string{"resourceId", "storageKey", "url", "dataUrl"} {
					if text, _ := typed[field].(string); text != "" {
						ref = text
						break
					}
				}
			}
			switch key {
			case "referenceImages":
				input.ReferenceImages = append(input.ReferenceImages, ref)
			case "referenceVideos":
				input.ReferenceVideos = append(input.ReferenceVideos, ref)
			case "referenceAudios":
				input.ReferenceAudios = append(input.ReferenceAudios, ref)
			}
		}
	}
	return input, input.Prompt != "" || len(input.ReferenceImages)+len(input.ReferenceVideos)+len(input.ReferenceAudios) > 0
}

func taskMediaPreview(task generationsvc.TaskLogSnapshot) (string, string) {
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

func safeAdminLogText(value string, limit int) string {
	value = logssvc.GenerationLinkPattern.ReplaceAllString(value, "[媒体地址已隐藏]")
	value = logssvc.GenerationSecretPattern.ReplaceAllString(value, "[REDACTED]")
	value = logssvc.GenerationBearerPattern.ReplaceAllString(value, "[REDACTED]")
	return kernel.TruncateRunes(strings.ToValidUTF8(value, "\uFFFD"), limit)
}
