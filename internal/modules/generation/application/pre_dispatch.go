package application

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
)

const (
	fallbackMaxFailoverAttempts = 4
	moderationMaxImagesPerCall  = 8
	moderationThumbMaxSidePx    = 768
	moderationThumbMaxBytes     = 512 * 1024
	moderationRawReadMaxBytes   = 32 << 20
)

// maxFailoverAttempts 返回由 channels 路由策略驱动的无感切线最大尝试次数（含首次尝试，硬顶 1..5）。
func (svc Service) maxFailoverAttempts() int {
	if svc.deps.Channels.MaxFailoverAttempts == nil {
		return fallbackMaxFailoverAttempts
	}
	attempts := svc.deps.Channels.MaxFailoverAttempts()
	if attempts < 1 {
		return fallbackMaxFailoverAttempts
	}
	if attempts > 5 {
		return 5
	}
	return attempts
}

func (svc Service) compiledGenerationPolicy() *generationsvc.CompiledGenerationPolicy {
	return svc.policyHolder.Snapshot()
}

func (svc Service) moderationHTTPClient(timeout time.Duration) *http.Client {
	if svc.deps.Runtime.Pool != nil {
		return svc.deps.Runtime.Pool.OutboundHTTPClient(timeout)
	}
	return nil
}

// NewModerationEvaluator 返回复用生成域唯一权威 EvaluateModeration 实现的独立审核函数，
// 供 bootstrap 在构造 workflows 等前置模块时零循环注入，避免迟绑定或重复审核逻辑。
func NewModerationEvaluator(
	store *gorm.DB,
	policyHolder *generationsvc.GenerationPolicyHolder,
	media MediaDeps,
	pool *outbound.Pool,
	metrics *observability.Metrics,
) func(ctx context.Context, userID string, texts []string, imageURLs []string) error {
	evalSvc := Service{
		store:        store,
		policyHolder: policyHolder,
		metrics:      metrics,
		deps: Deps{
			Media:   media,
			Runtime: RuntimeDeps{Pool: pool},
		},
	}
	return evalSvc.EvaluateModeration
}

// EvaluateModeration 是生成前置内容合规审核的唯一权威公开入口（O(1) 无锁读取策略快照）：
//   - L1 本地敏感词零延迟拦截；
//   - L2 开启远程审核且 CheckImages=true 时，自动将站内 resource:<id> / /api/resources/<id> 图片压缩为轻量缩略 DataURL 送审；
//   - 同时服务异步任务、Agent 同步思考步、音色工坊及通过 bootstrap 注入的 workflows 创意草拟等全部生成入口。
func (svc Service) EvaluateModeration(ctx context.Context, userID string, texts []string, imageURLs []string) error {
	compiled := svc.compiledGenerationPolicy()
	if !compiled.Decrypted.Moderation.Enabled {
		return nil
	}
	policy := compiled.Decrypted.Moderation
	resolvedImages := imageURLs
	if policy.RemoteEnabled && policy.CheckImages && len(imageURLs) > 0 {
		var resolveErr error
		resolvedImages, resolveErr = svc.resolveModerationImages(ctx, userID, imageURLs, policy.FailOpen)
		if resolveErr != nil {
			return resolveErr
		}
	}
	var client *http.Client
	if policy.RemoteEnabled {
		client = svc.moderationHTTPClient(time.Duration(policy.TimeoutSeconds) * time.Second)
	}
	return svc.policyHolder.EvaluateModeration(ctx, client, texts, resolvedImages, svc.metrics)
}

// enforceTaskInputModeration 在异步生成建单开启计费预占事务之前执行事务外内容合规审核。
func (svc Service) enforceTaskInputModeration(ctx context.Context, userID, reqPrompt string, input map[string]any) error {
	compiled := svc.compiledGenerationPolicy()
	if !compiled.Decrypted.Moderation.Enabled {
		return nil
	}
	texts, imageURLs := extractTaskModerationPayloads(reqPrompt, input, compiled.Decrypted.Moderation.CheckImages)
	return svc.EvaluateModeration(ctx, userID, texts, imageURLs)
}

