package service

import (
	"fmt"
	"strconv"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/shared/anchorcard"
)

// ExpandedMediaSources 描述从画布来源节点（含角色卡/商品卡复合展开）解析出的唯一权威媒体引用与锚点锁定提示词。
type ExpandedMediaSources struct {
	EffectiveSourceTypes []string
	ImageRefs            []agentdto.MediaRefInfo
	VideoRefs            []agentdto.MediaRefInfo
	AudioRefs            []agentdto.MediaRefInfo
	AnchorPromptBlock    string
}

// ExpandMediaSourcesWithAnchorCards 是单条媒体生成与批量并发媒体报价/建单共用的唯一上游来源展开器：
//   - 角色卡：展开激活造型参考图 +（视频/音频模式）声音样本 + 角色锁定提示词（视频/音频附带声音画像）；
//   - 商品卡：展开 1-5 张激活商品图 + 视觉锁定提示词；
//   - 普通媒体节点：严格仅从规范 metadata.storageKey / metadata.content / metadata.mimeType 提取引用。
func ExpandMediaSourcesWithAnchorCards(
	nodes []map[string]any,
	sourceIDs []string,
	mode string,
	roles map[string]string,
) (ExpandedMediaSources, string) {
	byID := make(map[string]map[string]any, len(nodes))
	for _, n := range nodes {
		if id := trimmedString(n["id"]); id != "" {
			byID[id] = n
		}
	}
	return ExpandMediaSourcesFromMap(byID, sourceIDs, mode, roles)
}

// ExpandMediaSourcesFromMap 使用预建索引表展开来源节点，避免批量报价重复 O(N) 线性扫表。
func ExpandMediaSourcesFromMap(
	nodeByID map[string]map[string]any,
	sourceIDs []string,
	mode string,
	roles map[string]string,
) (ExpandedMediaSources, string) {
	out := ExpandedMediaSources{
		EffectiveSourceTypes: make([]string, 0, len(sourceIDs)),
		ImageRefs:            []agentdto.MediaRefInfo{},
		VideoRefs:            []agentdto.MediaRefInfo{},
		AudioRefs:            []agentdto.MediaRefInfo{},
	}
	promptBlocks := make([]string, 0, 2)
	for _, id := range sourceIDs {
		node := nodeByID[id]
		if node == nil {
			return ExpandedMediaSources{}, id
		}
		role := ""
		if roles != nil {
			role = strings.TrimSpace(roles[id])
		}
		nodeType := strings.ToLower(trimmedString(node["type"]))
		switch nodeType {
		case "character":
			card, ok := anchorcard.CharacterFromNode(node)
			if !ok {
				continue
			}
			for _, img := range anchorcard.ActiveImagesFromCharacter(card) {
				if img.StorageKey == "" && img.PreviewURL == "" {
					continue
				}
				out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, "image")
				out.ImageRefs = append(out.ImageRefs, agentdto.MediaRefInfo{
					StorageKey: img.StorageKey,
					URL:        nonDataMediaURL(img.PreviewURL),
					Role:       role,
				})
			}
			if mode == "video" || mode == "audio" {
				if voice, hasVoice := anchorcard.VoiceSampleFromNode(node); hasVoice {
					out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, "audio")
					out.AudioRefs = append(out.AudioRefs, agentdto.MediaRefInfo{
						StorageKey: voice.ResourceKey,
						URL:        nonDataMediaURL(voice.SampleURL),
						Role:       role,
					})
				}
			}
			if mode == "audio" {
				if vp := anchorcard.CompileCharacterVoicePrompt(card); vp != "" {
					promptBlocks = append(promptBlocks, vp)
				}
			} else {
				if cp := anchorcard.CompileCharacterPrompt(card); cp != "" {
					promptBlocks = append(promptBlocks, cp)
				}
				if mode == "video" {
					if vp := anchorcard.CompileCharacterVoicePrompt(card); vp != "" {
						promptBlocks = append(promptBlocks, vp)
					}
				}
			}
		case "product":
			card, ok := anchorcard.ProductFromNode(node)
			if !ok {
				continue
			}
			for _, img := range anchorcard.ActiveImagesFromProduct(card) {
				if img.StorageKey == "" && img.PreviewURL == "" {
					continue
				}
				out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, "image")
				out.ImageRefs = append(out.ImageRefs, agentdto.MediaRefInfo{
					StorageKey: img.StorageKey,
					URL:        nonDataMediaURL(img.PreviewURL),
					Role:       role,
				})
			}
			if pp := anchorcard.CompileProductPrompt(card); pp != "" {
				promptBlocks = append(promptBlocks, pp)
			}
		case "image", "panorama":
			out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, nodeType)
			ref := canonicalMediaRefFromNode(node, role)
			out.ImageRefs = append(out.ImageRefs, ref)
		case "video":
			out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, nodeType)
			ref := canonicalMediaRefFromNode(node, role)
			out.VideoRefs = append(out.VideoRefs, ref)
		case "audio":
			out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, nodeType)
			ref := canonicalMediaRefFromNode(node, role)
			out.AudioRefs = append(out.AudioRefs, ref)
		default:
			out.EffectiveSourceTypes = append(out.EffectiveSourceTypes, nodeType)
		}
	}
	if len(promptBlocks) > 0 {
		out.AnchorPromptBlock = strings.Join(promptBlocks, "\n\n")
	}
	return out, ""
}

