// 锚点卡严格写校验、封面推导、全量媒体资源提取与音色语义判定（全栈唯一权威实现）。

package anchorcard

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// ValidateCharacterCardStrict 执行角色卡写库/工具提交的严格契约校验：
// 超过条数或字符上限直接返回明确字段错误，不静默截断；通过后返回规范化副本。
func ValidateCharacterCardStrict(raw CharacterCard) (CharacterCard, error) {
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		return CharacterCard{}, fmt.Errorf("角色名称不能为空")
	}
	if err := checkMaxRunes("角色名称", name, MaxNameRunes); err != nil {
		return CharacterCard{}, err
	}
	if err := checkMaxRunes("剧情身份", strings.TrimSpace(raw.Role), MaxNameRunes); err != nil {
		return CharacterCard{}, err
	}
	if len(raw.Aliases) > MaxAliases {
		return CharacterCard{}, fmt.Errorf("角色别名最多填写 %d 个", MaxAliases)
	}
	for _, alias := range raw.Aliases {
		if err := checkMaxRunes("角色别名", strings.TrimSpace(alias), MaxAliasRunes); err != nil {
			return CharacterCard{}, err
		}
	}
	for _, pair := range []struct {
		label string
		value string
		limit int
	}{
		{"性别", raw.Gender, MaxShortMetaRunes},
		{"年龄", raw.Age, MaxShortMetaRunes},
		{"性格气质", raw.Personality, MaxMidTextRunes},
		{"外貌特征", raw.Appearance, MaxLongTextRunes},
		{"体型姿态", raw.BodyStyle, MaxMidTextRunes},
		{"服装造型", raw.Clothing, MaxMidTextRunes},
		{"标志道具", raw.Props, MaxMidTextRunes},
		{"一致性锁词", raw.ConsistencyLock, MaxMidTextRunes},
		{"多视图要求", raw.MultiViewPrompt, MaxMidTextRunes},
		{"声音语言", raw.VoiceLanguage, MaxShortMetaRunes},
		{"声音年龄感", raw.VoiceAge, MaxShortMetaRunes},
		{"音色气质", raw.VoiceTimbre, MaxShortMetaRunes},
		{"绑定音色名称", raw.VoiceName, MaxShortMetaRunes},
	} {
		if err := checkMaxRunes(pair.label, strings.TrimSpace(pair.value), pair.limit); err != nil {
			return CharacterCard{}, err
		}
	}
	if len(raw.Outfits) > MaxCharacterOutfits {
		return CharacterCard{}, fmt.Errorf("角色服装造型最多支持 %d 套", MaxCharacterOutfits)
	}
	for i, outfit := range raw.Outfits {
		if err := checkMaxRunes(fmt.Sprintf("第 %d 套服装名称", i+1), strings.TrimSpace(outfit.Label), MaxSlotLabelRunes); err != nil {
			return CharacterCard{}, err
		}
		if err := checkMaxRunes(fmt.Sprintf("第 %d 套服装描述", i+1), strings.TrimSpace(outfit.Prompt), MaxOutfitPromptRunes); err != nil {
			return CharacterCard{}, err
		}
	}
	return NormalizeCharacterCard(raw), nil
}

// ValidateProductCardStrict 执行商品卡写库/工具提交的严格契约校验：
// 超过图片/卖点数量或字符上限直接返回明确字段错误，不静默截断；通过后返回规范化副本。
func ValidateProductCardStrict(raw ProductCard, explicitActive bool) (ProductCard, error) {
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		return ProductCard{}, fmt.Errorf("商品名称不能为空")
	}
	if err := checkMaxRunes("商品名称", name, MaxNameRunes); err != nil {
		return ProductCard{}, err
	}
	if err := checkMaxRunes("外观视觉锚点", strings.TrimSpace(raw.VisualAnchor), MaxMidTextRunes); err != nil {
		return ProductCard{}, err
	}
	if err := checkMaxRunes("已核对规格", strings.TrimSpace(raw.VerifiedSpecs), MaxLongTextRunes); err != nil {
		return ProductCard{}, err
	}
	if err := checkMaxRunes("禁编造约束", strings.TrimSpace(raw.AvoidClaims), MaxMidTextRunes); err != nil {
		return ProductCard{}, err
	}
	if len(raw.SellingPoints) > MaxSellingPoints {
		return ProductCard{}, fmt.Errorf("核心卖点最多支持 %d 条", MaxSellingPoints)
	}
	for i, point := range raw.SellingPoints {
		if err := checkMaxRunes(fmt.Sprintf("第 %d 条卖点", i+1), strings.TrimSpace(point), MaxSellingPointRunes); err != nil {
			return ProductCard{}, err
		}
	}
	if len(raw.Images) > MaxProductImages {
		return ProductCard{}, fmt.Errorf("商品参考图最多支持 %d 张", MaxProductImages)
	}
	for i, img := range raw.Images {
		if err := checkMaxRunes(fmt.Sprintf("第 %d 张商品图标签", i+1), strings.TrimSpace(img.Label), MaxSlotLabelRunes); err != nil {
			return ProductCard{}, err
		}
	}
	return NormalizeProductCard(raw, explicitActive), nil
}

// DeriveCharacterCoverKey 推导角色卡唯一封面资源键：
// 优先返回 selectedOutfitId 对应服装的 storageKey，否则回退首套含 storageKey 的服装。
func DeriveCharacterCoverKey(card CharacterCard) string {
	normalized := NormalizeCharacterCard(card)
	if normalized.SelectedOutfitID != "" {
		for _, o := range normalized.Outfits {
			if o.ID == normalized.SelectedOutfitID && o.StorageKey != "" {
				return o.StorageKey
			}
		}
	}
	for _, o := range normalized.Outfits {
		if o.StorageKey != "" {
			return o.StorageKey
		}
	}
	return ""
}

