// Package anchorcard 提供角色卡（character）与商品卡（product）的全栈唯一权威纯域实现：
// 零 GORM、零业务模块依赖，统一服务于 users 卡库持久化、canvas 主媒体守卫与分享脱敏、
// effectiveinput 快照投影、mediainspect 看图提取以及 Agent 工具层摘要与下游提示词编译。
package anchorcard

import (
	"fmt"
	"strings"
)

const (
	// MaxCharacterOutfits 单个角色卡允许保存的最大服装造型数量，全栈唯一上限。
	MaxCharacterOutfits = 12
	// MaxProductImages 单个商品卡允许保存/参与生成的最大参考图数量，全栈唯一上限。
	MaxProductImages = 5
	// MaxSellingPoints 单个商品卡允许保存的最大核心卖点条数，全栈唯一上限。
	MaxSellingPoints = 12
	// MaxAliases 角色卡别名的最大条数，全栈唯一上限。
	MaxAliases = 10

	// 全栈统一字段字数上限（按 UTF-8 rune 计），前后端、库表校验与 Agent 工具共用。
	MaxNameRunes         = 120
	MaxAliasRunes        = 40
	MaxLongTextRunes     = 2000 // Appearance, VerifiedSpecs
	MaxMidTextRunes      = 1200 // VisualAnchor, ConsistencyLock, Clothing, Personality, BodyStyle, Props, MultiViewPrompt, AvoidClaims
	MaxOutfitPromptRunes = 800
	MaxSellingPointRunes = 300
	MaxSlotLabelRunes    = 60
	MaxShortMetaRunes    = 80 // Gender, Age, VoiceLanguage, VoiceAge, VoiceTimbre, VoiceName
)

// CharacterOutfit 描述角色卡中的单套服装造型。
type CharacterOutfit struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	StorageKey string `json:"storageKey,omitempty"`
	PreviewURL string `json:"previewUrl,omitempty"`
	Prompt     string `json:"prompt,omitempty"`
}

// CharacterCard 描述标准化后的画布角色卡结构化定义。
type CharacterCard struct {
	Name                   string            `json:"name"`
	Role                   string            `json:"role,omitempty"`
	Aliases                []string          `json:"aliases,omitempty"`
	Gender                 string            `json:"gender,omitempty"`
	Age                    string            `json:"age,omitempty"`
	Personality            string            `json:"personality,omitempty"`
	Appearance             string            `json:"appearance,omitempty"`
	BodyStyle              string            `json:"bodyStyle,omitempty"`
	Clothing               string            `json:"clothing,omitempty"`
	Props                  string            `json:"props,omitempty"`
	ConsistencyLock        string            `json:"consistencyLock,omitempty"`
	MultiViewPrompt        string            `json:"multiViewPrompt,omitempty"`
	VoiceLanguage          string            `json:"voiceLanguage,omitempty"`
	VoiceAge               string            `json:"voiceAge,omitempty"`
	VoiceTimbre            string            `json:"voiceTimbre,omitempty"`
	VoiceID                string            `json:"voiceId,omitempty"`
	VoiceName              string            `json:"voiceName,omitempty"`
	VoiceSampleResourceKey string            `json:"voiceSampleResourceKey,omitempty"`
	VoiceSampleURL         string            `json:"voiceSampleUrl,omitempty"`
	SelectedOutfitID       string            `json:"selectedOutfitId,omitempty"`
	Outfits                []CharacterOutfit `json:"outfits"`
}

// ProductImage 描述商品卡中的单张多角度实拍图或透明抠图槽位。
type ProductImage struct {
	ID         string `json:"id"`
	Angle      string `json:"angle"`
	Label      string `json:"label,omitempty"`
	StorageKey string `json:"storageKey,omitempty"`
	PreviewURL string `json:"previewUrl,omitempty"`
}

// ProductCard 描述标准化后的画布商品卡结构化定义。
type ProductCard struct {
	Name           string         `json:"name"`
	VisualAnchor   string         `json:"visualAnchor,omitempty"`
	VerifiedSpecs  string         `json:"verifiedSpecs,omitempty"`
	SellingPoints  []string       `json:"sellingPoints"`
	AvoidClaims    string         `json:"avoidClaims,omitempty"`
	ActiveImageIds []string       `json:"activeImageIds"`
	Images         []ProductImage `json:"images"`
}

