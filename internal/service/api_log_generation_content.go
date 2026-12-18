package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	maxGenerationSnapshotBytes = 256 << 10
	maxGenerationReferences    = 100
)

type apiLogGenerationSnapshot struct {
	Version    int                         `json:"version"`
	Prompt     string                      `json:"prompt"`
	References []apiLogGenerationReference `json:"references"`
	Incomplete bool                        `json:"incomplete,omitempty"`
}

type apiLogGenerationReference struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Name       string `json:"name"`
	ResourceID string `json:"resourceId,omitempty"`
	Role       string `json:"role,omitempty"`
	SlotKey    string `json:"slotKey,omitempty"`
}

var (
	generationLinkPattern    = regexp.MustCompile(`(?i)(?:https?://|data:|asset://)[^\s<>"'` + "`" + `]+`)
	generationSecretPattern  = regexp.MustCompile(`(?i)(?:authorization|cookie|set-cookie|x-api-key|x-goog-api-key|api[_-]?key|secret[_-]?key|access[_-]?token|pass[w]ord|token|signature)\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;}]+)`)
	generationBearerPattern  = regexp.MustCompile(`(?i)\bBearer\s+[^\s,;"'}]+`)
	generationMentionPattern = regexp.MustCompile(`@(图片|参考图|视频|音频)([1-9][0-9]*)`)
)

func safeGenerationText(value string, limit int, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" && secret != "system" {
			value = strings.ReplaceAll(value, secret, "[REDACTED]")
		}
	}
	value = generationLinkPattern.ReplaceAllString(value, "[媒体地址已隐藏]")
	value = generationSecretPattern.ReplaceAllString(value, "[REDACTED]")
	value = generationBearerPattern.ReplaceAllString(value, "[REDACTED]")
	value = truncateRunes(strings.ToValidUTF8(value, "\uFFFD"), limit)
	return value
}

func generationReferenceID(seed, kind string, index int) string {
	sum := sha256.Sum256([]byte(seed + "\n" + kind + "\n" + strconv.Itoa(index)))
	return hex.EncodeToString(sum[:16])
}

// captureAPILogGeneration 在写入 create 日志时从请求体提取提示词/参考素材快照（不写复杂逻辑，只做基本解析）。
func captureAPILogGeneration(log *model.ApiCallLog) {
	if log == nil || log.RequestKind != model.ApiCallRequestKindCreate || strings.TrimSpace(log.GenerationContentJSON) != "" {
		return
	}
	if log.Capability != "video" && log.Capability != "image" && log.Capability != "audio" {
		return
	}
	input, ok := generationInputFromRequestBody(log.RequestBody)
	if !ok {
		return
	}
	snapshot := buildGenerationSnapshot(log.ID, input)
	snapshot.Incomplete = true
	log.GenerationContentJSON = encodeGenerationSnapshot(snapshot)
}

type generationSnapshotInput struct {
	Prompt          string
	ReferenceImages []string
	ReferenceVideos []string
	ReferenceAudios []string
}

func generationInputFromRequestBody(body string) (generationSnapshotInput, bool) {
	input := generationSnapshotInput{}
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 1<<20 || !strings.HasPrefix(body, "{") {
		return input, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &raw) != nil {
		return input, false
	}
	_ = json.Unmarshal(raw["prompt"], &input.Prompt)
	var content []map[string]any
	_ = json.Unmarshal(raw["content"], &content)
	for _, part := range content {
		partType, _ := part["type"].(string)
		switch partType {
		case "text":
			if text, _ := part["text"].(string); text != "" {
				if input.Prompt == "" {
					input.Prompt = text
				} else {
					input.Prompt += "\n" + text
				}
			}
		case "image_url":
			input.ReferenceImages = append(input.ReferenceImages, contentMediaURL(part["image_url"]))
		case "video_url":
			input.ReferenceVideos = append(input.ReferenceVideos, contentMediaURL(part["video_url"]))
		case "audio_url":
			input.ReferenceAudios = append(input.ReferenceAudios, contentMediaURL(part["audio_url"]))
		case "image", "input_image":
			input.ReferenceImages = append(input.ReferenceImages, contentMediaURL(part["image_url"]))
		}
	}
	if images, ok := raw["images"]; ok {
		input.ReferenceImages = append(input.ReferenceImages, jsonStringList(images)...)
	}
	if videos, ok := raw["videos"]; ok {
		input.ReferenceVideos = append(input.ReferenceVideos, jsonStringList(videos)...)
	}
	if audios, ok := raw["audios"]; ok {
		input.ReferenceAudios = append(input.ReferenceAudios, jsonStringList(audios)...)
	}
	if input.Prompt == "" {
		if inputRaw, ok := raw["input"]; ok {
			var nested struct {
				Prompt string `json:"prompt"`
			}
			if json.Unmarshal(inputRaw, &nested) == nil {
				input.Prompt = nested.Prompt
			}
		}
	}
	if input.Prompt == "" {
		if messages, ok := raw["messages"]; ok {
			var msgs []struct {
				Content any `json:"content"`
			}
			if json.Unmarshal(messages, &msgs) == nil {
				for _, msg := range msgs {
					switch typed := msg.Content.(type) {
					case string:
						if input.Prompt == "" {
							input.Prompt = typed
						}
					case []any:
						for _, part := range typed {
							item, _ := part.(map[string]any)
							if text, _ := item["text"].(string); text != "" {
								if input.Prompt == "" {
									input.Prompt = text
								} else {
									input.Prompt += "\n" + text
								}
							}
						}
					}
				}
			}
		}
	}
	return input, input.Prompt != "" || len(input.ReferenceImages)+len(input.ReferenceVideos)+len(input.ReferenceAudios) > 0
}

