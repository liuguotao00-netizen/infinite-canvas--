package application

import (
	"encoding/json"
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"net/url"
	"strconv"
	"strings"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
)

func safeGenerationText(value string, limit int, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" && secret != "system" {
			value = strings.ReplaceAll(value, secret, "[REDACTED]")
		}
	}
	value = logssvc.GenerationLinkPattern.ReplaceAllString(value, "[媒体地址已隐藏]")
	value = logssvc.GenerationSecretPattern.ReplaceAllString(value, "[REDACTED]")
	value = logssvc.GenerationBearerPattern.ReplaceAllString(value, "[REDACTED]")
	return truncateRunes(strings.ToValidUTF8(value, "\uFFFD"), limit)
}

// captureAPILogGenerationFromBody 使用截断前的原始请求体构建快照；请求体被截断时标记 Incomplete。
func (svc Service) captureAPILogGenerationFromBody(log *logsdto.ApiCallLog, originalBody string, requestBodyTruncated bool) {
	if log == nil || log.RequestKind != logsdto.ApiCallRequestKindCreate || strings.TrimSpace(log.GenerationContentJSON) != "" {
		return
	}
	if log.Capability != "video" && log.Capability != "image" && log.Capability != "audio" {
		return
	}
	input, ok := logssvc.GenerationInputFromRequestBody(originalBody)
	if !ok {
		return
	}
	snapshot := svc.buildGenerationSnapshot(log.ID, input)
	if requestBodyTruncated {
		snapshot.Incomplete = true
	}
	log.GenerationContentJSON = logssvc.EncodeGenerationSnapshot(snapshot)
}

func (svc Service) buildGenerationSnapshot(seed string, input logssvc.GenerationSnapshotInput) logssvc.ApiLogGenerationSnapshot {
	snapshot := logssvc.ApiLogGenerationSnapshot{Version: 1, Prompt: safeGenerationText(input.Prompt, 64<<10), References: []logssvc.ApiLogGenerationReference{}}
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
	resourceID := func(ref string) string {
		if svc.deps.ResourceIDFromReference != nil {
			return svc.deps.ResourceIDFromReference(ref)
		}
		return ""
	}
	for _, group := range groups {
		for i, ref := range group.refs {
			if len(snapshot.References) >= logssvc.MaxGenerationReferences {
				snapshot.Incomplete = true
				break
			}
			label := group.label + strconv.Itoa(i+1)
			item := logssvc.ApiLogGenerationReference{ID: logssvc.GenerationReferenceID(seed, group.kind, i+1), Kind: group.kind, Label: label, Name: label}
			item.ResourceID = resourceID(ref)
			snapshot.References = append(snapshot.References, item)
		}
	}
	logssvc.AddMissingGenerationMentions(&snapshot, seed)
	return snapshot
}

func (svc Service) apiLogGenerationSnapshotFor(store *gorm.DB, log *logsdto.APICallLogView) (*logssvc.ApiLogGenerationSnapshot, string) {
	if log == nil || log.RequestKind != logsdto.ApiCallRequestKindCreate {
		return nil, ""
	}
	if log.GenerationContentJSON != "" && len(log.GenerationContentJSON) <= logssvc.MaxGenerationSnapshotBytes {
		var snapshot logssvc.ApiLogGenerationSnapshot
		if json.Unmarshal([]byte(log.GenerationContentJSON), &snapshot) == nil && snapshot.Version == 1 && len(snapshot.References) <= logssvc.MaxGenerationReferences {
			return &snapshot, "snapshot"
		}
	}
	if log.TaskID != "" && svc.deps.TaskSnapshotByID != nil {
		if task, err := svc.deps.TaskSnapshotByID(store, log.TaskID); err == nil && task != nil && task.UserID == log.UserID {
			input, ok := svc.generationInputFromTask(*task)
			if ok {
				snapshot := svc.buildGenerationSnapshot(log.ID, input)
				snapshot.Incomplete = true
				return &snapshot, "task"
			}
		}
	}
	input, ok := logssvc.GenerationInputFromRequestBody(log.RequestBody)
	if !ok {
		return nil, ""
	}
	snapshot := svc.buildGenerationSnapshot(log.ID, input)
	snapshot.Incomplete = true
	return &snapshot, "request"
}

