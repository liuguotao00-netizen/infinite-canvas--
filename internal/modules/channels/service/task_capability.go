package service

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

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

// matchVideoResolution 只把纯数字和 p 后缀当成同一分辨率。2K 与 1440p、4K 与 2160p 不能互换。
func matchVideoResolution(video *VideoCapabilityConfig, value string) string {
	requested := strings.ToLower(strings.TrimSpace(value))
	if requested == "" || requested == "auto" || video == nil || len(video.Resolutions) == 0 {
		return ""
	}
	candidates := []string{requested}
	if strings.HasSuffix(requested, "p") {
		bare := strings.TrimSuffix(requested, "p")
		if numeric, err := strconv.Atoi(bare); err == nil && numeric > 0 && strconv.Itoa(numeric) == bare {
			candidates = append(candidates, bare)
		}
	} else if numeric, err := strconv.Atoi(requested); err == nil && numeric > 0 && strconv.Itoa(numeric) == requested {
		candidates = append(candidates, requested+"p")
	}
	for _, supported := range video.Resolutions {
		for _, candidate := range candidates {
			if strings.EqualFold(strings.TrimSpace(supported), candidate) {
				return strings.TrimSpace(supported)
			}
		}
	}
	return ""
}

// ValidateAudioTask 校验音频模式准入规则：
//   - tts 模式严禁携带参考音频；
//   - unified_edit 模式必须携带至少一段参考音频。
func ValidateAudioTask(input *Input) error {
	if input == nil {
		return fmt.Errorf("任务输入不能为空")
	}
	audioMode := strings.ToLower(strings.TrimSpace(input.Config.AudioMode))
	switch audioMode {
	case "":
		return nil
	case "tts":
		if len(input.ReferenceAudios) > 0 {
			return fmt.Errorf("TTS 模式（tts）不支持携带参考音频，如需参考音频请使用 unified_edit 模式")
		}
		return nil
	case "unified_edit":
		if len(input.ReferenceAudios) == 0 {
			return fmt.Errorf("音频编辑模式（unified_edit）必须携带参考音频")
		}
		return nil
	default:
		return fmt.Errorf("音频模式 %q 无效，仅支持 tts 或 unified_edit", input.Config.AudioMode)
	}
}

// ValidateTaskAgainstCapability 按已挂上的能力合同拒绝不合规的生成请求。
func ValidateTaskAgainstCapability(input *Input) error {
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
		return validateTextTask(input)
	case "image":
		if input.Config.CapabilityConfig.Image == nil {
			return fmt.Errorf("当前图片模型能力参数无效")
		}
		return validateImageTask(input.Config.CapabilityConfig.Image, *input)
	case "video":
		var video *VideoCapabilityConfig
		if input.Config.CapabilityConfig != nil {
			video = input.Config.CapabilityConfig.Video
		}
		return ValidateVideoTask(video, input)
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

func validateTextTask(input *Input) error {
	text := input.Config.CapabilityConfig.Text
	if text == nil {
		return fmt.Errorf("当前文字模型能力参数无效")
	}
	if err := ValidateThinkingLevelRequest(input.TextOptions.ThinkingLevel); err != nil {
		return err
	}
	if limit := text.References.PromptMaxChars; limit > 0 && utf8.RuneCountInString(input.Prompt) > limit {
		return fmt.Errorf("提示词超过当前文字模型 %d 字符上限", limit)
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
		if text.References.MaxImageBytes > 0 && media.Bytes > text.References.MaxImageBytes {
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

// ValidateVideoTask 按视频能力合同拒绝不合规请求。不改时长，也不把未声明的分辨率就近改写。
func ValidateVideoTask(profile *VideoCapabilityConfig, input *Input) error {
	if profile == nil {
		return fmt.Errorf("当前视频模型能力参数无效")
	}
	if input == nil {
		return fmt.Errorf("任务输入不能为空")
	}
	video := profile
	if draft := videoDraftRequest(input); draft != nil && video.Draft != nil {
		return validateVideoDraftTask(video, input, draft)
	}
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
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	if protocolID == "volcengine-ark-video" || protocolID == "volcengine-ark-agent-plan-video" {
		if len(input.ReferenceAudios) > 0 && len(input.ReferenceImages) == 0 && len(input.ReferenceVideos) == 0 {
			return fmt.Errorf("火山方舟全模态参考不支持纯音频或文本+音频，请同时添加参考图片或参考视频")
		}
	}
	if len(input.ReferenceImages) < video.References.MinImages {
		return fmt.Errorf("当前视频模型至少需要 %d 张参考图", video.References.MinImages)
	}
	for _, media := range input.ReferenceImages {
		if video.References.MaxImageBytes > 0 && media.Bytes > video.References.MaxImageBytes {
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
	if len(video.Operations) > 0 && !containsCapabilityString(video.Operations, operation) {
		return fmt.Errorf("当前视频模型不支持该生成模式")
	}
	return nil
}

func validateVideoDraftTask(video *VideoCapabilityConfig, input *Input, draft *protocol.VideoDraftRequest) error {
	if video.Draft == nil {
		return fmt.Errorf("当前视频模型不支持草稿")
	}
	quality := strings.TrimSpace(input.Config.VQuality)
	if draft.Create && strings.TrimSpace(draft.TaskID) == "" {
		if quality != "" && !strings.EqualFold(quality, video.Draft.Resolution) {
			return fmt.Errorf("草稿预览分辨率必须是 %s", video.Draft.Resolution)
		}
		return nil
	}
	if strings.TrimSpace(draft.TaskID) != "" && quality != "" && !containsCapabilityString(video.Draft.FinalResolutions, quality) && !strings.EqualFold(quality, video.Draft.Resolution) {
		return fmt.Errorf("成片分辨率不在当前草稿型号支持范围内")
	}
	return nil
}

// ApplyDraftRequestResolution 创建草稿时使用协议声明的预览分辨率。
func ApplyDraftRequestResolution(input *Input) {
	if input == nil || input.Config.CapabilityConfig == nil || input.Config.CapabilityConfig.Video == nil || input.Config.CapabilityConfig.Video.Draft == nil {
		return
	}
	draft := videoDraftRequest(input)
	if draft == nil || !draft.Create || strings.TrimSpace(draft.TaskID) != "" {
		return
	}
	input.Config.VQuality = input.Config.CapabilityConfig.Video.Draft.Resolution
}

func videoDraftRequest(input *Input) *protocol.VideoDraftRequest {
	if input == nil || input.Metadata == nil {
		return nil
	}
	raw, ok := input.Metadata["videoDraft"]
	if !ok || raw == nil {
		return nil
	}
	switch value := raw.(type) {
	case *protocol.VideoDraftRequest:
		return value
	case protocol.VideoDraftRequest:
		return &value
	case map[string]any:
		draft := &protocol.VideoDraftRequest{}
		if create, ok := value["create"].(bool); ok {
			draft.Create = create
		}
		if taskID, ok := value["taskId"].(string); ok {
			draft.TaskID = strings.TrimSpace(taskID)
		}
		if !draft.Create && draft.TaskID == "" {
			return nil
		}
		return draft
	default:
		return nil
	}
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