func contentMediaURL(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{"url", "storageKey", "resourceId", "id"} {
			if text, _ := typed[key].(string); strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func jsonStringList(raw json.RawMessage) []string {
	var values []any
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if ref := contentMediaURL(value); ref != "" {
			out = append(out, ref)
		}
	}
	return out
}

func buildGenerationSnapshot(seed string, input generationSnapshotInput) apiLogGenerationSnapshot {
	snapshot := apiLogGenerationSnapshot{Version: 1, Prompt: safeGenerationText(input.Prompt, 64<<10), References: []apiLogGenerationReference{}}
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
			if len(snapshot.References) >= maxGenerationReferences {
				snapshot.Incomplete = true
				break
			}
			label := group.label + strconv.Itoa(i+1)
			item := apiLogGenerationReference{ID: generationReferenceID(seed, group.kind, i+1), Kind: group.kind, Label: label, Name: label}
			item.ResourceID = resourceIDFromReference(ref)
			snapshot.References = append(snapshot.References, item)
		}
	}
	addMissingGenerationMentions(&snapshot, seed)
	return snapshot
}

func resourceIDFromReference(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if id := ParseResourceID(ref); id != "" {
		return id
	}
	return validResourceID(ref)
}

func addMissingGenerationMentions(snapshot *apiLogGenerationSnapshot, seed string) {
	labels := map[string]bool{}
	for _, ref := range snapshot.References {
		labels[ref.Label] = true
	}
	for _, match := range generationMentionPattern.FindAllStringSubmatch(snapshot.Prompt, -1) {
		prefix := match[1]
		if prefix == "参考图" {
			prefix = "图片"
		}
		label := prefix + match[2]
		if labels[label] {
			continue
		}
		if len(snapshot.References) >= maxGenerationReferences {
			snapshot.Incomplete = true
			break
		}
		index, err := strconv.Atoi(match[2])
		if err != nil {
			snapshot.Incomplete = true
			continue
		}
		kind := map[string]string{"图片": "image", "视频": "video", "音频": "audio"}[prefix]
		snapshot.References = append(snapshot.References, apiLogGenerationReference{ID: generationReferenceID(seed, kind, index), Kind: kind, Label: label, Name: label})
		labels[label] = true
		snapshot.Incomplete = true
	}
}

func encodeGenerationSnapshot(snapshot apiLogGenerationSnapshot) string {
	for {
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			return ""
		}
		if len(encoded) <= maxGenerationSnapshotBytes {
			return string(encoded)
		}
		snapshot.Incomplete = true
		prompt := []rune(snapshot.Prompt)
		if len(prompt) == 0 {
			return ""
		}
		snapshot.Prompt = string(prompt[:len(prompt)/2])
	}
}

func apiLogGenerationSnapshotFor(log *model.ApiCallLog) (*apiLogGenerationSnapshot, string) {
	if log == nil || log.RequestKind != model.ApiCallRequestKindCreate {
		return nil, ""
	}
	if log.GenerationContentJSON != "" && len(log.GenerationContentJSON) <= maxGenerationSnapshotBytes {
		var snapshot apiLogGenerationSnapshot
		if json.Unmarshal([]byte(log.GenerationContentJSON), &snapshot) == nil && snapshot.Version == 1 && len(snapshot.References) <= maxGenerationReferences {
			return &snapshot, "snapshot"
		}
	}
	if log.TaskID != "" {
		if task, err := repository.GetTask(log.TaskID); err == nil && task != nil && task.UserID == log.UserID {
			input, ok := generationInputFromTask(task)
			if ok {
				snapshot := buildGenerationSnapshot(log.ID, input)
				snapshot.Incomplete = true
				return &snapshot, "task"
			}
		}
	}
	input, ok := generationInputFromRequestBody(log.RequestBody)
	if !ok {
		return nil, ""
	}
	snapshot := buildGenerationSnapshot(log.ID, input)
	snapshot.Incomplete = true
	return &snapshot, "request"
}