// ComposePromptWithAnchorBlock 将锚点卡锁定词拼接到发往上游模型的任务 Prompt 中（绝不污染画布节点原始 composerContent）。
// 内置前缀幂等防重：若 rawPrompt 已以同一 anchorBlock 开头，直接返回原串防止重报价/重试二次翻倍拼接。
func ComposePromptWithAnchorBlock(rawPrompt, anchorBlock string) string {
	anchorBlock = strings.TrimSpace(anchorBlock)
	rawPrompt = strings.TrimSpace(rawPrompt)
	if anchorBlock == "" {
		return rawPrompt
	}
	if rawPrompt == "" {
		return anchorBlock
	}
	if strings.HasPrefix(rawPrompt, anchorBlock) {
		return rawPrompt
	}
	return anchorBlock + "\n\n" + rawPrompt
}

// BuildMediaPlaceholderMetadata 是批量新建占位节点与重试新建节点共用的唯一 metadata 构造器，
// 完整写入 composerContent、generationType、imageResolution、transparentBackground、视频 4 项扩展参数与干净 generationSpec。
func BuildMediaPlaceholderMetadata(
	mode, prompt string,
	opts map[string]any,
	selection agentdto.ModelSelection,
	nodeByID map[string]map[string]any,
	sourceIDs []string,
	hasImageSources bool,
) map[string]any {
	meta := map[string]any{
		"content":         "",
		"prompt":          prompt,
		"composerContent": prompt,
		"status":          "idle",
	}
	for _, k := range []string{"size", "aspectRatio", "quality", "imageResolution", "vquality", "audioFormat", "voice", "instructions"} {
		if val := trimmedString(opts[k]); val != "" {
			switch k {
			case "voice":
				meta["audioVoice"] = val
			case "instructions":
				meta["audioInstructions"] = val
			default:
				meta[k] = val
			}
		}
	}
	switch mode {
	case "image":
		if hasImageSources {
			meta["generationType"] = "edit"
		} else {
			meta["generationType"] = "generation"
		}
		if count, ok := specIntValue(opts, "count"); ok && count >= 1 {
			meta["count"] = count
		}
		if tb, ok := specBoolValue(opts, "transparentBackground"); ok {
			meta["transparentBackground"] = tb
		}
	case "video":
		if secs, ok := specIntValue(opts, "seconds"); ok && secs > 0 {
			meta["seconds"] = fmt.Sprintf("%d", secs)
			meta["videoSeconds"] = secs
		} else if secs, ok := specIntValue(opts, "videoSeconds"); ok && secs > 0 {
			meta["seconds"] = fmt.Sprintf("%d", secs)
			meta["videoSeconds"] = secs
		}
		if genAudio, ok := specBoolValue(opts, "generateAudio"); ok {
			meta["generateAudio"] = fmt.Sprintf("%t", genAudio)
			meta["videoGenerateAudio"] = genAudio
		} else if genAudio, ok := specBoolValue(opts, "videoGenerateAudio"); ok {
			meta["generateAudio"] = fmt.Sprintf("%t", genAudio)
			meta["videoGenerateAudio"] = genAudio
		}
		ApplyVideoExtendedOptionsToMetadata(meta, opts)
	case "audio":
		if speed, ok := specFloatValue(opts["audioSpeed"]); ok && speed > 0 {
			meta["audioSpeed"] = speed
		}
	}
	if id := strings.TrimSpace(selection.LogicalModelID); id != "" {
		meta["logicalModelId"] = id
	} else if ch, mk := strings.TrimSpace(selection.ChannelID), strings.TrimSpace(selection.ModelKey); ch != "" && mk != "" {
		meta["channelId"] = ch
		meta["model"] = mk
	}
	meta["generationSpec"] = BuildMediaGenerationSpec(mode, prompt, meta, selection, nodeByID, sourceIDs)
	return meta
}

