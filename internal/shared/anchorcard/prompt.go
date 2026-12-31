package anchorcard

import (
	"fmt"
	"strings"
)

// CompileCharacterPrompt 将角色卡编译为结构化锁定提示词（与前端 compileCharacterCardPrompt 同源）。
func CompileCharacterPrompt(card CharacterCard) string {
	normalized := NormalizeCharacterCard(card)
	var activeOutfit *CharacterOutfit
	if normalized.SelectedOutfitID != "" {
		for i := range normalized.Outfits {
			if normalized.Outfits[i].ID == normalized.SelectedOutfitID {
				activeOutfit = &normalized.Outfits[i]
				break
			}
		}
	}
	if activeOutfit == nil && len(normalized.Outfits) > 0 {
		activeOutfit = &normalized.Outfits[0]
	}

	lines := make([]string, 0, 12)
	if normalized.Name != "" {
		lines = append(lines, "【角色锚点】"+normalized.Name)
	}
	if normalized.Role != "" {
		lines = append(lines, "剧情身份："+normalized.Role)
	}
	if len(normalized.Aliases) > 0 {
		lines = append(lines, "别名："+strings.Join(normalized.Aliases, "、"))
	}
	if normalized.Gender != "" {
		lines = append(lines, "性别："+normalized.Gender)
	}
	if normalized.Age != "" {
		lines = append(lines, "年龄："+normalized.Age)
	}
	if normalized.Personality != "" {
		lines = append(lines, "性格气质："+normalized.Personality)
	}
	if normalized.Appearance != "" {
		lines = append(lines, "外貌特征："+normalized.Appearance)
	}
	if normalized.BodyStyle != "" {
		lines = append(lines, "体型姿态："+normalized.BodyStyle)
	}
	effectiveClothing := normalized.Clothing
	if activeOutfit != nil && activeOutfit.Prompt != "" {
		effectiveClothing = activeOutfit.Prompt
	}
	if effectiveClothing != "" {
		if activeOutfit != nil && activeOutfit.Label != "" {
			lines = append(lines, fmt.Sprintf("当前服装（%s）：%s", activeOutfit.Label, effectiveClothing))
		} else {
			lines = append(lines, "服装造型："+effectiveClothing)
		}
	} else if activeOutfit != nil && activeOutfit.Label != "" && (len(lines) > 0 || outfitHasImage(*activeOutfit)) {
		lines = append(lines, "当前服装："+activeOutfit.Label)
	}
	if normalized.Props != "" {
		lines = append(lines, "标志道具："+normalized.Props)
	}
	if normalized.ConsistencyLock != "" {
		lines = append(lines, "一致性锁词："+normalized.ConsistencyLock)
	}
	if normalized.MultiViewPrompt != "" {
		lines = append(lines, "多视图要求："+normalized.MultiViewPrompt)
	}
	if len(lines) == 0 {
		return ""
	}
	lines = append(lines, "【一致性约束】严格保持该角色面部五官、发型气质与当前所选服装造型高度一致。")
	return strings.Join(lines, "\n")
}

// CompileCharacterVoicePrompt 将角色卡声音画像编译为独立声音参考提示词块（供视频/音频下游注入）。
func CompileCharacterVoicePrompt(card CharacterCard) string {
	normalized := NormalizeCharacterCard(card)
	parts := make([]string, 0, 3)
	if normalized.VoiceLanguage != "" {
		parts = append(parts, "语言与口音："+normalized.VoiceLanguage)
	}
	if normalized.VoiceAge != "" {
		parts = append(parts, "声音年龄感："+normalized.VoiceAge)
	}
	if normalized.VoiceTimbre != "" {
		parts = append(parts, "音色气质："+normalized.VoiceTimbre)
	}
	if len(parts) == 0 && normalized.VoiceName == "" {
		return ""
	}
	heading := "【角色声音】"
	if normalized.Name != "" {
		heading = fmt.Sprintf("【角色声音：%s】", normalized.Name)
	}
	lines := []string{heading}
	if normalized.VoiceName != "" {
		lines = append(lines, "绑定音色："+normalized.VoiceName)
	}
	lines = append(lines, parts...)
	return strings.Join(lines, "\n")
}