func generationInputFromTask(task *model.Task) (generationSnapshotInput, bool) {
	if task == nil {
		return generationSnapshotInput{}, false
	}
	payload := parseTaskInputMap(task.InputJSON)
	input := generationSnapshotInput{Prompt: strings.TrimSpace(task.Prompt)}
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

func decorateAPILogGeneration(log *model.ApiCallLog) {
	if log == nil {
		return
	}
	snapshot, source := apiLogGenerationSnapshotFor(log)
	if snapshot == nil {
		return
	}
	content := &model.APICallGenerationContent{Prompt: safeGenerationText(snapshot.Prompt, 64<<10), Source: source, Incomplete: snapshot.Incomplete, References: []model.APICallGenerationReference{}}
	taskOwnershipInvalid := false
	if log.TaskID != "" {
		if task, err := repository.GetTask(log.TaskID); err == nil && task != nil && task.UserID != log.UserID {
			taskOwnershipInvalid = true
		}
	}
	resourceIDs := make([]string, 0, len(snapshot.References))
	for _, ref := range snapshot.References {
		if ref.ResourceID != "" {
			resourceIDs = append(resourceIDs, ref.ResourceID)
		}
	}
	resourcesByID := map[string]model.Resource{}
	if !taskOwnershipInvalid && len(resourceIDs) > 0 {
		if resources, err := repository.ResourcesByIDs(resourceIDs); err == nil {
			for _, resource := range resources {
				resourcesByID[resource.ID] = resource
			}
		}
	}
	for _, ref := range snapshot.References {
		item := model.APICallGenerationReference{ID: ref.ID, Kind: ref.Kind, Label: safeGenerationText(ref.Label, 80), Name: safeGenerationText(ref.Name, 256), Role: ref.Role}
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

func resourceAvailableForReference(log *model.ApiCallLog, resourceID, kind string, taskOwnershipInvalid bool, resourcesByID map[string]model.Resource) bool {
	if log == nil || resourceID == "" || log.UserID == "" || taskOwnershipInvalid {
		return false
	}
	if kind != "image" && kind != "video" && kind != "audio" {
		return false
	}
	resource, ok := resourcesByID[resourceID]
	if !ok || resource.UserID != log.UserID || resource.Status != model.ResourceStatusReady || !strings.HasPrefix(strings.ToLower(resource.MimeType), kind+"/") {
		return false
	}
	return true
}

func apiLogReferenceResource(log *model.ApiCallLog, ref apiLogGenerationReference) (*model.Resource, error) {
	if log == nil || ref.ResourceID == "" || log.UserID == "" {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	if log.TaskID != "" {
		if task, err := repository.GetTask(log.TaskID); err == nil && task != nil && task.UserID != log.UserID {
			return nil, errors.New("原始媒体不存在或不可访问")
		}
	}
	resource, err := repository.GetResourceForUser(log.UserID, ref.ResourceID)
	if err != nil || resource.Status != model.ResourceStatusReady || (ref.Kind != "image" && ref.Kind != "video" && ref.Kind != "audio") || !strings.HasPrefix(strings.ToLower(resource.MimeType), ref.Kind+"/") {
		return nil, errors.New("原始媒体不存在或不可访问")
	}
	return &resource, nil
}

// PrepareAdminAPICallLogReferenceDelivery 返回原始素材资源（handler 负责流式输出）。
func PrepareAdminAPICallLogReferenceDelivery(actor model.AuthUser, logID, referenceID string) (*model.Resource, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	log, err := repository.GetAPICallLog(strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if log == nil {
		return nil, BadAuthRequest("请求日志不存在")
	}
	snapshot, _ := apiLogGenerationSnapshotFor(log)
	if snapshot == nil {
		return nil, BadAuthRequest("原始媒体不存在或不可访问")
	}
	for _, ref := range snapshot.References {
		if ref.ID != referenceID {
			continue
		}
		return apiLogReferenceResource(log, ref)
	}
	return nil, BadAuthRequest("原始媒体不存在或不可访问")
}