// ApplyVideoExtendedOptionsToMetadata 将视频 4 项扩展参数（promptExtend/outputFormat/cameraFixed/returnLastFrame）规范写入节点 metadata。
func ApplyVideoExtendedOptionsToMetadata(metadata, src map[string]any) {
	if metadata == nil || src == nil {
		return
	}
	if v, ok := specBoolValue(src, "promptExtend"); ok {
		metadata["videoPromptExtend"] = v
	} else if v, ok := specBoolValue(src, "videoPromptExtend"); ok {
		metadata["videoPromptExtend"] = v
	}
	if v := strings.ToLower(trimmedString(src["outputFormat"])); v == "mp4" || v == "mov" {
		metadata["videoOutputFormat"] = v
	} else if v := strings.ToLower(trimmedString(src["videoOutputFormat"])); v == "mp4" || v == "mov" {
		metadata["videoOutputFormat"] = v
	}
	if v, ok := specBoolValue(src, "cameraFixed"); ok {
		metadata["videoCameraFixed"] = v
	} else if v, ok := specBoolValue(src, "videoCameraFixed"); ok {
		metadata["videoCameraFixed"] = v
	}
	if v, ok := specBoolValue(src, "returnLastFrame"); ok {
		metadata["videoReturnLastFrame"] = v
	} else if v, ok := specBoolValue(src, "videoReturnLastFrame"); ok {
		metadata["videoReturnLastFrame"] = v
	}
}