// CompileProductPrompt 将商品卡编译为结构化锁定提示词。
func CompileProductPrompt(card ProductCard) string {
	normalized := NormalizeProductCard(card, true)
	lines := make([]string, 0, 6)
	if normalized.Name != "" {
		lines = append(lines, "【商品锚点】"+normalized.Name)
	}
	if normalized.VisualAnchor != "" {
		lines = append(lines, "【外观视觉锚点】"+normalized.VisualAnchor)
	}
	if normalized.VerifiedSpecs != "" {
		lines = append(lines, "【已核对规格】"+normalized.VerifiedSpecs)
	}
	if len(normalized.SellingPoints) > 0 {
		lines = append(lines, "【核心卖点】"+strings.Join(normalized.SellingPoints, "；"))
	}
	if normalized.AvoidClaims != "" {
		lines = append(lines, "【禁编造约束】"+normalized.AvoidClaims)
	} else if len(lines) > 0 {
		lines = append(lines, "【禁编造约束】严格忠实于商品真实外观、材质、比例与已核对事实，严禁编造未核对参数、认证或医疗功效。")
	}
	return strings.Join(lines, "\n")
}

// BuildCharacterSummary 生成角色卡写入 metadata.content 的简洁摘要。
func BuildCharacterSummary(card CharacterCard) string {
	normalized := NormalizeCharacterCard(card)
	var activeOutfit *CharacterOutfit
	if normalized.SelectedOutfitID != "" {
		for i := range normalized.Outfits {
			if normalized.Outfits[i].ID == normalized.SelectedOutfitID {
				activeOutfit = &normalized.Outfits[i]
				break
			}
		}
	}
	if activeOutfit == nil && len(normalized.Outfits) > 0 {
		activeOutfit = &normalized.Outfits[0]
	}
	parts := make([]string, 0, 4)
	if normalized.Name != "" {
		parts = append(parts, normalized.Name)
	}
	if normalized.Role != "" {
		parts = append(parts, normalized.Role)
	}
	if activeOutfit != nil && activeOutfit.Label != "" {
		parts = append(parts, "造型："+activeOutfit.Label)
	}
	if normalized.Appearance != "" {
		parts = append(parts, normalized.Appearance)
	} else if normalized.ConsistencyLock != "" {
		parts = append(parts, normalized.ConsistencyLock)
	}
	return strings.Join(parts, " · ")
}

// BuildProductSummary 生成商品卡写入 metadata.content 的简洁摘要。
func BuildProductSummary(card ProductCard) string {
	normalized := NormalizeProductCard(card, true)
	parts := make([]string, 0, 2)
	if normalized.Name != "" {
		parts = append(parts, normalized.Name)
	}
	if normalized.VisualAnchor != "" {
		parts = append(parts, normalized.VisualAnchor)
	} else if len(normalized.SellingPoints) > 0 {
		parts = append(parts, normalized.SellingPoints[0])
	}
	return strings.Join(parts, " · ")
}

// BuildIndexEntry 从画布节点构建轻量索引条目（供 get_canvas_summary 使用）。
func BuildIndexEntry(node map[string]any) (IndexEntry, bool) {
	if node == nil {
		return IndexEntry{}, false
	}
	nodeID := strField(node, "id")
	meta, _ := node["metadata"].(map[string]any)
	sourceCardID := strField(meta, "sourceCardId")

	if card, ok := CharacterFromNode(node); ok {
		active := ActiveImagesFromCharacter(card)
		_, hasVoice := VoiceSampleFromNode(node)
		selectedLabel := ""
		for _, o := range card.Outfits {
			if o.ID == card.SelectedOutfitID {
				selectedLabel = o.Label
				break
			}
		}
		return IndexEntry{
			NodeID:           nodeID,
			Kind:             "character",
			Name:             card.Name,
			SourceCardID:     sourceCardID,
			ActiveImageCount: len(active),
			HasVoiceSample:   hasVoice,
			SelectedOutfit:   selectedLabel,
			Summary:          BuildCharacterSummary(card),
		}, true
	}
	if card, ok := ProductFromNode(node); ok {
		active := ActiveImagesFromProduct(card)
		return IndexEntry{
			NodeID:           nodeID,
			Kind:             "product",
			Name:             card.Name,
			SourceCardID:     sourceCardID,
			ActiveImageCount: len(active),
			Summary:          BuildProductSummary(card),
		}, true
	}
	return IndexEntry{}, false
}

