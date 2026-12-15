package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

func normalizeCapabilityConfigForSave(capability, protocolID, modelName string, raw json.RawMessage) (json.RawMessage, error) {
	profile, err := generation.DecodeModelCapabilityConfig(raw)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return raw, nil
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	protocolID = strings.TrimSpace(protocolID)
	modelName = strings.TrimSpace(modelName)
	if profile.Version <= 0 {
		profile.Version = 1
	}
	switch capability {
	case "text":
		if err := normalizeTextCapabilityOnSave(profile, protocolID); err != nil {
			return nil, err
		}
	case "image":
		if err := normalizeImageCapabilityOnSave(profile, protocolID, modelName); err != nil {
			return nil, err
		}
	case "video":
		if err := normalizeVideoCapabilityOnSave(profile, protocolID, modelName); err != nil {
			return nil, err
		}
	case "audio":
	default:
		return nil, BadAuthRequest("不支持的渠道模型能力：" + capability)
	}
	out, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func normalizeTextCapabilityOnSave(profile *generation.ModelCapabilityConfig, protocolID string) error {
	if profile == nil || profile.Text == nil {
		return BadAuthRequest("请配置文本模型能力参数")
	}
	text := profile.Text
	if text.Streaming == nil {
		streaming := true
		text.Streaming = &streaming
	}
	if text.ContextWindowTokens == 0 {
		text.ContextWindowTokens = 128000
	}
	if text.MaxOutputTokens == 0 {
		text.MaxOutputTokens = 16384
	}
	if err := generation.ValidateTextCapabilityConfig(text); err != nil {
		return BadAuthRequest(err.Error())
	}
	thinking, err := generation.NormalizeTextThinkingConfig(text.Thinking, textThinkingWire(protocolID), text.MaxOutputTokens)
	if err != nil {
		return BadAuthRequest(err.Error())
	}
	text.Thinking = thinking
	return nil
}

func textThinkingWire(protocolID string) string {
	registry, err := ProtocolRegistry()
	if err != nil || registry == nil {
		return ""
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		return ""
	}
	metadata := adapter.Metadata()
	if metadata.TextWire != "" {
		return metadata.TextWire
	}
	if metadata.AgentWire != "" {
		return metadata.AgentWire
	}
	path := strings.ToLower(protocol.OperationPath(metadata.Create))
	if index := strings.IndexAny(path, "?#"); index >= 0 {
		path = path[:index]
	}
	path = strings.TrimRight(path, "/")
	if strings.HasSuffix(path, ":generatecontent") || strings.HasSuffix(path, ":streamgeneratecontent") {
		return "gemini"
	}
	return ""
}

func normalizeImageCapabilityOnSave(profile *generation.ModelCapabilityConfig, protocolID, modelName string) error {
	if profile == nil || profile.Image == nil {
		return BadAuthRequest("请配置图片模型能力参数")
	}
	if err := resolveImageCapabilityParameters(profile.Image, protocolID, modelName); err != nil {
		return err
	}
	if profile.Image.Parameters != nil {
		generation.ProjectImageParameters(profile.Image)
	}
	if err := generation.ValidateImageCapabilityConfig(profile.Image); err != nil {
		return BadAuthRequest(err.Error())
	}
	return nil
}

func resolveImageCapabilityParameters(image *generation.ImageCapabilityConfig, protocolID, modelName string) error {
	configured := generationImageParametersToProtocol(image.Parameters)
	registry, err := ProtocolRegistry()
	if err != nil || registry == nil {
		if err := protocol.ValidateImageParameters(configured); err != nil {
			return BadAuthRequest(err.Error())
		}
		return nil
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		if err := protocol.ValidateImageParameters(configured); err != nil {
			return BadAuthRequest(err.Error())
		}
		return nil
	}
	metadata := adapter.Metadata()
	definitions := append([]protocol.ImageParameter(nil), metadata.ImageParameters...)
	if len(definitions) == 0 && image.Parameters == nil {
		return nil
	}
	encoding := protocol.StandardImageSizeEncoding(metadata.Create)
	for index := range definitions {
		if definitions[index].Name == "size" && definitions[index].Encoding == "" && encoding != "" {
			definitions[index].Encoding = encoding
		}
	}
	resolved, err := protocol.ResolveImageParameters(definitions, configured, modelName)
	if err != nil {
		return BadAuthRequest("图片参数配置无效：" + err.Error())
	}
	if resolved == nil {
		resolved = []protocol.ImageParameter{}
	}
	image.Parameters = protocolImageParametersToGeneration(resolved)
	return nil
}

func normalizeVideoCapabilityOnSave(profile *generation.ModelCapabilityConfig, protocolID, modelName string) error {
	if profile == nil || profile.Video == nil {
		return BadAuthRequest("请配置视频模型能力参数")
	}
	video := profile.Video
	video.ModeLimits = nil
	video.Draft = nil
	// 先整包规范化 duration/operations，再套插件画面规格校验（与影策：合同先完整再对照声明）。
	generation.NormalizeVideoCapabilityContract(video)
	if err := applyRegistryVideoScreenSpec(video, protocolID, modelName); err != nil {
		return err
	}
	// 插件 ModeLimits 写入后再规范化一次 operations（可从型号声明回填）。
	generation.NormalizeVideoCapabilityContract(video)
	if err := generation.ValidateVideoCapabilityConfig(video); err != nil {
		return BadAuthRequest(err.Error())
	}
	return nil
}

func applyRegistryVideoScreenSpec(video *generation.VideoCapabilityConfig, protocolID, modelName string) error {
	registry, err := ProtocolRegistry()
	if err != nil || registry == nil {
		return nil
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		return nil
	}
	metadata := adapter.Metadata()
	if len(metadata.VideoModes) > 0 {
		raw, exists := metadata.VideoModes[modelName]
		if !exists || len(raw) == 0 {
			return BadAuthRequest("当前插件版本未声明视频型号 " + modelName)
		}
		limits := make(map[string]generation.VideoModeLimit, len(raw))
		for operation, limit := range raw {
			limits[operation] = generation.VideoModeLimit{
				MaxImages:  limit.MaxImages,
				InputRoles: append([]string(nil), limit.InputRoles...),
				Ratios:     append([]string(nil), limit.Ratios...),
			}
		}
		video.ModeLimits = limits
		for _, operation := range video.Operations {
			if _, ok := limits[operation]; !ok {
				return BadAuthRequest("当前插件版本的该型号不支持生成模式 " + operation)
			}
		}
		allowedRatios := map[string]bool{}
		rawAudioAllowed := false
		for _, mode := range limits {
			for _, ratio := range mode.Ratios {
				allowedRatios[ratio] = true
			}
			rawAudioAllowed = rawAudioAllowed || mode.InputRoles == nil || containsString(mode.InputRoles, "reference_audio")
		}
		if !rawAudioAllowed && video.References.MaxAudios > 0 {
			return BadAuthRequest("当前插件版本的该型号不接受音频文件引用")
		}
		for _, ratio := range video.Ratios {
			if !allowedRatios[ratio] {
				return BadAuthRequest("当前插件版本的该型号不支持画面比例 " + ratio)
			}
		}
	}
	draft, hasDraft := metadata.VideoDrafts[modelName]
	generation.AssignVideoDraft(video, draft, hasDraft)
	output, ok := metadata.VideoOutputs[modelName]
	if !ok {
		return nil
	}
	if output.GenerateAudio != nil && !*output.GenerateAudio && video.GenerateAudio.Supported {
		return BadAuthRequest("当前插件版本的该型号不提供生成声音开关")
	}
	for _, resolution := range video.Resolutions {
		if !containsString(output.Resolutions, resolution) {
			return BadAuthRequest("当前插件版本的该型号不支持分辨率 " + resolution)
		}
	}
	seconds := video.Duration.Values
	if video.Duration.Selection == "range" {
		seconds = []int{video.Duration.Min, video.Duration.Max}
	}
	for _, value := range seconds {
		if value < output.MinSeconds || value > output.MaxSeconds {
			return BadAuthRequest(fmt.Sprintf("当前插件版本的该型号支持 %d–%d 秒", output.MinSeconds, output.MaxSeconds))
		}
	}
	return nil
}

func priceSelectorTypedValue(kind, text string, raw any) any {
	switch kind {
	case "boolean":
		if text == "true" {
			return true
		}
		if text == "false" {
			return false
		}
	case "number", "integer":
		if number, err := strconv.ParseFloat(text, 64); err == nil {
			return number
		}
	}
	if raw != nil {
		return raw
	}
	return text
}

func containsString(values []string, want string) bool {
	for _, item := range values {
		if item == want {
			return true
		}
	}
	return false
}

func generationImageParametersToProtocol(items []generation.ImageProtocolParameter) []protocol.ImageParameter {
	if items == nil {
		return nil
	}
	out := make([]protocol.ImageParameter, 0, len(items))
	for _, item := range items {
		out = append(out, protocol.ImageParameter{
			Name: item.Name, Label: item.Label, Type: item.Type, Description: item.Description,
			Values: item.Values, Min: item.Min, Max: item.Max, Step: item.Step, MaxLength: item.MaxLength,
			Default: item.Default, Required: item.Required, Pricing: item.Pricing, Binding: item.Binding,
			Encoding: item.Encoding, Models: item.Models, Enabled: item.Enabled,
		})
	}
	return out
}

func protocolImageParametersToGeneration(items []protocol.ImageParameter) []generation.ImageProtocolParameter {
	if items == nil {
		return nil
	}
	out := make([]generation.ImageProtocolParameter, 0, len(items))
	for _, item := range items {
		out = append(out, generation.ImageProtocolParameter{
			Name: item.Name, Label: item.Label, Type: item.Type, Description: item.Description,
			Values: item.Values, Min: item.Min, Max: item.Max, Step: item.Step, MaxLength: item.MaxLength,
			Default: item.Default, Required: item.Required, Pricing: item.Pricing, Binding: item.Binding,
			Encoding: item.Encoding, Models: item.Models, Enabled: item.Enabled,
		})
	}
	return out
}

var (
	videoPriceSelectorKeys = map[string]bool{
		"vquality": true, "size": true, "operation": true, "videoGenerateAudio": true,
		"videoSeconds": true, "imageCount": true, "fpsBand": true,
	}
	imageLeafPriceSelectorKeys = map[string]bool{
		"size": true, "quality": true, "imageResolution": true, "operation": true,
	}
)

// normalizePriceTierSelectorJSON 保存前规范化选择器：只保留规范键，分辨率 canon，非法对象直接拒绝。
func normalizePriceTierSelectorJSON(capability string, raw json.RawMessage, selectorJSON string) (string, map[string]any, error) {
	text := strings.TrimSpace(selectorJSON)
	if text == "" || text == "{}" {
		return "", map[string]any{}, nil
	}
	var selector map[string]any
	if err := json.Unmarshal([]byte(text), &selector); err != nil {
		return "", nil, BadAuthRequest("价格档选择器 JSON 无法解析")
	}
	if selector == nil {
		return "", nil, BadAuthRequest("价格档选择器须为 JSON 对象")
	}
	normalized := map[string]any{}
	for key, value := range selector {
		key = strings.TrimSpace(key)
		valueText := strings.TrimSpace(fmt.Sprint(value))
		if key == "" || valueText == "" || valueText == "*" || valueText == "<nil>" {
			continue
		}
		if key == "vquality" {
			valueText = normalizeBillingResolution(valueText)
		}
		normalized[key] = valueText
	}
	if err := validatePriceTierSelector(capability, raw, normalized); err != nil {
		return "", nil, err
	}
	if len(normalized) == 0 {
		return "", map[string]any{}, nil
	}
	out, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, BadAuthRequest("价格档选择器无法序列化")
	}
	return string(out), normalized, nil
}

