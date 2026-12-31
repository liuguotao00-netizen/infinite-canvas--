package service

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
	"mfncanvas/internal/shared/protocol"
)

// AssignVideoDraft 按协议声明写入草稿预览分辨率和成片分辨率。
// 预览档必须落在模型分辨率列表里，成片档必须是另一档已声明分辨率。
func AssignVideoDraft(video *VideoCapabilityConfig, draft protocol.VideoDraftCapability, declared bool) {
	if video == nil {
		return
	}
	video.Draft = nil
	if !declared {
		return
	}
	resolution := matchVideoResolution(video, draft.Resolution)
	finals := make([]string, 0, len(draft.FinalResolutions))
	for _, item := range draft.FinalResolutions {
		allowed := matchVideoResolution(video, item)
		if allowed == "" || allowed == resolution || containsCapabilityString(finals, allowed) {
			continue
		}
		finals = append(finals, allowed)
	}
	if resolution == "" || len(finals) == 0 {
		return
	}
	video.Draft = &VideoDraftCapability{
		Resolution:       resolution,
		FinalResolutions: finals,
		ReferenceOnly:    draft.ReferenceOnly,
	}
}

// isVideoResolutionToken 报告规范化后的字符串是否为标准视频分辨率标记（<digits>p 或 <digits>k）。
func isVideoResolutionToken(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasSuffix(lower, "p") || strings.HasSuffix(lower, "k") {
		bare := lower[:len(lower)-1]
		if numeric, err := strconv.Atoi(bare); err == nil && numeric > 0 && strconv.Itoa(numeric) == bare {
			return true
		}
	}
	return false
}

// MatchVideoResolution 只把纯数字和 p 后缀当成同一分辨率，大小写不敏感匹配模型声明的原写法。
// 2K 与 1440p、4K 与 2160p 严禁互换，low/medium/high 旧别名不再识别。
func MatchVideoResolution(video *VideoCapabilityConfig, value string) string {
	if video == nil || len(video.Resolutions) == 0 {
		return ""
	}
	canonical := billingrules.CanonicalVideoResolution(value)
	if canonical == "" {
		return ""
	}
	for _, supported := range video.Resolutions {
		trimmed := strings.TrimSpace(supported)
		if trimmed == "" {
			continue
		}
		if strings.EqualFold(billingrules.CanonicalVideoResolution(trimmed), canonical) {
			return trimmed
		}
	}
	return ""
}

func matchVideoResolution(video *VideoCapabilityConfig, value string) string {
	return MatchVideoResolution(video, value)
}

// ValidateAudioModeAdmission 是音频模式准入的唯一权威实现：
//   - tts 模式严禁携带参考音频；
//   - unified_edit 模式必须携带至少一段参考音频。
func ValidateAudioModeAdmission(audioMode string, referenceAudioCount int) error {
	mode := strings.ToLower(strings.TrimSpace(audioMode))
	switch mode {
	case "":
		return nil
	case "tts":
		if referenceAudioCount > 0 {
			return kernel.BadRequest("TTS 模式（tts）不支持携带参考音频，如需参考音频请使用 unified_edit 模式")
		}
		return nil
	case "unified_edit":
		if referenceAudioCount == 0 {
			return kernel.BadRequest("音频编辑模式（unified_edit）必须携带参考音频")
		}
		return nil
	default:
		return kernel.BadRequest(fmt.Sprintf("音频模式 %q 无效，仅支持 tts 或 unified_edit", audioMode))
	}
}

// ValidateAudioTask 委托唯一音频模式准入规则。
func ValidateAudioTask(input *Input) error {
	if input == nil {
		return kernel.BadRequest("任务输入不能为空")
	}
	return ValidateAudioModeAdmission(input.Config.AudioMode, len(input.ReferenceAudios))
}

// MaxCompressibleImageSourceBytes 是开启服务端参考图自动压缩时，准入阶段允许放行待压缩的可压缩图片最大源字节（32 MiB）。
// 派发前经水合压缩后仍会严格校验是否满足模型 MaxImageBytes 上限。
const MaxCompressibleImageSourceBytes int64 = 32 << 20