// ActiveImage 表示锚点卡当前激活参与下游生成或检视的单张图片引用。
type ActiveImage struct {
	ID         string `json:"id"`
	StorageKey string `json:"storageKey,omitempty"`
	PreviewURL string `json:"previewUrl,omitempty"`
	Label      string `json:"label,omitempty"`
	Angle      string `json:"angle,omitempty"`
	IsPrimary  bool   `json:"isPrimary"`
}

// VoiceSample 表示角色卡绑定的有效声音参考样本。
type VoiceSample struct {
	VoiceID     string `json:"voiceId,omitempty"`
	VoiceName   string `json:"voiceName,omitempty"`
	ResourceKey string `json:"resourceKey,omitempty"`
	SampleURL   string `json:"sampleUrl,omitempty"`
}

// IndexEntry 是 get_canvas_summary 输出的轻量锚点卡索引条目（控制上下文 Token 占用）。
type IndexEntry struct {
	NodeID           string `json:"nodeId"`
	Kind             string `json:"kind"`
	Name             string `json:"name"`
	SourceCardID     string `json:"sourceCardId,omitempty"`
	ActiveImageCount int    `json:"activeImageCount"`
	HasVoiceSample   bool   `json:"hasVoiceSample,omitempty"`
	SelectedOutfit   string `json:"selectedOutfit,omitempty"`
	Summary          string `json:"summary,omitempty"`
}

// ProductAngleLabel 返回商品图角度对应的中文展示标签。
func ProductAngleLabel(angle string) string {
	switch strings.TrimSpace(angle) {
	case "", "front":
		return "正面"
	case "cutout":
		return "透明主体"
	case "side":
		return "侧面"
	case "back":
		return "背面"
	case "detail":
		return "细节"
	case "packaging":
		return "包装"
	case "scene":
		return "场景"
	default:
		return strings.TrimSpace(angle)
	}
}

// NormalizeProductAngle 校验并返回合法商品图角度，非法值回退为 "front"。
func NormalizeProductAngle(angle string) string {
	switch clean := strings.TrimSpace(angle); clean {
	case "cutout", "front", "side", "back", "detail", "packaging", "scene":
		return clean
	default:
		return "front"
	}
}

// ParseCharacterCardFromMap 从松散 JSON map 解析并标准化角色卡定义。
func ParseCharacterCardFromMap(raw map[string]any) CharacterCard {
	card := CharacterCard{
		Name:                   strField(raw, "name"),
		Role:                   strField(raw, "role"),
		Aliases:                cleanStringList(raw["aliases"], MaxAliases),
		Gender:                 strField(raw, "gender"),
		Age:                    strField(raw, "age"),
		Personality:            strField(raw, "personality"),
		Appearance:             strField(raw, "appearance"),
		BodyStyle:              strField(raw, "bodyStyle"),
		Clothing:               strField(raw, "clothing"),
		Props:                  strField(raw, "props"),
		ConsistencyLock:        strField(raw, "consistencyLock"),
		MultiViewPrompt:        strField(raw, "multiViewPrompt"),
		VoiceLanguage:          strField(raw, "voiceLanguage"),
		VoiceAge:               strField(raw, "voiceAge"),
		VoiceTimbre:            strField(raw, "voiceTimbre"),
		VoiceID:                strField(raw, "voiceId"),
		VoiceName:              strField(raw, "voiceName"),
		VoiceSampleResourceKey: strField(raw, "voiceSampleResourceKey"),
		VoiceSampleURL:         strField(raw, "voiceSampleUrl"),
		SelectedOutfitID:       strField(raw, "selectedOutfitId"),
	}

	usedIDs := make(map[string]struct{})
	rawOutfits, _ := raw["outfits"].([]any)
	outfits := make([]CharacterOutfit, 0, min(len(rawOutfits), MaxCharacterOutfits))
	for i, item := range rawOutfits {
		if len(outfits) >= MaxCharacterOutfits {
			break
		}
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			continue
		}
		id := strField(m, "id")
		if id == "" {
			id = fmt.Sprintf("outfit-%d", i+1)
		}
		if _, exists := usedIDs[id]; exists {
			id = fmt.Sprintf("%s-%d", id, i+1)
		}
		usedIDs[id] = struct{}{}
		label := strField(m, "label")
		if label == "" {
			label = fmt.Sprintf("造型 %d", i+1)
		}
		outfits = append(outfits, CharacterOutfit{
			ID:         id,
			Label:      label,
			StorageKey: strField(m, "storageKey"),
			PreviewURL: strField(m, "previewUrl"),
			Prompt:     strField(m, "prompt"),
		})
	}
	card.Outfits = outfits
	return NormalizeCharacterCard(card)
}