// priceTierLegacyColumns 从规范化选择器提取视频价档 legacy 列（与影策 normalizeChannelModelTierSelector 一致）。
func priceTierLegacyColumns(capability string, selector map[string]any) (resolution string, videoSeconds int) {
	resolution = "*"
	if capability != "video" || len(selector) == 0 {
		return resolution, 0
	}
	if value, ok := selector["vquality"]; ok {
		if text := strings.TrimSpace(fmt.Sprint(value)); text != "" && text != "*" {
			resolution = normalizeBillingResolution(text)
		}
	}
	if value, ok := selector["videoSeconds"]; ok {
		videoSeconds, _ = strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
	}
	return resolution, videoSeconds
}

func selectorStringMapFromAny(selector map[string]any) map[string]string {
	out := make(map[string]string, len(selector))
	for key, value := range selector {
		key = strings.TrimSpace(key)
		valueText := strings.TrimSpace(fmt.Sprint(value))
		if key == "" || valueText == "" {
			continue
		}
		out[key] = valueText
	}
	return out
}

func validatePriceTierSelector(capability string, raw json.RawMessage, selector map[string]any) error {
	if len(selector) == 0 {
		return nil
	}
	profile, err := generation.DecodeModelCapabilityConfig(raw)
	if err != nil || profile == nil {
		return BadAuthRequest("价格档选择器依赖的能力合同无效")
	}
	specific := func(value any) (string, bool) {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "*" || text == "<nil>" {
			return "", false
		}
		return text, true
	}
	switch capability {
	case "video":
		if profile.Video == nil {
			return BadAuthRequest("视频价格档选择器缺少视频能力合同")
		}
		for key := range selector {
			if !videoPriceSelectorKeys[key] {
				return BadAuthRequest("价格档条件键 " + key + " 不受支持（视频仅允许 vquality/size/operation/videoGenerateAudio/videoSeconds/imageCount/fpsBand）")
			}
		}
		if text, ok := specific(selector["vquality"]); ok {
			text = normalizeBillingResolution(text)
			selector["vquality"] = text
			if len(profile.Video.Resolutions) > 0 && !containsString(profile.Video.Resolutions, text) {
				return BadAuthRequest("价格档分辨率 " + text + " 不在当前视频能力的分辨率列表中")
			}
		}
		if text, ok := specific(selector["fpsBand"]); ok && text != "le30" && text != "le60" && text != "le120" {
			return BadAuthRequest("价格档 fpsBand 仅支持 le30/le60/le120")
		}
		operation, hasOperation := specific(selector["operation"])
		if hasOperation && len(profile.Video.Operations) > 0 && !containsString(profile.Video.Operations, operation) {
			return BadAuthRequest("价格档生成方式 " + operation + " 不在当前视频能力中")
		}
		if text, ok := specific(selector["size"]); ok {
			ratios := profile.Video.Ratios
			if hasOperation && profile.Video.ModeLimits != nil {
				if mode, ok := profile.Video.ModeLimits[operation]; ok && len(mode.Ratios) > 0 {
					ratios = mode.Ratios
				}
			}
			if len(ratios) > 0 && !containsString(ratios, text) {
				return BadAuthRequest("价格档画幅 " + text + " 不在当前视频能力中")
			}
		}
		if text, ok := specific(selector["videoGenerateAudio"]); ok && text != "true" && text != "false" {
			return BadAuthRequest("价格档 videoGenerateAudio 仅支持 true/false")
		}
	case "image":
		if profile.Image == nil {
			return BadAuthRequest("图片价格档选择器缺少图片能力合同")
		}
		if len(profile.Image.Parameters) > 0 {
			byName := map[string]generation.ImageProtocolParameter{}
			for _, param := range profile.Image.Parameters {
				if param.Enabled != nil && !*param.Enabled {
					continue
				}
				if strings.TrimSpace(param.Name) != "" {
					byName[param.Name] = param
				}
			}
			for key, value := range selector {
				text, ok := specific(value)
				if !ok {
					continue
				}
				param, allowed := byName[key]
				if !allowed || !param.Pricing {
					return BadAuthRequest("价格档条件 " + key + " 不受当前图片参数支持")
				}
				wire := protocol.ImageParameter{Type: param.Type, Values: param.Values, Min: param.Min, Max: param.Max, Step: param.Step, MaxLength: param.MaxLength}
				if wire.Type == "" {
					wire.Type = "string"
				}
				if !wire.Accepts(priceSelectorTypedValue(wire.Type, text, value)) {
					return BadAuthRequest("价格档条件 " + key + "=" + text + " 不受当前参数取值支持")
				}
			}
			return nil
		}
		for key := range selector {
			if !imageLeafPriceSelectorKeys[key] {
				return BadAuthRequest("价格档条件键 " + key + " 不受支持（图片仅允许 size/quality/imageResolution/operation）")
			}
		}
		if text, ok := specific(selector["operation"]); ok && text != "text_to_image" && text != "image_to_image" {
			return BadAuthRequest("图片价格档 operation 仅支持 text_to_image 或 image_to_image")
		}
		if text, ok := specific(selector["size"]); ok && len(profile.Image.Size.Values) > 0 && !profile.Image.Size.AllowCustom && !containsString(profile.Image.Size.Values, text) {
			return BadAuthRequest("价格档尺寸 " + text + " 不在当前图片能力中")
		}
		if text, ok := specific(selector["quality"]); ok && profile.Image.Quality.Supported && len(profile.Image.Quality.Values) > 0 && !containsString(profile.Image.Quality.Values, text) {
			return BadAuthRequest("价格档质量 " + text + " 不在当前图片能力中")
		}
		if text, ok := specific(selector["imageResolution"]); ok && profile.Image.Resolution.Supported && len(profile.Image.Resolution.Values) > 0 && !containsString(profile.Image.Resolution.Values, text) {
			return BadAuthRequest("价格档分辨率 " + text + " 不在当前图片能力中")
		}
	case "text", "audio":
		for key := range selector {
			return BadAuthRequest("价格档条件键 " + key + " 不受支持（" + capability + " 价档不使用选择器条件）")
		}
	}
	return nil
}

func validatePriceTierSelectorOverlap(selectors []map[string]any) error {
	specific := func(selector map[string]any) map[string]string {
		out := map[string]string{}
		for key, value := range selector {
			text := strings.TrimSpace(fmt.Sprint(value))
			if text == "" || text == "*" || text == "<nil>" {
				continue
			}
			out[key] = text
		}
		return out
	}
	normalized := make([]map[string]string, len(selectors))
	for index, selector := range selectors {
		normalized[index] = specific(selector)
	}
	for index, current := range normalized {
		for previous := 0; previous < index; previous++ {
			other := normalized[previous]
			if len(other) != len(current) {
				continue
			}
			overlap := true
			for key, value := range current {
				existing, ok := other[key]
				if ok && existing != value {
					overlap = false
					break
				}
			}
			if overlap {
				return BadAuthRequest(fmt.Sprintf("价格档 %d 与 %d 条件重复或同优先级重叠，请调整", previous+1, index+1))
			}
		}
	}
	return nil
}