// enforceDirectTextModeration 在 Agent 同步流式文本步开启计费预占事务之前执行内容合规审核。
func (svc Service) enforceDirectTextModeration(ctx context.Context, userID string, req generationdto.DirectTextStepRequest) error {
	compiled := svc.compiledGenerationPolicy()
	if !compiled.Decrypted.Moderation.Enabled {
		return nil
	}
	texts := make([]string, 0, 4)
	imageURLs := make([]string, 0, 2)
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		texts = append(texts, prompt)
	}
	for _, msg := range req.Messages {
		if strings.EqualFold(strings.TrimSpace(msg.Role), "system") {
			continue
		}
		extractMessageContentForModeration(msg.Content, compiled.Decrypted.Moderation.CheckImages, &texts, &imageURLs)
	}
	return svc.EvaluateModeration(ctx, userID, texts, imageURLs)
}

// resolveModerationImages 将站内图片引用（resource:<id> / /api/resources/<id>）读取并收敛为 768px 轻量 JPEG DataURL 送审，
// 防止站内参考图因非公网 URL 而在远程 Moderation 中 100% 漏审。
func (svc Service) resolveModerationImages(ctx context.Context, userID string, rawRefs []string, failOpen bool) ([]string, error) {
	out := make([]string, 0, len(rawRefs))
	seen := make(map[string]bool, len(rawRefs))
	for _, raw := range rawRefs {
		if len(out) >= moderationMaxImagesPerCall {
			break
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "data:image/") {
			out = append(out, trimmed)
			continue
		}
		resID := moderationResourceIDFromRef(trimmed)
		if resID == "" {
			continue
		}
		if strings.TrimSpace(userID) == "" || svc.deps.Media.LoadGenerationMedia == nil || svc.deps.Media.OpenGenerationMedia == nil {
			continue
		}
		dataURL, ok, err := svc.loadModerationThumbnailDataURL(ctx, userID, resID)
		if err != nil {
			slog.Warn("load moderation thumbnail failed", "resourceId", resID, "failOpen", failOpen, "err", err)
			if !failOpen {
				svc.metrics.IncGenerationModeration("remote", "image_load_fail_closed")
				return nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "内容安全审核读取参考图片失败，请稍后重试")
			}
			continue
		}
		if ok && dataURL != "" {
			out = append(out, dataURL)
		}
	}
	return out, nil
}

func (svc Service) loadModerationThumbnailDataURL(ctx context.Context, userID, resourceID string) (string, bool, error) {
	obj, err := svc.deps.Media.LoadGenerationMedia(userID, resourceID)
	if err != nil {
		// 非图片或不存在/越权资源留给后续建单准入直接拦截，不阻塞文本审核。
		return "", false, nil
	}
	if !obj.Ready {
		return "", false, nil
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(obj.MimeType)), "image/") {
		return "", false, nil
	}
	stream, err := svc.deps.Media.OpenGenerationMedia(ctx, obj)
	if err != nil {
		return "", false, err
	}
	defer stream.Close()

	readLimit := int64(moderationRawReadMaxBytes)
	if svc.deps.Media.MediaByteLimit != nil && svc.store != nil {
		if configured, limitErr := svc.deps.Media.MediaByteLimit(svc.store); limitErr == nil && configured > 0 && configured < readLimit {
			readLimit = configured
		}
	}
	raw, err := io.ReadAll(io.LimitReader(stream, readLimit+1))
	if err != nil {
		return "", false, err
	}
	if len(raw) == 0 || int64(len(raw)) > readLimit {
		return "", false, nil
	}
	mimeType := generationsvc.NormalizedMediaMimeType(obj.MimeType, raw)
	if !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return "", false, nil
	}
	thumbPolicy := generationdto.GenerationImageCompressPolicy{
		Enabled:       true,
		MinTriggerKB:  1,
		MaxLongSidePx: moderationThumbMaxSidePx,
		JPEGQuality:   75,
	}
	res := svc.policyHolder.CompressReferenceImageWithPolicy(ctx, raw, mimeType, thumbPolicy, moderationThumbMaxBytes)
	data := res.Data
	outMime := res.MimeType
	if len(data) == 0 {
		data = raw
		outMime = mimeType
	}
	return generationsvc.MediaDataURL(outMime, data), true, nil
}

