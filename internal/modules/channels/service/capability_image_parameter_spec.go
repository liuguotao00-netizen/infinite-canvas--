package service

import (
	"fmt"
	"log/slog"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

// CapabilitySpecWithRoutePresets 合并多线路能力画像：
//   - 图片线路含 ImageParameters 时走结构化 imageParameters 合并并按裁剪后的 options 过滤 ImageSize.Presets；
//   - 传统图片线路（无 ImageParameters 但线路含 ImageSize.Presets）同样动态合并 ImageSize 并按 options.size / options.imageResolution 过滤预设。
func CapabilitySpecWithRoutePresets(spec CapabilitySpec, routes []CapabilitySpec) CapabilitySpec {
	if NormalizeCapability(spec.Capability) == "image" {
		for _, route := range routes {
			if len(route.ImageParameters) > 0 {
				return EffectiveImageParameterSpec(spec, routes)
			}
		}
		merged := mergeCapabilityImageSize(routes)
		if merged != nil {
			result := spec
			if _, hasSize := result.Options["size"]; len(result.Options) > 0 && !hasSize {
				result.ImageSize = nil
			} else {
				result.ImageSize = filterCapabilityImageSizeByOptions(merged, result.Options)
			}
			return result
		}
	}
	return spec
}

// effectiveImageParameterSpec 将供应线路上的 imageParameters 合并进产品 Spec。
// 管理员在产品 Spec 里省略的字段从线路声明补齐；显式禁用仍保留。
func EffectiveImageParameterSpec(spec CapabilitySpec, routes []CapabilitySpec) CapabilitySpec {
	if NormalizeCapability(spec.Capability) != "image" {
		return spec
	}
	sources := map[string]protocol.ImageParameter{}
	conflicts := map[string]bool{}
	order := []string{}
	for _, route := range routes {
		for _, p := range route.ImageParameters {
			if !p.IsEnabled() {
				continue
			}
			previous, exists := sources[p.Name]
			if !exists {
				sources[p.Name] = p
				order = append(order, p.Name)
				continue
			}
			if previous.Type != p.Type {
				conflicts[p.Name] = true
				continue
			}
			previous.Pricing = previous.Pricing && p.Pricing
			if len(previous.Values) > 0 && len(p.Values) > 0 {
				for _, candidate := range p.Values {
					found := false
					for _, value := range previous.Values {
						found = found || protocol.ImageParameterValuesEqual(candidate, value)
					}
					if !found {
						previous.Values = append(previous.Values, candidate)
					}
				}
			} else if p.Min != nil && p.Max != nil && previous.Min != nil && previous.Max != nil {
				minimum, maximum := min(*p.Min, *previous.Min), max(*p.Max, *previous.Max)
				candidate := OptionConstraint{Min: &minimum, Max: &maximum, Step: previous.Step}
				if optionConstraintCovered(candidate, p.Name, routes) {
					previous.Min, previous.Max = &minimum, &maximum
				}
			}
			sources[p.Name] = previous
		}
	}
	hasContract := false
	for _, route := range routes {
		if len(route.ImageParameters) > 0 {
			hasContract = true
			break
		}
	}
	if !hasContract {
		return spec
	}
	result := spec
	result.ImageParameters = []protocol.ImageParameter{}
	result.Options = map[string]OptionConstraint{}
	for _, name := range order {
		if conflicts[name] {
			slog.Warn(fmt.Sprintf("image parameter omitted because route types conflict: %s", name))
			continue
		}
		p := sources[name]
		explicitlyDisabled := false
		known := false
		for _, previous := range spec.ImageParameters {
			if previous.Name == name {
				known = true
				if previous.Enabled != nil && !*previous.Enabled {
					explicitlyDisabled = true
				}
				break
			}
		}
		constraint, selected := spec.Options[name]
		if explicitlyDisabled || (!selected && known) {
			disabled := false
			p.Enabled = &disabled
			p.Binding, p.Models, p.Encoding = "", nil, ""
			result.ImageParameters = append(result.ImageParameters, p)
			continue
		}
		if selected {
			if len(constraint.Values) > 0 && !isWildcardOptionConstraint(constraint) {
				values := []any{}
				for _, value := range constraint.Values {
					if p.Accepts(imageParameterValue(p, value)) {
						values = append(values, imageParameterValue(p, value))
					}
				}
				if len(values) == 0 {
					continue
				}
				p.Values = values
			}
			if constraint.Min != nil && (p.Min == nil || *constraint.Min > *p.Min) {
				p.Min = constraint.Min
			}
			if constraint.Max != nil && (p.Max == nil || *constraint.Max < *p.Max) {
				p.Max = constraint.Max
			}
			if constraint.Step != nil && (p.Step == nil || *constraint.Step >= *p.Step) {
				p.Step = constraint.Step
			}
			if p.Min != nil && p.Max != nil && *p.Min > *p.Max {
				continue
			}
		}
		if p.Default != nil && !p.Accepts(p.Default) {
			p.Default = nil
			if len(p.Values) > 0 {
				p.Default = p.Values[0]
			}
		}
		p.Binding, p.Models, p.Encoding = "", nil, ""
		result.ImageParameters = append(result.ImageParameters, p)
	}
	result.Options = imageParameterConstraints(result.ImageParameters)
	if _, ok := result.Options["size"]; !ok {
		result.ImageSize = nil
	} else {
		result.ImageSize = filterCapabilityImageSizeByOptions(mergeCapabilityImageSize(routes), result.Options)
	}
	return result
}

func imageSizePresetKey(preset CapabilityImageSizePreset) string {
	return strings.ToLower(strings.TrimSpace(preset.Tier)) + ":" +
		strings.ToLower(strings.TrimSpace(preset.Ratio)) + ":" +
		strings.ToLower(strings.TrimSpace(preset.Size))
}

// filterCapabilityImageSizeByOptions 按逻辑模型裁剪后的 options.size 与 options.imageResolution 过滤 ImageSize.Presets，
// 避免裁剪掉的尺寸/清晰度档位仍残留在预设矩阵里展示给创作端。
func filterCapabilityImageSizeByOptions(imageSize *CapabilityImageSize, options map[string]OptionConstraint) *CapabilityImageSize {
	if imageSize == nil {
		return nil
	}
	copied := *imageSize
	copied.Presets = append([]CapabilityImageSizePreset(nil), imageSize.Presets...)
	if len(copied.Presets) == 0 || len(options) == 0 {
		return &copied
	}
	sizeConstraint, hasSize := options["size"]
	filterBySize := hasSize && !isWildcardOptionConstraint(sizeConstraint) && len(sizeConstraint.Values) > 0
	resConstraint, hasRes := options["imageResolution"]
	filterByRes := hasRes && !isWildcardOptionConstraint(resConstraint) && len(resConstraint.Values) > 0
	if !filterBySize && !filterByRes {
		return &copied
	}
	filtered := make([]CapabilityImageSizePreset, 0, len(copied.Presets))
	for _, preset := range copied.Presets {
		if filterBySize {
			sizeMatched := false
			if strings.TrimSpace(preset.Size) != "" && MatchOptionConstraint("size", sizeConstraint, preset.Size) {
				sizeMatched = true
			}
			if !sizeMatched && strings.TrimSpace(preset.Ratio) != "" && MatchOptionConstraint("size", sizeConstraint, preset.Ratio) {
				sizeMatched = true
			}
			if !sizeMatched {
				continue
			}
		}
		if filterByRes && strings.TrimSpace(preset.Tier) != "" {
			if !MatchOptionConstraint("imageResolution", resConstraint, preset.Tier) {
				continue
			}
		}
		filtered = append(filtered, preset)
	}
	if len(filtered) == 0 && !copied.AllowCustom {
		return nil
	}
	copied.Presets = filtered
	if strings.TrimSpace(copied.DefaultTier) != "" && len(filtered) > 0 {
		tierExists := false
		firstTier := ""
		for _, preset := range filtered {
			if t := strings.TrimSpace(preset.Tier); t != "" {
				if firstTier == "" {
					firstTier = t
				}
				if strings.EqualFold(t, strings.TrimSpace(copied.DefaultTier)) {
					tierExists = true
					break
				}
			}
		}
		if !tierExists {
			copied.DefaultTier = firstTier
		}
	}
	return &copied
}

// intersectCapabilityImageSize 计算多条图片供应线路的 ImageSize 交集，供逻辑模型交集边界预览与校验使用。
func intersectCapabilityImageSize(specs []CapabilitySpec) *CapabilityImageSize {
	if len(specs) == 0 {
		return nil
	}
	for _, spec := range specs {
		if spec.ImageSize == nil {
			return nil
		}
	}
	first := specs[0].ImageSize
	result := &CapabilityImageSize{
		Parameter:   first.Parameter,
		AllowCustom: first.AllowCustom,
		DefaultTier: first.DefaultTier,
	}
	presetSets := make([]map[string]bool, 0, len(specs)-1)
	for _, spec := range specs[1:] {
		part := spec.ImageSize
		result.AllowCustom = result.AllowCustom && part.AllowCustom
		if result.Parameter == "" {
			result.Parameter = part.Parameter
		} else if part.Parameter != "" && result.Parameter != part.Parameter {
			result.Parameter = ""
		}
		set := make(map[string]bool, len(part.Presets))
		for _, preset := range part.Presets {
			if key := imageSizePresetKey(preset); key != "::" {
				set[key] = true
			}
		}
		presetSets = append(presetSets, set)
	}
	seen := make(map[string]bool, len(first.Presets))
	common := make([]CapabilityImageSizePreset, 0, len(first.Presets))
	for _, preset := range first.Presets {
		key := imageSizePresetKey(preset)
		if key == "::" || seen[key] {
			continue
		}
		inAll := true
		for _, set := range presetSets {
			if !set[key] {
				inAll = false
				break
			}
		}
		if inAll {
			seen[key] = true
			common = append(common, preset)
		}
	}
	if len(common) == 0 && !result.AllowCustom {
		return nil
	}
	result.Presets = common
	if strings.TrimSpace(result.DefaultTier) != "" && len(common) > 0 {
		tierExists := false
		firstTier := ""
		for _, preset := range common {
			if t := strings.TrimSpace(preset.Tier); t != "" {
				if firstTier == "" {
					firstTier = t
				}
				if strings.EqualFold(t, strings.TrimSpace(result.DefaultTier)) {
					tierExists = true
					break
				}
			}
		}
		if !tierExists {
			result.DefaultTier = firstTier
		}
	}
	return result
}

func mergeCapabilityImageSize(specs []CapabilitySpec) *CapabilityImageSize {
	var result *CapabilityImageSize
	seen := map[string]bool{}
	for _, spec := range specs {
		part := spec.ImageSize
		if part == nil {
			continue
		}
		if result == nil {
			copied := *part
			copied.Presets = append([]CapabilityImageSizePreset(nil), part.Presets...)
			result = &copied
			for _, preset := range part.Presets {
				seen[imageSizePresetKey(preset)] = true
			}
			continue
		}
		if result.Parameter != "aspect_ratio" && part.Parameter == "aspect_ratio" {
			result.Parameter = "aspect_ratio"
		} else if result.Parameter == "" {
			result.Parameter = part.Parameter
		}
		if result.DefaultTier == "" && part.DefaultTier != "" {
			result.DefaultTier = part.DefaultTier
		}
		result.AllowCustom = result.AllowCustom || part.AllowCustom
		for _, preset := range part.Presets {
			key := imageSizePresetKey(preset)
			if key == "::" || seen[key] {
				continue
			}
			seen[key] = true
			result.Presets = append(result.Presets, preset)
		}
	}
	return result
}
