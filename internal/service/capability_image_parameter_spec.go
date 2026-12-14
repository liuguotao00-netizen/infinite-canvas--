package service

import (
	"log"

	"mfncanvas/internal/protocol"
)

// effectiveImageParameterSpec 将供应线路上的 imageParameters 合并进前台产品 Spec（影策读路径）。
// 管理员在产品 Spec 里省略的字段从线路声明补齐；显式禁用仍保留。
func effectiveImageParameterSpec(spec CapabilitySpec, routes []CapabilitySpec) CapabilitySpec {
	if normalizeCapability(spec.Capability) != "image" {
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
			log.Printf("image parameter omitted because route types conflict: %s", name)
			continue
		}
		p := sources[name]
		constraint, selected := spec.Options[name]
		if !selected {
			known := false
			for _, previous := range spec.ImageParameters {
				known = known || previous.Name == name
			}
			if known {
				disabled := false
				p.Enabled = &disabled
				result.ImageParameters = append(result.ImageParameters, p)
				continue
			}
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
	result.ImageSize = mergeCapabilityImageSize(routes)
	if _, ok := result.Options["size"]; !ok {
		result.ImageSize = nil
	}
	return result
}