func (svc Service) generationInputFromTask(task TaskInfo) (logssvc.GenerationSnapshotInput, bool) {
	payload := svc.requireTaskInputMap(task.InputJSON)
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

func (svc Service) decorateAPILogGeneration(store *gorm.DB, log *logsdto.APICallLogView) {
	if log == nil {
		return
	}
	snapshot, source := svc.apiLogGenerationSnapshotFor(store, log)
	if snapshot == nil {
		return
	}
	content := &logsdto.APICallGenerationContent{Prompt: safeGenerationText(snapshot.Prompt, 64<<10), Source: source, Incomplete: snapshot.Incomplete, References: []logsdto.APICallGenerationReference{}}
	taskOwnershipInvalid := false
	if log.TaskID != "" && svc.deps.TaskSnapshotByID != nil {
		if task, err := svc.deps.TaskSnapshotByID(store, log.TaskID); err == nil && task != nil && task.UserID != log.UserID {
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
	if !taskOwnershipInvalid && len(resourceIDs) > 0 && svc.deps.ResourcesByIDs != nil {
		if resources, err := svc.deps.ResourcesByIDs(store, resourceIDs); err == nil {
			for _, resource := range resources {
				resourcesByID[resource.ID] = resource
			}
		}
	}
	for _, ref := range snapshot.References {
		item := logsdto.APICallGenerationReference{ID: ref.ID, Kind: ref.Kind, Label: safeGenerationText(ref.Label, 80), Name: safeGenerationText(ref.Name, 256), Role: ref.Role}
		if resourceAvailableForReference(log, ref.ResourceID, ref.Kind, taskOwnershipInvalid, resourcesByID) {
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

func resourceAvailableForReference(log *logsdto.APICallLogView, resourceID, kind string, taskOwnershipInvalid bool, resourcesByID map[string]storagedto.Resource) bool {
	if log == nil || resourceID == "" || log.UserID == "" || taskOwnershipInvalid {
		return false
	}
	if kind != "image" && kind != "video" && kind != "audio" {
		return false
	}
	resource, ok := resourcesByID[resourceID]
	if !ok || resource.UserID != log.UserID || resource.Status != "ready" || !strings.HasPrefix(strings.ToLower(resource.MimeType), kind+"/") {
		return false
	}
	return true
}

func (svc Service) apiLogReferenceResource(store *gorm.DB, log *logsdto.APICallLogView, ref logssvc.ApiLogGenerationReference) (*storagedto.Resource, error) {
	if log == nil || ref.ResourceID == "" || log.UserID == "" {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	if log.TaskID != "" && svc.deps.TaskSnapshotByID != nil {
		if task, err := svc.deps.TaskSnapshotByID(store, log.TaskID); err == nil && task != nil && task.UserID != log.UserID {
			return nil, errors.New("原始媒体不存在或不可访问")
		}
	}
	if svc.deps.ResourceForUser == nil {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	resource, err := svc.deps.ResourceForUser(store, log.UserID, ref.ResourceID)
	if err != nil || resource.Status != "ready" || (ref.Kind != "image" && ref.Kind != "video" && ref.Kind != "audio") || !strings.HasPrefix(strings.ToLower(resource.MimeType), ref.Kind+"/") {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	return &resource, nil
}

// PrepareAdminAPICallLogReferenceDelivery 返回原始素材资源（handler 负责流式输出）。
func (svc Service) PrepareAdminAPICallLogReferenceDelivery(actor Actor, logID, referenceID string) (*storagedto.Resource, error) {
	store := svc.store
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	log, err := logsrepository.NewStore(store).GetAPICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, settingssvc.BadRequest("请求日志不存在")
	}
	view := log.View()
	snapshot, _ := svc.apiLogGenerationSnapshotFor(store, &view)
	if snapshot == nil {
		return nil, settingssvc.BadRequest("原始媒体不存在或不可访问")
	}
	for _, ref := range snapshot.References {
		if ref.ID != referenceID {
			continue
		}
		return svc.apiLogReferenceResource(store, &view, ref)
	}
	return nil, settingssvc.BadRequest("原始媒体不存在或不可访问")
}