// NormalizeCharacterCard 标准化角色卡结构体（裁剪服装数、校正失效 selectedOutfitId）。
func NormalizeCharacterCard(card CharacterCard) CharacterCard {
	card.Name = strings.TrimSpace(card.Name)
	card.Role = strings.TrimSpace(card.Role)
	card.Aliases = dedupeStrings(card.Aliases, MaxAliases)
	card.Gender = strings.TrimSpace(card.Gender)
	card.Age = strings.TrimSpace(card.Age)
	card.Personality = strings.TrimSpace(card.Personality)
	card.Appearance = strings.TrimSpace(card.Appearance)
	card.BodyStyle = strings.TrimSpace(card.BodyStyle)
	card.Clothing = strings.TrimSpace(card.Clothing)
	card.Props = strings.TrimSpace(card.Props)
	card.ConsistencyLock = strings.TrimSpace(card.ConsistencyLock)
	card.MultiViewPrompt = strings.TrimSpace(card.MultiViewPrompt)
	card.VoiceLanguage = strings.TrimSpace(card.VoiceLanguage)
	card.VoiceAge = strings.TrimSpace(card.VoiceAge)
	card.VoiceTimbre = strings.TrimSpace(card.VoiceTimbre)
	card.VoiceID = strings.TrimSpace(card.VoiceID)
	card.VoiceName = strings.TrimSpace(card.VoiceName)
	card.VoiceSampleResourceKey = strings.TrimSpace(card.VoiceSampleResourceKey)
	card.VoiceSampleURL = strings.TrimSpace(card.VoiceSampleURL)
	card.SelectedOutfitID = strings.TrimSpace(card.SelectedOutfitID)

	usedIDs := make(map[string]struct{}, len(card.Outfits))
	outfits := make([]CharacterOutfit, 0, min(len(card.Outfits), MaxCharacterOutfits))
	for i, item := range card.Outfits {
		if len(outfits) >= MaxCharacterOutfits {
			break
		}
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = fmt.Sprintf("outfit-%d", i+1)
		}
		if _, exists := usedIDs[id]; exists {
			id = fmt.Sprintf("%s-%d", id, i+1)
		}
		usedIDs[id] = struct{}{}
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = fmt.Sprintf("造型 %d", i+1)
		}
		outfits = append(outfits, CharacterOutfit{
			ID:         id,
			Label:      label,
			StorageKey: strings.TrimSpace(item.StorageKey),
			PreviewURL: strings.TrimSpace(item.PreviewURL),
			Prompt:     strings.TrimSpace(item.Prompt),
		})
	}
	card.Outfits = outfits

	hasRequested := false
	if card.SelectedOutfitID != "" {
		for _, o := range outfits {
			if o.ID == card.SelectedOutfitID {
				hasRequested = true
				break
			}
		}
	}
	if !hasRequested {
		card.SelectedOutfitID = ""
		for _, o := range outfits {
			if outfitHasImage(o) {
				card.SelectedOutfitID = o.ID
				break
			}
		}
		if card.SelectedOutfitID == "" && len(outfits) > 0 {
			card.SelectedOutfitID = outfits[0].ID
		}
	}
	return card
}

// ParseProductCardFromMap 从松散 JSON map 解析并标准化商品卡定义。
func ParseProductCardFromMap(raw map[string]any) ProductCard {
	card := ProductCard{
		Name:          strField(raw, "name"),
		VisualAnchor:  strField(raw, "visualAnchor"),
		VerifiedSpecs: strField(raw, "verifiedSpecs"),
		SellingPoints: cleanStringList(raw["sellingPoints"], 0),
		AvoidClaims:   strField(raw, "avoidClaims"),
	}

	usedIDs := make(map[string]struct{})
	rawImages, _ := raw["images"].([]any)
	images := make([]ProductImage, 0, min(len(rawImages), MaxProductImages))
	for i, item := range rawImages {
		if len(images) >= MaxProductImages {
			break
		}
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			continue
		}
		id := strField(m, "id")
		if id == "" {
			id = fmt.Sprintf("img-%d", i+1)
		}
		if _, exists := usedIDs[id]; exists {
			id = fmt.Sprintf("%s-%d", id, i+1)
		}
		usedIDs[id] = struct{}{}
		images = append(images, ProductImage{
			ID:         id,
			Angle:      NormalizeProductAngle(strField(m, "angle")),
			Label:      strField(m, "label"),
			StorageKey: strField(m, "storageKey"),
			PreviewURL: strField(m, "previewUrl"),
		})
	}
	card.Images = images
	if _, hasExplicitActive := raw["activeImageIds"]; hasExplicitActive {
		card.ActiveImageIds = cleanStringList(raw["activeImageIds"], MaxProductImages)
	}
	return NormalizeProductCard(card, hasKey(raw, "activeImageIds"))
}