// compressHydratedReferenceImage 在发往上游水合阶段对超阈值、超模型上限或含 EXIF 旋转的参考图做纯内存收敛（共享实例级 4 槽解码信号量）。
func (svc Service) compressHydratedReferenceImage(ctx context.Context, raw []byte, mimeType string, modelMaxBytes int64) generationsvc.CompressedImageResult {
	return svc.policyHolder.CompressReferenceImage(ctx, raw, mimeType, modelMaxBytes)
}

func (svc Service) imageCompressEnabled() bool {
	return svc.compiledGenerationPolicy().Decrypted.ImageCompress.Enabled
}

func (svc Service) imageCompressTriggerBytes() int64 {
	kb := svc.compiledGenerationPolicy().Decrypted.ImageCompress.MinTriggerKB
	if kb <= 0 {
		return 1024 * 1024
	}
	return int64(kb) * 1024
}

func (svc Service) recordLogicalRouteSuccess(ctx context.Context, logicalModelID, affinityKey, routeID string, switched bool) {
	if svc.deps.Channels.RecordRouteSuccess == nil {
		return
	}
	logicalModelID = strings.TrimSpace(logicalModelID)
	affinityKey = strings.TrimSpace(affinityKey)
	routeID = strings.TrimSpace(routeID)
	if logicalModelID == "" || affinityKey == "" || routeID == "" {
		return
	}
	svc.deps.Channels.RecordRouteSuccess(ctx, logicalModelID, affinityKey, routeID, switched)
}

func extractTaskModerationPayloads(reqPrompt string, input map[string]any, checkImages bool) ([]string, []string) {
	texts := make([]string, 0, 6)
	imageURLs := make([]string, 0, 4)
	seenText := map[string]bool{}
	addText := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seenText[trimmed] {
			return
		}
		seenText[trimmed] = true
		texts = append(texts, trimmed)
	}
	addText(reqPrompt)
	if input == nil {
		return texts, imageURLs
	}
	if prompt, ok := input["prompt"].(string); ok {
		addText(prompt)
	}
	if sysPrompt, ok := input["systemPrompt"].(string); ok {
		addText(sysPrompt)
	}
	if cfg, ok := input["config"].(map[string]any); ok {
		for _, field := range []string{"videoNegativePrompt", "negativePrompt"} {
			if neg, ok := cfg[field].(string); ok {
				addText(neg)
			}
		}
	}
	if fieldValues, ok := input["fieldValues"].(map[string]any); ok {
		extractWorkflowFieldValuesForModeration(fieldValues, checkImages, addText, &imageURLs)
	}
	if messages, ok := input["messages"].([]any); ok {
		for _, rawMsg := range messages {
			msg, ok := rawMsg.(map[string]any)
			if !ok {
				continue
			}
			if role, _ := msg["role"].(string); strings.EqualFold(strings.TrimSpace(role), "system") {
				continue
			}
			extractMessageContentForModeration(msg["content"], checkImages, &texts, &imageURLs)
		}
	}
	if checkImages {
		if refs, ok := input["referenceImages"].([]any); ok {
			for _, rawRef := range refs {
				switch typed := rawRef.(type) {
				case map[string]any:
					if u := moderationImageRefFromMap(typed); u != "" {
						imageURLs = append(imageURLs, u)
					}
				case string:
					if u := moderationImageRefFromString(typed); u != "" {
						imageURLs = append(imageURLs, u)
					}
				}
			}
		}
	}
	return texts, imageURLs
}