// CapabilityValidationOptions 控制任务能力校验的可选运行策略。
type CapabilityValidationOptions struct {
	ImageCompressEnabled bool
}

func isCompressibleImageMIME(mimeType string) bool {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg", "image/png", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

// imageReferenceWithinSizeLimit 校验参考图体积是否在准入上限内：
// 开启自动压缩且为可压缩格式（JPEG/PNG/WebP/GIF）时，放宽至 max(modelMaxBytes, 32 MiB) 待派发阶段压缩；
// 否则严格按模型 MaxImageBytes 拦截。
func imageReferenceWithinSizeLimit(media Media, modelMaxBytes int64, compressEnabled bool) bool {
	if modelMaxBytes <= 0 || media.Bytes <= modelMaxBytes {
		return true
	}
	if compressEnabled {
		mime := strings.TrimSpace(media.MimeType)
		if mime == "" {
			mime = strings.TrimSpace(media.Type)
		}
		// 仅对明确可压缩的常见位图格式或未声明 MIME 的站内图片放宽至 32 MiB 源图准入上限；
		// 非可压缩格式（如 image/svg+xml、image/tiff）仍严格拦截。
		if mime == "" || isCompressibleImageMIME(mime) {
			effectiveLimit := MaxCompressibleImageSourceBytes
			if modelMaxBytes > effectiveLimit {
				effectiveLimit = modelMaxBytes
			}
			return media.Bytes <= effectiveLimit
		}
	}
	return false
}

// ValidateTaskAgainstCapability 按已挂上的能力合同拒绝不合规的生成请求。
func ValidateTaskAgainstCapability(input *Input) error {
	return ValidateTaskAgainstCapabilityWithOptions(input, CapabilityValidationOptions{})
}

// ValidateTaskAgainstCapabilityWithOptions 按能力合同与压缩开关执行准入校验。
func ValidateTaskAgainstCapabilityWithOptions(input *Input, opts CapabilityValidationOptions) error {
	if input == nil {
		return nil
	}
	if strings.ToLower(strings.TrimSpace(input.Mode)) == "audio" {
		return ValidateAudioTask(input)
	}
	if input.Config.CapabilityConfig == nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(input.Mode)) {
	case "text":
		return validateTextTask(input, opts.ImageCompressEnabled)
	case "image":
		if input.Config.CapabilityConfig.Image == nil {
			return fmt.Errorf("当前图片模型能力参数无效")
		}
		return validateImageTaskWithCompress(input.Config.CapabilityConfig.Image, *input, opts.ImageCompressEnabled)
	case "video":
		var video *VideoCapabilityConfig
		if input.Config.CapabilityConfig != nil {
			video = input.Config.CapabilityConfig.Video
		}
		return ValidateVideoTaskWithOptions(video, input, opts)
	default:
		return nil
	}
}

func textMessageMediaCount(messages []TextMessage, kind string) int {
	count := 0
	for _, message := range messages {
		var parts []any
		switch typed := message.Content.(type) {
		case []any:
			parts = typed
		case []map[string]any:
			parts = make([]any, len(typed))
			for index := range typed {
				parts[index] = typed[index]
			}
		default:
			continue
		}
		for _, raw := range parts {
			part, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			partType := strings.TrimSpace(fmt.Sprint(part["type"]))
			if kind == "image" && (partType == "image_url" || partType == "input_image") {
				count++
			}
			if kind == "video" && (partType == "video_url" || partType == "input_video") {
				count++
			}
		}
	}
	return count
}