// NormalizeProductCard 标准化商品卡结构体（图片上限 5 张、过滤失效 activeImageIds）。
func NormalizeProductCard(card ProductCard, explicitActive bool) ProductCard {
	card.Name = strings.TrimSpace(card.Name)
	card.VisualAnchor = strings.TrimSpace(card.VisualAnchor)
	card.VerifiedSpecs = strings.TrimSpace(card.VerifiedSpecs)
	card.SellingPoints = dedupeStrings(card.SellingPoints, MaxSellingPoints)
	if card.SellingPoints == nil {
		card.SellingPoints = []string{}
	}
	card.AvoidClaims = strings.TrimSpace(card.AvoidClaims)

	usedIDs := make(map[string]struct{}, len(card.Images))
	images := make([]ProductImage, 0, min(len(card.Images), MaxProductImages))
	for i, item := range card.Images {
		if len(images) >= MaxProductImages {
			break
		}
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = fmt.Sprintf("img-%d", i+1)
		}
		if _, exists := usedIDs[id]; exists {
			id = fmt.Sprintf("%s-%d", id, i+1)
		}
		usedIDs[id] = struct{}{}
		images = append(images, ProductImage{
			ID:         id,
			Angle:      NormalizeProductAngle(item.Angle),
			Label:      strings.TrimSpace(item.Label),
			StorageKey: strings.TrimSpace(item.StorageKey),
			PreviewURL: strings.TrimSpace(item.PreviewURL),
		})
	}
	card.Images = images

	if explicitActive {
		filtered := make([]string, 0, len(card.ActiveImageIds))
		for _, id := range dedupeStrings(card.ActiveImageIds, MaxProductImages) {
			if _, ok := usedIDs[id]; ok {
				filtered = append(filtered, id)
			}
		}
		card.ActiveImageIds = filtered
	} else {
		active := make([]string, 0, len(images))
		for _, img := range images {
			if productImageHasPayload(img) {
				active = append(active, img.ID)
			}
		}
		card.ActiveImageIds = active
	}
	return card
}

// CharacterFromNode 从画布节点 map 提取标准化角色卡定义。
func CharacterFromNode(node map[string]any) (CharacterCard, bool) {
	if node == nil || strField(node, "type") != "character" {
		return CharacterCard{}, false
	}
	meta, _ := node["metadata"].(map[string]any)
	raw, _ := meta["characterCard"].(map[string]any)
	card := ParseCharacterCardFromMap(raw)
	if card.Name == "" {
		card.Name = strField(node, "title")
	}
	return card, true
}

// ProductFromNode 从画布节点 map 提取标准化商品卡定义。
func ProductFromNode(node map[string]any) (ProductCard, bool) {
	if node == nil || strField(node, "type") != "product" {
		return ProductCard{}, false
	}
	meta, _ := node["metadata"].(map[string]any)
	raw, _ := meta["productCard"].(map[string]any)
	card := ParseProductCardFromMap(raw)
	if card.Name == "" {
		card.Name = strField(node, "title")
	}
	return card, true
}

// ActiveImages 提取锚点卡节点当前激活的参考图列表，与前端 getAnchorCardActiveImages 100% 一致。
func ActiveImages(node map[string]any) []ActiveImage {
	if card, ok := CharacterFromNode(node); ok {
		return ActiveImagesFromCharacter(card)
	}
	if card, ok := ProductFromNode(node); ok {
		return ActiveImagesFromProduct(card)
	}
	return nil
}