func extractWorkflowFieldValuesForModeration(values map[string]any, checkImages bool, addText func(string), imageURLs *[]string) {
	var visit func(v any)
	visit = func(v any) {
		switch typed := v.(type) {
		case string:
			trimmed := strings.TrimSpace(typed)
			if trimmed == "" {
				return
			}
			if ref := moderationImageRefFromString(trimmed); ref != "" {
				if checkImages {
					*imageURLs = append(*imageURLs, ref)
				}
				return
			}
			addText(trimmed)
		case []any:
			for _, item := range typed {
				visit(item)
			}
		case []string:
			for _, item := range typed {
				visit(item)
			}
		case map[string]any:
			if checkImages {
				if ref := moderationImageRefFromMap(typed); ref != "" {
					*imageURLs = append(*imageURLs, ref)
					return
				}
			}
			for _, nested := range typed {
				visit(nested)
			}
		}
	}
	for _, val := range values {
		visit(val)
	}
}

func extractMessageContentForModeration(content any, checkImages bool, texts, imageURLs *[]string) {
	switch typed := content.(type) {
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" {
			*texts = append(*texts, trimmed)
		}
	case []any:
		for _, rawPart := range typed {
			part, ok := rawPart.(map[string]any)
			if !ok {
				continue
			}
			if text, ok := part["text"].(string); ok && strings.TrimSpace(text) != "" {
				*texts = append(*texts, strings.TrimSpace(text))
			}
			if checkImages {
				for _, key := range []string{"image_url", "input_image"} {
					if imgObj, ok := part[key].(map[string]any); ok {
						if u := moderationImageRefFromMap(imgObj); u != "" {
							*imageURLs = append(*imageURLs, u)
						}
					} else if rawStr, ok := part[key].(string); ok {
						if u := moderationImageRefFromString(rawStr); u != "" {
							*imageURLs = append(*imageURLs, u)
						}
					}
				}
			}
		}
	case []map[string]any:
		for _, part := range typed {
			if text, ok := part["text"].(string); ok && strings.TrimSpace(text) != "" {
				*texts = append(*texts, strings.TrimSpace(text))
			}
			if checkImages {
				for _, key := range []string{"image_url", "input_image"} {
					if imgObj, ok := part[key].(map[string]any); ok {
						if u := moderationImageRefFromMap(imgObj); u != "" {
							*imageURLs = append(*imageURLs, u)
						}
					} else if rawStr, ok := part[key].(string); ok {
						if u := moderationImageRefFromString(rawStr); u != "" {
							*imageURLs = append(*imageURLs, u)
						}
					}
				}
			}
		}
	}
}

func moderationImageRefFromMap(obj map[string]any) string {
	for _, field := range []string{"storageKey", "resourceId", "url", "dataUrl"} {
		if raw, ok := obj[field].(string); ok {
			if field == "resourceId" {
				trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "resource:"))
				if trimmed != "" {
					return "resource:" + trimmed
				}
				continue
			}
			if ref := moderationImageRefFromString(raw); ref != "" {
				return ref
			}
		}
	}
	return ""
}

func moderationImageRefFromString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "data:image/") {
		return trimmed
	}
	if resID := moderationResourceIDFromRef(trimmed); resID != "" {
		return "resource:" + resID
	}
	return ""
}

// moderationResourceIDFromRef 解析站内资源引用：支持 resource:<id>、/api/resources/<id> 与 /api/resources/<id>/file。
func moderationResourceIDFromRef(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if id, ok := generationsvc.GenerationMediaResourceID(trimmed); ok {
		return id
	}
	if id := resourceIDFromResourceFileURL(trimmed); id != "" {
		return id
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	const prefix = "/api/resources/"
	if strings.HasPrefix(trimmed, prefix) {
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		if rest != "" && !strings.Contains(rest, "/") {
			return rest
		}
	}
	return ""
}
