package application

import (
	"strconv"
	"strings"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/platform/kernel"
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
	return kernel.TruncateRunes(strings.ToValidUTF8(value, "\uFFFD"), limit)
}

// captureAPILogGenerationFromBody 使用截断前的原始请求体构建写入期生成快照；请求体被截断时标记 Incomplete。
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