// ActiveImagesFromCharacter 提取角色卡当前生效造型参考图（优先 selectedOutfitId，无图回退首套有图造型）。
func ActiveImagesFromCharacter(card CharacterCard) []ActiveImage {
	normalized := NormalizeCharacterCard(card)
	var active *CharacterOutfit
	if normalized.SelectedOutfitID != "" {
		for i := range normalized.Outfits {
			if normalized.Outfits[i].ID == normalized.SelectedOutfitID && outfitHasImage(normalized.Outfits[i]) {
				active = &normalized.Outfits[i]
				break
			}
		}
	}
	if active == nil {
		for i := range normalized.Outfits {
			if outfitHasImage(normalized.Outfits[i]) {
				active = &normalized.Outfits[i]
				break
			}
		}
	}
	if active == nil {
		return nil
	}
	return []ActiveImage{{
		ID:         active.ID,
		StorageKey: active.StorageKey,
		PreviewURL: active.PreviewURL,
		Label:      active.Label,
		IsPrimary:  true,
	}}
}

// ActiveImagesFromProduct 提取商品卡当前激活的多角度参考图（按 activeImageIds 排序最多 5 张，空则回退首张有图）。
func ActiveImagesFromProduct(card ProductCard) []ActiveImage {
	normalized := NormalizeProductCard(card, true)
	byID := make(map[string]ProductImage, len(normalized.Images))
	for _, img := range normalized.Images {
		byID[img.ID] = img
	}
	effective := make([]ProductImage, 0, MaxProductImages)
	for _, id := range normalized.ActiveImageIds {
		if len(effective) >= MaxProductImages {
			break
		}
		if img, ok := byID[id]; ok && productImageHasPayload(img) {
			effective = append(effective, img)
		}
	}
	if len(effective) == 0 {
		for _, img := range normalized.Images {
			if productImageHasPayload(img) {
				effective = append(effective, img)
				break
			}
		}
	}
	if len(effective) == 0 {
		return nil
	}
	out := make([]ActiveImage, 0, len(effective))
	for i, img := range effective {
		label := img.Label
		if label == "" {
			label = ProductAngleLabel(img.Angle)
		}
		out = append(out, ActiveImage{
			ID:         img.ID,
			StorageKey: img.StorageKey,
			PreviewURL: img.PreviewURL,
			Label:      label,
			Angle:      img.Angle,
			IsPrimary:  i == 0,
		})
	}
	return out
}

// PrimaryImage 返回锚点卡节点的首选主图（供 canvas_inspect_image 等单图消费场景使用）。
func PrimaryImage(node map[string]any) (ActiveImage, bool) {
	images := ActiveImages(node)
	if len(images) == 0 {
		return ActiveImage{}, false
	}
	return images[0], true
}

// PrimaryImageStorageKey 返回锚点卡节点主图的优先资源引用（优先 storageKey，其次 previewUrl）。
func PrimaryImageStorageKey(node map[string]any) string {
	img, ok := PrimaryImage(node)
	if !ok {
		return ""
	}
	if img.StorageKey != "" {
		return img.StorageKey
	}
	return img.PreviewURL
}

// VoiceSampleFromNode 提取角色卡节点绑定的声音样本（无有效音频样本时返回 false）。
func VoiceSampleFromNode(node map[string]any) (VoiceSample, bool) {
	card, ok := CharacterFromNode(node)
	if !ok {
		return VoiceSample{}, false
	}
	if card.VoiceSampleResourceKey == "" && card.VoiceSampleURL == "" {
		return VoiceSample{}, false
	}
	return VoiceSample{
		VoiceID:     card.VoiceID,
		VoiceName:   card.VoiceName,
		ResourceKey: card.VoiceSampleResourceKey,
		SampleURL:   card.VoiceSampleURL,
	}, true
}

func outfitHasImage(o CharacterOutfit) bool {
	return strings.TrimSpace(o.StorageKey) != "" || strings.TrimSpace(o.PreviewURL) != ""
}

func productImageHasPayload(img ProductImage) bool {
	return strings.TrimSpace(img.StorageKey) != "" || strings.TrimSpace(img.PreviewURL) != ""
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func hasKey(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	_, ok := m[key]
	return ok
}

func cleanStringList(raw any, maxCount int) []string {
	switch typed := raw.(type) {
	case []string:
		return dedupeStrings(typed, maxCount)
	case []any:
		list := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok {
				list = append(list, s)
			}
		}
		return dedupeStrings(list, maxCount)
	default:
		return nil
	}
}

func dedupeStrings(raw []string, maxCount int) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
		if maxCount > 0 && len(out) >= maxCount {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func putNonEmpty(m map[string]any, key, value string) {
	if value != "" {
		m[key] = value
	}
}

func toAnySlice(items []string) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}