func validateTextTask(input *Input, compressEnabled bool) error {
	text := input.Config.CapabilityConfig.Text
	if text == nil {
		return fmt.Errorf("当前文字模型能力参数无效")
	}
	if err := ValidateThinkingLevelRequest(input.TextOptions.ThinkingLevel); err != nil {
		return err
	}
	// 单框无 Messages 的普通文本生成沿用 PromptMaxChars 字符上限；
	// 携带完整 Messages 的多轮对话、Agent 思考步与 Compaction 上下文压缩统一由模型 Token 上下文窗口治理，
	// 避免将合并多轮历史的压缩摘要误当作单条短提示词截断（引发连续压缩失败与上下文溢出）。
	if len(input.Messages) == 0 {
		if limit := text.References.PromptMaxChars; limit > 0 && utf8.RuneCountInString(input.Prompt) > limit {
			return fmt.Errorf("提示词超过当前文字模型 %d 字符上限", limit)
		}
	}
	imageCount := len(input.ReferenceImages) + textMessageMediaCount(input.Messages, "image")
	videoCount := len(input.ReferenceVideos) + textMessageMediaCount(input.Messages, "video")
	if imageCount > 0 && text.References.MaxImages <= 0 {
		return fmt.Errorf("当前文字模型不支持图片输入")
	}
	if imageCount > text.References.MaxImages {
		return fmt.Errorf("当前文字模型最多发送 %d 张图片", text.References.MaxImages)
	}
	for _, media := range input.ReferenceImages {
		if !imageReferenceWithinSizeLimit(media, text.References.MaxImageBytes, compressEnabled) {
			return fmt.Errorf("参考图片文件超过当前文字模型大小限制")
		}
	}
	if videoCount > 0 && text.References.MaxVideos <= 0 {
		return fmt.Errorf("当前文字模型未开启视频识别")
	}
	if videoCount > text.References.MaxVideos {
		return fmt.Errorf("当前文字模型最多识别 %d 个参考视频", text.References.MaxVideos)
	}
	for _, media := range input.ReferenceVideos {
		if text.References.MaxVideoBytes > 0 && media.Bytes > text.References.MaxVideoBytes {
			return fmt.Errorf("参考视频文件超过当前文字模型大小限制")
		}
	}
	return nil
}

func validateImageParameterValues(image *ImageCapabilityConfig, values map[string]any) error {
	if image == nil || image.Parameters == nil || len(values) == 0 {
		return nil
	}
	byName := map[string]ImageProtocolParameter{}
	for _, parameter := range image.Parameters {
		byName[parameter.Name] = parameter
	}
	for name, value := range values {
		parameter, ok := byName[name]
		if !ok || (parameter.Enabled != nil && !*parameter.Enabled) {
			return fmt.Errorf("图片参数 %s 不受当前模型支持", name)
		}
		wire := protocol.ImageParameter{
			Name: parameter.Name, Type: parameter.Type, Values: parameter.Values,
			Min: parameter.Min, Max: parameter.Max, Step: parameter.Step, MaxLength: parameter.MaxLength,
		}
		if wire.Type == "" {
			wire.Type = "string"
		}
		if !wire.Accepts(value) {
			return fmt.Errorf("图片参数 %s 的取值不受当前模型支持", name)
		}
	}
	return nil
}