// BuildMediaGenerationSpec 是单条生成与批量新建共用的唯一节点 generationSpec 构造器，
// 与前端 generation-contract 完全同构：textInputMode 固定 "prompt-only"，无图锚点卡统一标为 text/source-text。
func BuildMediaGenerationSpec(
	mode, prompt string,
	metadata map[string]any,
	selection agentdto.ModelSelection,
	nodeByID map[string]map[string]any,
	sourceIDs []string,
) map[string]any {
	options := map[string]any{}
	switch mode {
	case "image":
		for _, key := range []string{"size", "aspectRatio", "quality", "imageResolution"} {
			if value := trimmedString(metadata[key]); value != "" {
				options[key] = value
			}
		}
		if value, ok := specIntValue(metadata, "count"); ok && value >= 1 {
			options["count"] = value
		}
		if value, ok := specBoolValue(metadata, "transparentBackground"); ok {
			options["transparentBackground"] = value
		}
	case "video":
		if value := trimmedString(metadata["size"]); value != "" {
			options["size"] = value
		}
		if value := trimmedString(metadata["aspectRatio"]); value != "" {
			options["aspectRatio"] = value
		}
		if value, ok := specIntValue(metadata, "videoSeconds"); ok {
			options["durationSeconds"] = value
		} else if value, ok := specIntValue(metadata, "seconds"); ok {
			options["durationSeconds"] = value
		}
		if value := trimmedString(metadata["vquality"]); value != "" {
			options["resolution"] = value
		}
		if value, ok := specBoolValue(metadata, "generateAudio"); ok {
			options["generateAudio"] = value
		} else if value, ok := specBoolValue(metadata, "videoGenerateAudio"); ok {
			options["generateAudio"] = value
		}
		if value, ok := specBoolValue(metadata, "watermark"); ok {
			options["watermark"] = value
		}
		if value, ok := specBoolValue(metadata, "videoPromptExtend"); ok {
			options["promptExtend"] = value
		}
		if value := strings.ToLower(trimmedString(metadata["videoOutputFormat"])); value == "mp4" || value == "mov" {
			options["outputFormat"] = value
		}
		if value, ok := specBoolValue(metadata, "videoCameraFixed"); ok {
			options["cameraFixed"] = value
		}
		if value, ok := specBoolValue(metadata, "videoReturnLastFrame"); ok {
			options["returnLastFrame"] = value
		}
	case "audio":
		if value := trimmedString(metadata["audioVoice"]); value != "" {
			options["voice"] = value
		}
		if value := trimmedString(metadata["audioInstructions"]); value != "" {
			options["instructions"] = value
		}
		if value := trimmedString(metadata["audioFormat"]); value != "" {
			options["format"] = value
		}
		if value := trimmedString(metadata["audioSpeed"]); value != "" {
			options["speed"] = value
		} else if speed, ok := specFloatValue(metadata["audioSpeed"]); ok && speed > 0 {
			options["speed"] = strconv.FormatFloat(speed, 'f', -1, 64)
		}
	}

	var modelSelection map[string]any
	if selection.LogicalModelID != "" {
		modelSelection = map[string]any{"kind": "logical", "logicalModelId": selection.LogicalModelID}
	} else if selection.ChannelID != "" && selection.ModelKey != "" {
		modelSelection = map[string]any{"kind": "channel", "channelId": selection.ChannelID, "modelKey": selection.ModelKey}
	} else if logical := trimmedString(metadata["logicalModelId"]); logical != "" {
		modelSelection = map[string]any{"kind": "logical", "logicalModelId": logical}
	} else if channel := trimmedString(metadata["channelId"]); channel != "" {
		if model := trimmedString(metadata["model"]); model != "" {
			modelSelection = map[string]any{"kind": "channel", "channelId": channel, "modelKey": model}
		}
	}

	bindings := make([]any, 0, len(sourceIDs))
	for index, nodeID := range sourceIDs {
		srcNode := nodeByID[nodeID]
		nodeType := ""
		if srcNode != nil {
			nodeType = strings.ToLower(trimmedString(srcNode["type"]))
		}
		mediaType := "image"
		role := "reference"
		switch nodeType {
		case "product", "character":
			if len(anchorcard.ActiveImages(srcNode)) > 0 {
				mediaType, role = "image", "reference"
			} else {
				mediaType, role = "text", "source-text"
			}
		case "image", "panorama":
			mediaType, role = "image", "reference"
		case "video":
			mediaType, role = "video", "reference"
		case "audio":
			mediaType, role = "audio", "reference"
		case "text":
			mediaType, role = "text", "source-text"
		}
		bindings = append(bindings, map[string]any{
			"id": nodeID, "nodeId": nodeID, "mediaType": mediaType, "role": role,
			"order": index, "resolution": "latest",
		})
	}
	spec := map[string]any{
		"version": 1, "mode": mode, "prompt": prompt, "options": options,
		"referenceBindings": bindings, "textInputMode": "prompt-only",
	}
	if modelSelection != nil {
		spec["modelSelection"] = modelSelection
	}
	return spec
}

func canonicalMediaRefFromNode(node map[string]any, role string) agentdto.MediaRefInfo {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		return agentdto.MediaRefInfo{Role: role}
	}
	return agentdto.MediaRefInfo{
		StorageKey: trimmedString(meta["storageKey"]),
		URL:        nonDataMediaURL(trimmedString(meta["content"])),
		MimeType:   trimmedString(meta["mimeType"]),
		Role:       role,
	}
}

func nonDataMediaURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if trimmed == "" || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") {
		return ""
	}
	return trimmed
}

func trimmedString(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func specIntValue(m map[string]any, key string) (int, bool) {
	if m == nil {
		return 0, false
	}
	switch v := m[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		return parsed, err == nil
	default:
		return 0, false
	}
}

func specBoolValue(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	switch v := m[key].(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func specFloatValue(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}
