// 锚点卡公开分享脱敏投影器（全栈唯一实现）：
// 剥离关联个人资产库标识 sourceCardId 与全部嵌套私有 storageKey / voiceSampleResourceKey，
// 并经由调用方提供的公开访问解析器将预览 URL 重写为安全分享地址。

package anchorcard

import "strings"

// SanitizeCardMetadataForPublicShare 就地脱敏 character / product 节点的 metadata：
// - 删除 sourceCardId，避免泄露作者私有卡库 ID；
// - 清除每套服装 storageKey、角色 voiceSampleResourceKey 与每张商品图 storageKey；
// - 通过 resolveShareURL(storageKey, previewURL) 将图片/音频预览链接投影为公开只读链接。
func SanitizeCardMetadataForPublicShare(nodeType string, metadata map[string]any, resolveShareURL func(storageKey, previewURL string) string) {
	if metadata == nil {
		return
	}
	delete(metadata, "sourceCardId")
	resolve := func(storageKey, previewURL string) string {
		if resolveShareURL == nil {
			return strings.TrimSpace(previewURL)
		}
		return strings.TrimSpace(resolveShareURL(strings.TrimSpace(storageKey), strings.TrimSpace(previewURL)))
	}

	switch strings.TrimSpace(nodeType) {
	case "character":
		raw, ok := metadata["characterCard"].(map[string]any)
		if !ok || raw == nil {
			return
		}
		voiceKey := strField(raw, "voiceSampleResourceKey")
		voiceURL := strField(raw, "voiceSampleUrl")
		delete(raw, "voiceSampleResourceKey")
		if resolved := resolve(voiceKey, voiceURL); resolved != "" {
			raw["voiceSampleUrl"] = resolved
		} else {
			delete(raw, "voiceSampleUrl")
		}
		if outfits, ok := raw["outfits"].([]any); ok {
			for _, item := range outfits {
				outfit, ok := item.(map[string]any)
				if !ok || outfit == nil {
					continue
				}
				storageKey := strField(outfit, "storageKey")
				previewURL := strField(outfit, "previewUrl")
				delete(outfit, "storageKey")
				if resolved := resolve(storageKey, previewURL); resolved != "" {
					outfit["previewUrl"] = resolved
				} else {
					delete(outfit, "previewUrl")
				}
			}
		}
	case "product":
		raw, ok := metadata["productCard"].(map[string]any)
		if !ok || raw == nil {
			return
		}
		if images, ok := raw["images"].([]any); ok {
			for _, item := range images {
				img, ok := item.(map[string]any)
				if !ok || img == nil {
					continue
				}
				storageKey := strField(img, "storageKey")
				previewURL := strField(img, "previewUrl")
				delete(img, "storageKey")
				if resolved := resolve(storageKey, previewURL); resolved != "" {
					img["previewUrl"] = resolved
				} else {
					delete(img, "previewUrl")
				}
			}
		}
	}
}