// DeriveProductCoverKey 推导商品卡唯一封面资源键：
// 按 activeImageIds 首位有图 -> cutout 角度 -> front 角度 -> 首张有 storageKey 的图片顺序收敛。
func DeriveProductCoverKey(card ProductCard) string {
	normalized := NormalizeProductCard(card, true)
	byID := make(map[string]ProductImage, len(normalized.Images))
	for _, img := range normalized.Images {
		byID[img.ID] = img
	}
	for _, id := range normalized.ActiveImageIds {
		if img, ok := byID[id]; ok && img.StorageKey != "" {
			return img.StorageKey
		}
	}
	for _, angle := range []string{"cutout", "front"} {
		for _, img := range normalized.Images {
			if img.Angle == angle && img.StorageKey != "" {
				return img.StorageKey
			}
		}
	}
	for _, img := range normalized.Images {
		if img.StorageKey != "" {
			return img.StorageKey
		}
	}
	return ""
}

// CharacterReferencedResources 返回角色卡引用的全部去重图片资源 ID 与音频资源 ID。
func CharacterReferencedResources(card CharacterCard) (imageIDs []string, audioIDs []string) {
	rawImages := make([]string, 0, len(card.Outfits))
	for _, o := range card.Outfits {
		if key := strings.TrimSpace(o.StorageKey); key != "" {
			rawImages = append(rawImages, key)
		}
	}
	imageIDs = dedupeStrings(rawImages, 0)
	if voiceKey := strings.TrimSpace(card.VoiceSampleResourceKey); voiceKey != "" {
		audioIDs = []string{voiceKey}
	}
	return imageIDs, audioIDs
}

// ProductReferencedResources 返回商品卡引用的全部去重图片资源 ID。
func ProductReferencedResources(card ProductCard) []string {
	rawImages := make([]string, 0, len(card.Images))
	for _, img := range card.Images {
		if key := strings.TrimSpace(img.StorageKey); key != "" {
			rawImages = append(rawImages, key)
		}
	}
	return dedupeStrings(rawImages, 0)
}

// AllReferencedMediaResources 从画布锚点卡节点 metadata 中提取全部图片与音频资源 ID，
// 供存储引用同步、MIME 校验与画布主媒体删除守卫共用。
func AllReferencedMediaResources(nodeType string, metadata map[string]any) (imageIDs []string, audioIDs []string) {
	if metadata == nil {
		return nil, nil
	}
	switch strings.TrimSpace(nodeType) {
	case "character":
		raw, _ := metadata["characterCard"].(map[string]any)
		return CharacterReferencedResources(ParseCharacterCardFromMap(raw))
	case "product":
		raw, _ := metadata["productCard"].(map[string]any)
		return ProductReferencedResources(ParseProductCardFromMap(raw)), nil
	default:
		return nil, nil
	}
}

// HasVoiceAudioSample 判断角色卡是否具备真实音频样本资源或可访问音频样本流。
func HasVoiceAudioSample(card CharacterCard) bool {
	return strings.TrimSpace(card.VoiceSampleResourceKey) != "" || strings.TrimSpace(card.VoiceSampleURL) != ""
}

// HasVoiceProfile 判断角色卡是否具备音色设定（含音频样本、已绑音色或音色语言/年龄/音色描述）。
func HasVoiceProfile(card CharacterCard) bool {
	return HasVoiceAudioSample(card) ||
		strings.TrimSpace(card.VoiceID) != "" ||
		strings.TrimSpace(card.VoiceName) != "" ||
		strings.TrimSpace(card.VoiceLanguage) != "" ||
		strings.TrimSpace(card.VoiceAge) != "" ||
		strings.TrimSpace(card.VoiceTimbre) != ""
}

// NormalizeInternalResourceKey 将显式存储键或站内资源访问路径归一化为规范的 "resource:<id>" 形式：
//   - 若 storageKey 已以 "resource:" 开头，则裁剪空白并校验 ID 非空后返回；
//   - 若 storageKey 为空且 rawURL 为站内相对路径 "/api/resources/<id>" 或 "/api/resources/<id>/file"
//     （允许附带查询参数或片段），则提取单段资源 ID 并返回 "resource:<id>"；
//   - 其余外部链接或非法路径一律返回空字符串，避免跨站地址误判为站内资源。
func NormalizeInternalResourceKey(storageKey, rawURL string) string {
	key := strings.TrimSpace(storageKey)
	if key != "" {
		if !strings.HasPrefix(key, "resource:") {
			return ""
		}
		id := strings.TrimSpace(strings.TrimPrefix(key, "resource:"))
		if id == "" || strings.Contains(id, "/") || id == "." || id == ".." {
			return ""
		}
		return "resource:" + id
	}
	trimmedURL := strings.TrimSpace(rawURL)
	if idx := strings.IndexAny(trimmedURL, "?#"); idx >= 0 {
		trimmedURL = trimmedURL[:idx]
	}
	const prefix = "/api/resources/"
	if !strings.HasPrefix(trimmedURL, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(trimmedURL, prefix)
	rest = strings.TrimSuffix(rest, "/file")
	id := strings.TrimSpace(rest)
	if id == "" || strings.Contains(id, "/") || id == "." || id == ".." {
		return ""
	}
	return "resource:" + id
}

func checkMaxRunes(label, value string, limit int) error {
	if limit > 0 && utf8.RuneCountInString(value) > limit {
		return fmt.Errorf("%s不能超过 %d 个字符", label, limit)
	}
	return nil
}
