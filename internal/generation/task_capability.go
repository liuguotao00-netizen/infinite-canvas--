package generation

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"mfncanvas/internal/protocol"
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

func matchVideoResolution(video *VideoCapabilityConfig, value string) string {
	requested := strings.ToLower(strings.TrimSpace(value))
	if requested == "" || requested == "auto" || video == nil || len(video.Resolutions) == 0 {
		return ""
	}
	candidates := []string{requested}
	if requested == "4k" {
		candidates = append(candidates, "2160p")
	}
	if requested == "2160" || requested == "2160p" {
		candidates = append(candidates, "4k")
	}
	if !strings.HasSuffix(requested, "p") {
		if numeric, err := strconv.Atoi(requested); err == nil && numeric > 0 {
			candidates = append(candidates, strconv.Itoa(numeric)+"p")
		}
	} else if bare := strings.TrimSuffix(requested, "p"); bare != "" {
		candidates = append(candidates, bare)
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

// ValidateTaskAgainstCapability 按已挂上的能力合同拒绝不合规的生成请求。
func ValidateTaskAgainstCapability(input *Input) error {
	if input == nil || input.Config.CapabilityConfig == nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(input.Mode)) {
	case "text":
		return validateTextTask(input)
	case "image":
		return validateImageTask(input)
	case "video":
		return validateVideoTask(input)
	default:
		return nil
	}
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
	if len(input.ReferenceImages) > 0 && text.References.MaxImages <= 0 {
		return fmt.Errorf("当前文字模型不支持图片输入")
	}
	if len(input.ReferenceImages) > text.References.MaxImages {
		return fmt.Errorf("当前文字模型最多发送 %d 张图片", text.References.MaxImages)
	}
	for _, media := range input.ReferenceImages {
		if text.References.MaxImageBytes > 0 && media.Bytes > text.References.MaxImageBytes {
			return fmt.Errorf("参考图片文件超过当前文字模型大小限制")
		}
	}
	if len(input.ReferenceVideos) > 0 && text.References.MaxVideos <= 0 {
		return fmt.Errorf("当前文字模型未开启视频识别")
	}
	if len(input.ReferenceVideos) > text.References.MaxVideos {
		return fmt.Errorf("当前文字模型最多识别 %d 个参考视频", text.References.MaxVideos)
	}
	for _, media := range input.ReferenceVideos {
		if text.References.MaxVideoBytes > 0 && media.Bytes > text.References.MaxVideoBytes {
			return fmt.Errorf("参考视频文件超过当前文字模型大小限制")
		}
	}
	return nil
}

func validateImageTask(input *Input) error {
	image := input.Config.CapabilityConfig.Image
	if image == nil {
		return fmt.Errorf("当前图片模型能力参数无效")
	}
	if limit := image.References.PromptMaxChars; limit > 0 && utf8.RuneCountInString(input.Prompt) > limit {
		return fmt.Errorf("提示词超过当前图片模型 %d 字符上限", limit)
	}
	if len(input.ReferenceImages) > image.References.MaxImages {
		return fmt.Errorf("当前图片模型最多支持 %d 张参考图", image.References.MaxImages)
	}
	for _, media := range input.ReferenceImages {
		if image.References.MaxImageBytes > 0 && media.Bytes > image.References.MaxImageBytes {
			return fmt.Errorf("参考图片文件超过当前模型大小限制")
		}
	}
	if input.Mask != nil && !image.References.MaskSupported {
		return fmt.Errorf("当前图片模型不支持蒙版编辑")
	}
	if err := validateImageParameterValues(image, input.ImageParameters); err != nil {
		return err
	}
	quality := strings.TrimSpace(input.Config.Quality)
	resolution := strings.TrimSpace(input.Config.ImageResolution)
	if image.Resolution.Supported && resolution != "" && !strings.EqualFold(resolution, "auto") && !strings.EqualFold(resolution, "any") && !containsCapabilityString(image.Resolution.Values, resolution) {
		return fmt.Errorf("图片分辨率不在当前模型支持范围内")
	}
	selection := quality
	if image.Resolution.Supported {
		selection = resolution
	}
	size := strings.TrimSpace(input.Config.Size)
	resolvedRatio := imageSizeRatioForDeclaredPreset(image, size, imageSelectionValue(image, selection))
	if image.Size.Parameter != "none" && !image.Size.AllowCustom && size != "" && !containsCapabilityString(image.Size.Values, size) && resolvedRatio == "" {
		return fmt.Errorf("图片尺寸不在当前模型支持范围内")
	}
	if err := validateImagePresetSelection(image, imageSelectionValue(image, selection), firstNonEmpty(resolvedRatio, size)); err != nil {
		return err
	}
	if image.Quality.Supported && len(image.Quality.Values) > 0 && quality != "" && !strings.EqualFold(quality, "auto") && !strings.EqualFold(quality, "any") && !containsCapabilityString(image.Quality.Values, quality) {
		return fmt.Errorf("图片质量不在当前模型支持范围内")
	}
	if count, err := strconv.Atoi(strings.TrimSpace(input.Config.Count)); err == nil && image.MaxOutputs > 0 && count > image.MaxOutputs {
		return fmt.Errorf("当前图片模型单次最多生成 %d 张", image.MaxOutputs)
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

func validateVideoTask(input *Input) error {
	video := input.Config.CapabilityConfig.Video
	if video == nil {
		return fmt.Errorf("当前视频模型能力参数无效")
	}
	if draft := videoDraftRequest(input); draft != nil && video.Draft != nil {
		return validateVideoDraftTask(video, input, draft)
	}
	if limit := video.References.PromptMaxChars; limit > 0 && utf8.RuneCountInString(input.Prompt) > limit {
		return fmt.Errorf("提示词超过当前视频模型 %d 字符上限", limit)
	}
	operation := videoOperation(input, video)
	if limit, ok := video.ModeLimits[operation]; ok && len(input.ReferenceImages) > limit.MaxImages {
		return fmt.Errorf("当前视频模型在 %s 模式最多发送 %d 张图片，当前有 %d 张", operation, limit.MaxImages, len(input.ReferenceImages))
	}
	if _, ok := video.ModeLimits[operation]; !ok && len(input.ReferenceImages) > video.References.MaxImages {
		return fmt.Errorf("当前视频模型最多发送 %d 张图片，当前有 %d 张", video.References.MaxImages, len(input.ReferenceImages))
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
	if durationSupported(video) {
		seconds, err := strconv.Atoi(strings.TrimSpace(input.Config.VideoSeconds))
		if err != nil || !videoDurationAllowed(video.Duration, seconds) {
			return fmt.Errorf("视频时长不在当前模型支持范围内（%s）", videoDurationLabel(video.Duration))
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

// AdmitVideoRequest 创建任务准入时校验视频参数并写入固定分辨率；执行阶段不再重复。
func AdmitVideoRequest(input *Input) error {
	ApplyFixedVideoResolution(input)
	return validateVideoTask(input)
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
		if operation, ok := input.Metadata["operation"].(string); ok {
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

// ApplyFixedVideoResolution 单档位视频只使用声明的那一档分辨率。
func ApplyFixedVideoResolution(input *Input) {
	if input == nil || input.Config.CapabilityConfig == nil || input.Config.CapabilityConfig.Video == nil {
		return
	}
	resolutions := input.Config.CapabilityConfig.Video.Resolutions
	if len(resolutions) != 1 {
		return
	}
	resolution := strings.TrimSpace(resolutions[0])
	if resolution == "" {
		return
	}
	input.Config.VQuality = resolution
}

func isAutomaticVideoResolution(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "default":
		return true
	default:
		return false
	}
}