// ValidateVideoProviderOptions 封堵客户端经 metadata.providerOptions 注入 draft / draft_task_id 的旁路双轨，
// 确保样片创建与升成片严格由宿主平铺字段与 request.VideoDraft 单源控制。
func ValidateVideoProviderOptions(metadata map[string]any) error {
	if metadata == nil {
		return nil
	}
	rawProviderOptions, ok := metadata["providerOptions"]
	if !ok || rawProviderOptions == nil {
		return nil
	}
	checkMap := func(options map[string]any) error {
		for key := range options {
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "draft", "draft_task_id":
				return kernel.BadRequest("视频样片参数必须通过标准样片入口提交，禁止在 providerOptions 中指定 draft 或 draft_task_id")
			}
		}
		return nil
	}
	switch typed := rawProviderOptions.(type) {
	case map[string]any:
		for _, raw := range typed {
			if options, ok := raw.(map[string]any); ok {
				if err := checkMap(options); err != nil {
					return err
				}
			}
		}
	case map[string]map[string]any:
		for _, options := range typed {
			if err := checkMap(options); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateVideoTask 按视频能力合同拒绝不合规请求。不改时长，也不把未声明的分辨率就近改写。
func ValidateVideoTask(profile *VideoCapabilityConfig, input *Input) error {
	return ValidateVideoTaskWithOptions(profile, input, CapabilityValidationOptions{})
}

// ValidateVideoTaskWithOptions 按视频能力合同与图片压缩策略校验视频任务输入。
func ValidateVideoTaskWithOptions(profile *VideoCapabilityConfig, input *Input, opts CapabilityValidationOptions) error {
	if profile == nil {
		return fmt.Errorf("当前视频模型能力参数无效")
	}
	if input == nil {
		return fmt.Errorf("任务输入不能为空")
	}
	if err := ValidateVideoProviderOptions(input.Metadata); err != nil {
		return err
	}
	draft, err := ParseVideoDraftMetadata(input.Metadata)
	if err != nil {
		return err
	}
	if draft != nil {
		return validateVideoDraftTask(profile, input, draft, opts.ImageCompressEnabled)
	}
	return validateRegularVideoTask(profile, input, opts.ImageCompressEnabled)
}

func validateRegularVideoTask(video *VideoCapabilityConfig, input *Input, compressEnabled bool) error {
	if limit := video.References.PromptMaxChars; limit > 0 && utf8.RuneCountInString(input.Prompt) > limit {
		return fmt.Errorf("提示词超过当前视频模型 %d 字符上限", limit)
	}
	operation := videoOperation(input, video)
	maxImages := video.References.MaxImages
	// 模式限额只在显式声明正数时收紧模型上限，取模式与模型上限的交集；未声明不视为 0。
	if limit, ok := video.ModeLimits[operation]; ok && limit.MaxImages > 0 && limit.MaxImages < maxImages {
		maxImages = limit.MaxImages
	}
	if len(input.ReferenceImages) > maxImages {
		if _, hasModeLimit := video.ModeLimits[operation]; hasModeLimit {
			return fmt.Errorf("当前视频模型在 %s 模式最多发送 %d 张图片，当前有 %d 张", operation, maxImages, len(input.ReferenceImages))
		}
		return fmt.Errorf("当前视频模型最多发送 %d 张图片，当前有 %d 张", maxImages, len(input.ReferenceImages))
	}
	if len(input.ReferenceVideos) > video.References.MaxVideos {
		return fmt.Errorf("参考视频最多支持 %d 段", video.References.MaxVideos)
	}
	if len(input.ReferenceAudios) > video.References.MaxAudios {
		return fmt.Errorf("参考音频最多支持 %d 段", video.References.MaxAudios)
	}
	if video.References.DisallowsAudioWithoutVisual && len(input.ReferenceAudios) > 0 && len(input.ReferenceImages) == 0 && len(input.ReferenceVideos) == 0 {
		return fmt.Errorf("当前视频模型不支持纯音频或文本+音频参考，请同时添加参考图片或参考视频")
	}
	if len(input.ReferenceImages) < video.References.MinImages {
		return fmt.Errorf("当前视频模型至少需要 %d 张参考图", video.References.MinImages)
	}
	for _, media := range input.ReferenceImages {
		if !imageReferenceWithinSizeLimit(media, video.References.MaxImageBytes, compressEnabled) {
			return fmt.Errorf("参考图片文件超过当前模型大小限制")
		}
	}
	if err := checkReferenceDuration(input.ReferenceVideos, video.References.MaxVideoBytes, video.References.MaxTotalVideoDuration, "视频"); err != nil {
		return err
	}
	if err := checkReferenceDuration(input.ReferenceAudios, video.References.MaxAudioBytes, video.References.MaxTotalAudioDuration, "音频"); err != nil {
		return err
	}
	if VideoDurationSupported(video) {
		seconds, err := strconv.Atoi(strings.TrimSpace(input.Config.VideoSeconds))
		if err != nil {
			return fmt.Errorf("视频时长不在当前模型支持范围内（%s）", videoDurationLabel(video.Duration))
		}
		if !videoDurationAllowed(video.Duration, seconds) {
			return fmt.Errorf("视频时长 %d 秒不在当前模型支持范围内（%s）", seconds, videoDurationLabel(video.Duration))
		}
	}
	size := strings.TrimSpace(input.Config.Size)
	if size != "" {
		ratios := video.Ratios
		if limit, ok := video.ModeLimits[operation]; ok && len(limit.Ratios) > 0 {
			ratios = limit.Ratios
		}
		if len(ratios) > 0 && !containsCapabilityString(ratios, size) {
			return fmt.Errorf("画面比例不在当前模型支持范围内")
		}
	}
	quality := strings.TrimSpace(input.Config.VQuality)
	if len(video.Resolutions) > 0 && quality != "" && !isAutomaticVideoResolution(quality) && matchVideoResolution(video, quality) == "" {
		return fmt.Errorf("输出分辨率不在当前模型支持范围内")
	}
	if strings.EqualFold(strings.TrimSpace(input.Config.VideoPromptExtend), "true") && !video.PromptExtend.Supported {
		return fmt.Errorf("当前视频模型不支持智能改写提示词")
	}
	if strings.EqualFold(strings.TrimSpace(input.Config.VideoCameraFixed), "true") && !video.CameraFixed.Supported {
		return fmt.Errorf("当前视频模型不支持固定机位")
	}
	if strings.EqualFold(strings.TrimSpace(input.Config.VideoReturnLastFrame), "true") && !video.ReturnLastFrame.Supported {
		return fmt.Errorf("当前视频模型不支持返回尾帧")
	}
	if outFmt := strings.ToLower(strings.TrimSpace(input.Config.VideoOutputFormat)); outFmt != "" {
		if video.OutputFormat == nil || !video.OutputFormat.Supported {
			return fmt.Errorf("当前视频模型不支持自定义输出格式")
		}
		if len(video.OutputFormat.Values) > 0 && !ContainsNormalized(video.OutputFormat.Values, outFmt) {
			return fmt.Errorf("输出格式 %s 不在当前视频模型支持范围内", outFmt)
		}
	}
	if len(video.Operations) > 0 && !containsCapabilityString(video.Operations, operation) {
		return fmt.Errorf("当前视频模型不支持该生成模式")
	}
	return nil
}

// ResolveVideoDraftResolution 是样片创建与升成片分辨率归一化及校验的唯一权威实现：
//   - 创建样片：未指定分辨率（空/auto/default）时回落到协议声明的 Draft.Resolution；
//     显式指定了不匹配 Draft.Resolution 的分辨率时直接返回 400 错误，绝不静默改写。
//   - 升成片：未指定分辨率时回落到 Draft.FinalResolutions[0]；
//     显式指定分辨率时必须命中 Draft.FinalResolutions，否则返回 400 错误。
func ResolveVideoDraftResolution(video *VideoCapabilityConfig, draft *protocol.VideoDraftRequest, currentVQuality string) (string, error) {
	if draft == nil {
		return strings.TrimSpace(currentVQuality), nil
	}
	if video == nil || video.Draft == nil {
		return "", kernel.BadRequest("当前模型所绑定的协议未开放样片模式")
	}
	draftTaskID := strings.TrimSpace(draft.TaskID)
	if draft.Create && draftTaskID != "" {
		return "", kernel.BadRequest("视频样片请求无效")
	}
	if draft.Create {
		quality := strings.TrimSpace(currentVQuality)
		if isAutomaticVideoResolution(quality) && strings.TrimSpace(video.Draft.Resolution) != "" {
			quality = strings.TrimSpace(video.Draft.Resolution)
		}
		matchedDraft := matchVideoResolution(&VideoCapabilityConfig{Resolutions: []string{video.Draft.Resolution}}, quality)
		if matchedDraft == "" {
			return "", kernel.BadRequest(fmt.Sprintf("样片预览分辨率必须是 %s", video.Draft.Resolution))
		}
		return matchedDraft, nil
	}
	if draftTaskID != "" {
		quality := strings.TrimSpace(currentVQuality)
		if isAutomaticVideoResolution(quality) && len(video.Draft.FinalResolutions) > 0 {
			quality = strings.TrimSpace(video.Draft.FinalResolutions[0])
		}
		matchedFinal := matchVideoResolution(&VideoCapabilityConfig{Resolutions: video.Draft.FinalResolutions}, quality)
		if matchedFinal == "" {
			return "", kernel.BadRequest("成片分辨率不在当前草稿型号支持范围内")
		}
		return matchedFinal, nil
	}
	return strings.TrimSpace(currentVQuality), nil
}

func validateVideoDraftTask(video *VideoCapabilityConfig, input *Input, draft *protocol.VideoDraftRequest, compressEnabled bool) error {
	resolvedQuality, err := ResolveVideoDraftResolution(video, draft, input.Config.VQuality)
	if err != nil {
		return err
	}
	input.Config.VQuality = resolvedQuality
	if draft.Create {
		if referenceOnly, _ := input.Metadata["videoDraftReferenceOnly"].(bool); referenceOnly {
			if !video.Draft.ReferenceOnly || len(input.ReferenceImages)+len(input.ReferenceVideos)+len(input.ReferenceAudios) == 0 {
				return fmt.Errorf("当前样片需要填写提示词，或提供协议支持的参考素材")
			}
		}
		return validateRegularVideoTask(video, input, compressEnabled)
	}
	return nil
}

func draftMetadataString(metadata map[string]any, key string) (string, error) {
	if metadata == nil {
		return "", nil
	}
	raw, ok := metadata[key]
	if !ok || raw == nil {
		return "", nil
	}
	text, ok := raw.(string)
	if !ok {
		return "", kernel.BadRequest("视频样片请求无效")
	}
	return strings.TrimSpace(text), nil
}

// ParseVideoDraftMetadata 硬切纯平铺单源解析视频样片元数据：
// 仅接受 metadata["videoDraft"]（必须为 bool）与平铺字符串 videoDraftProviderTaskId / videoDraftSourceTaskId；
// 传入非 bool 的 videoDraft（如嵌套对象）、非 string 的 taskId 字段或同时传 create 与 taskId 一律返回 400 错误，杜绝绕过常规视频校验。
func ParseVideoDraftMetadata(metadata map[string]any) (*protocol.VideoDraftRequest, error) {
	if metadata == nil {
		return nil, nil
	}
	var creating bool
	if raw, exists := metadata["videoDraft"]; exists && raw != nil {
		value, ok := raw.(bool)
		if !ok {
			return nil, kernel.BadRequest("视频样片请求无效")
		}
		creating = value
	}
	providerTaskID, err := draftMetadataString(metadata, "videoDraftProviderTaskId")
	if err != nil {
		return nil, err
	}
	sourceTaskID, err := draftMetadataString(metadata, "videoDraftSourceTaskId")
	if err != nil {
		return nil, err
	}
	flatTaskID := providerTaskID
	if flatTaskID == "" {
		flatTaskID = sourceTaskID
	}
	if creating && flatTaskID != "" {
		return nil, kernel.BadRequest("视频样片请求无效")
	}
	if !creating && flatTaskID == "" {
		return nil, nil
	}
	return &protocol.VideoDraftRequest{Create: creating, TaskID: flatTaskID}, nil
}

func videoOperation(input *Input, video *VideoCapabilityConfig) string {
	stored := ""
	if input != nil && input.Metadata != nil {
		// 仅读取规范字段 videoEditOperation（处理类模型由 admission 写入）。
		if operation, ok := input.Metadata["videoEditOperation"].(string); ok {
			stored = strings.TrimSpace(operation)
		}
	}
	// 硬切：std/normal/draft 不当作合同 operation。
	if stored == "std" || stored == "normal" || stored == "draft" {
		stored = ""
	}
	imageCount := 0
	if input != nil {
		imageCount = len(input.ReferenceImages)
	}
	videoCount := 0
	if input != nil {
		videoCount = len(input.ReferenceVideos)
	}
	audioCount := 0
	if input != nil {
		audioCount = len(input.ReferenceAudios)
	}
	inferred := inferVideoOperation(imageCount, videoCount, audioCount, 0)
	if stored == "reference_to_video" && imageCount > 0 {
		return stored
	}
	if stored != "" && !isCanonicalVideoOperation(stored) {
		return stored
	}
	if stored == "" {
		if video != nil && strings.TrimSpace(video.DefaultOperation) != "" && imageCount == 0 && videoCount == 0 && audioCount == 0 {
			return strings.TrimSpace(video.DefaultOperation)
		}
		return inferred
	}
	return inferred
}

func isCanonicalVideoOperation(operation string) bool {
	switch operation {
	case "text_to_video", "image_to_video", "audio_to_video", "extend", "reference_to_video":
		return true
	default:
		return false
	}
}

func inferVideoOperation(imageCount, videoCount, audioCount, characterCount int) string {
	visual := imageCount + characterCount
	if videoCount > 0 || visual > 2 {
		return "reference_to_video"
	}
	if visual > 0 {
		return "image_to_video"
	}
	if audioCount > 0 {
		return "audio_to_video"
	}
	return "text_to_video"
}

func checkReferenceDuration(items []Media, maxBytes int64, limitSeconds *int, label string) error {
	var totalMs int64
	for _, media := range items {
		if maxBytes > 0 && media.Bytes > maxBytes {
			return fmt.Errorf("参考%s文件超过当前模型大小限制", label)
		}
		if limitSeconds == nil || *limitSeconds <= 0 || media.DurationMs <= 0 {
			continue
		}
		if media.DurationMs > int64(*limitSeconds)*1000-totalMs {
			return fmt.Errorf("参考%s总时长不能超过 %d 秒", label, *limitSeconds)
		}
		totalMs += media.DurationMs
	}
	return nil
}

func videoDurationAllowed(value VideoDurationConfig, seconds int) bool {
	if value.Selection == "enum" {
		for _, item := range value.Values {
			if item == seconds {
				return true
			}
		}
		return false
	}
	return value.Step > 0 && seconds >= value.Min && seconds <= value.Max && (seconds-value.Min)%value.Step == 0
}

func videoDurationLabel(value VideoDurationConfig) string {
	if value.Selection == "enum" {
		parts := make([]string, 0, len(value.Values))
		for _, item := range value.Values {
			parts = append(parts, strconv.Itoa(item))
		}
		return "可选 " + strings.Join(parts, "、") + " 秒"
	}
	return fmt.Sprintf("%d–%d 秒，步长 %d", value.Min, value.Max, value.Step)
}

// ApplyAutoDLVideoScreenSpec 清空独立画幅，并把分辨率收成合同里的写法。
// 显式且不受支持的分辨率保持原值，交给 ValidateVideoTask 拒绝。
func ApplyAutoDLVideoScreenSpec(input *Input, profile *VideoCapabilityConfig) {
	if input == nil || profile == nil || profile.FixedScreenSpec == nil {
		return
	}
	input.Config.Size = ""
	if resolution := matchVideoResolution(profile, input.Config.VQuality); resolution != "" {
		input.Config.VQuality = resolution
		return
	}
	if isAutomaticVideoResolution(input.Config.VQuality) {
		input.Config.VQuality = profile.DefaultResolution
	}
}

// ApplyFixedVideoResolution 让单档位视频的预扣和上游请求使用声明的那一档分辨率。
func ApplyFixedVideoResolution(input *Input, profile *VideoCapabilityConfig) {
	if input == nil || profile == nil || len(profile.Resolutions) != 1 {
		return
	}
	if resolution := matchVideoResolution(profile, profile.Resolutions[0]); resolution != "" {
		input.Config.VQuality = resolution
	}
}

func isAutomaticVideoResolution(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "default":
		return true
	default:
		return false
	}
}