// CharacterToMap 将角色卡结构体转换为规范的画布节点 JSON map。
func CharacterToMap(card CharacterCard) map[string]any {
	normalized := NormalizeCharacterCard(card)
	outfits := make([]any, 0, len(normalized.Outfits))
	for _, o := range normalized.Outfits {
		item := map[string]any{
			"id":    o.ID,
			"label": o.Label,
		}
		if o.StorageKey != "" {
			item["storageKey"] = o.StorageKey
		}
		if o.PreviewURL != "" {
			item["previewUrl"] = o.PreviewURL
		}
		if o.Prompt != "" {
			item["prompt"] = o.Prompt
		}
		outfits = append(outfits, item)
	}
	out := map[string]any{
		"name":    normalized.Name,
		"outfits": outfits,
	}
	putNonEmpty(out, "role", normalized.Role)
	if len(normalized.Aliases) > 0 {
		out["aliases"] = toAnySlice(normalized.Aliases)
	}
	putNonEmpty(out, "gender", normalized.Gender)
	putNonEmpty(out, "age", normalized.Age)
	putNonEmpty(out, "personality", normalized.Personality)
	putNonEmpty(out, "appearance", normalized.Appearance)
	putNonEmpty(out, "bodyStyle", normalized.BodyStyle)
	putNonEmpty(out, "clothing", normalized.Clothing)
	putNonEmpty(out, "props", normalized.Props)
	putNonEmpty(out, "consistencyLock", normalized.ConsistencyLock)
	putNonEmpty(out, "multiViewPrompt", normalized.MultiViewPrompt)
	putNonEmpty(out, "voiceLanguage", normalized.VoiceLanguage)
	putNonEmpty(out, "voiceAge", normalized.VoiceAge)
	putNonEmpty(out, "voiceTimbre", normalized.VoiceTimbre)
	putNonEmpty(out, "voiceId", normalized.VoiceID)
	putNonEmpty(out, "voiceName", normalized.VoiceName)
	putNonEmpty(out, "voiceSampleResourceKey", normalized.VoiceSampleResourceKey)
	putNonEmpty(out, "voiceSampleUrl", normalized.VoiceSampleURL)
	putNonEmpty(out, "selectedOutfitId", normalized.SelectedOutfitID)
	return out
}

// ProductToMap 将商品卡结构体转换为规范的画布节点 JSON map。
func ProductToMap(card ProductCard) map[string]any {
	normalized := NormalizeProductCard(card, true)
	images := make([]any, 0, len(normalized.Images))
	for _, img := range normalized.Images {
		item := map[string]any{
			"id":    img.ID,
			"angle": img.Angle,
		}
		if img.Label != "" {
			item["label"] = img.Label
		}
		if img.StorageKey != "" {
			item["storageKey"] = img.StorageKey
		}
		if img.PreviewURL != "" {
			item["previewUrl"] = img.PreviewURL
		}
		images = append(images, item)
	}
	out := map[string]any{
		"name":           normalized.Name,
		"sellingPoints":  toAnySlice(normalized.SellingPoints),
		"activeImageIds": toAnySlice(normalized.ActiveImageIds),
		"images":         images,
	}
	putNonEmpty(out, "visualAnchor", normalized.VisualAnchor)
	putNonEmpty(out, "verifiedSpecs", normalized.VerifiedSpecs)
	putNonEmpty(out, "avoidClaims", normalized.AvoidClaims)
	return out
}
