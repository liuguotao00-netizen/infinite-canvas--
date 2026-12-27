// 逻辑模型的产品规格覆盖校验：前台逻辑模型承诺的能力（输入、选项、取值范围）
// 必须被至少一条可用路由覆盖，否则保存时拒绝，避免用户选了一个实际无法执行的规格。

package service

import (
	"fmt"
	"math"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

// ValidateProductSpecWithinRoutes 强校验逻辑模型对外暴露的 capabilitySpec 必须是所选路由能力的合法子集，
// 与 LogicalCapabilityBounds 共用同一套线路归一化与边界语义（含视频价档收紧与文本 thinkingLevel 隐式 "off"），
// 超范围时明确返回 400 并指出越界项及越界取值，防止用户选到无路由可执行的规格。
func ValidateProductSpecWithinRoutes(product CapabilitySpec, routeSpecs []CapabilitySpec) error {
	productCap := NormalizeCapability(product.Capability)
	for _, routeSpec := range routeSpecs {
		if NormalizeCapability(routeSpec.Capability) != productCap {
			return kernel.BadRequest("供应线路能力类型与前台模型不一致")
		}
	}
	normalizedRoutes := normalizeRoutesForCapabilityBounds(productCap, routeSpecs)
	bounds := LogicalCapabilityBounds(normalizedRoutes)
	if len(product.Operations) == 0 {
		unrestricted := false
		for _, routeSpec := range normalizedRoutes {
			if len(routeSpec.Operations) == 0 {
				unrestricted = true
				break
			}
		}
		if !unrestricted {
			return kernel.BadRequest("创作端生成方式必须从供应线路支持的选项中选择")
		}
	} else {
		for _, operation := range product.Operations {
			supported := false
			for _, routeSpec := range normalizedRoutes {
				if len(routeSpec.Operations) == 0 || ContainsCapabilityString(routeSpec.Operations, operation) {
					supported = true
					break
				}
			}
			if !supported {
				return kernel.BadRequest(fmt.Sprintf("创作端生成方式「%s」不受任何供应线路支持", operation))
			}
		}
	}
	for name, constraint := range product.Inputs {
		if !inputConstraintCovered(constraint, name, normalizedRoutes) {
			return kernel.BadRequest(fmt.Sprintf("创作端输入「%s (%s)」范围 %d-%d 超出供应线路能力", CapabilityInputLabel(name), name, constraint.Min, constraint.Max))
		}
	}
	anyRouteThinking := false
	if productCap == "text" {
		for _, r := range routeSpecs {
			if c, ok := r.Options["thinkingLevel"]; ok && len(c.Values) > 0 {
				anyRouteThinking = true
				break
			}
		}
	}
	for name, constraint := range product.Options {
		// 文本模型当所有线路均未声明 thinkingLevel 时，隐式支持仅选 "off"；
		// 若线路已声明真实 thinkingLevel 档位（如 always 模式不含 off），则严格按线路声明校验。
		if productCap == "text" && name == "thinkingLevel" && !anyRouteThinking && len(constraint.Values) > 0 {
			onlyOff := true
			for _, v := range constraint.Values {
				if strings.ToLower(strings.TrimSpace(NormalizedScalar(v))) != ThinkingLevelOff {
					onlyOff = false
					break
				}
			}
			if onlyOff {
				continue
			}
		}
		if detail := optionConstraintViolationDetail(constraint, name, normalizedRoutes); detail != "" {
			return kernel.BadRequest(fmt.Sprintf("创作端参数「%s (%s)」超出供应线路能力：%s", CapabilityOptionLabel(name), name, detail))
		}
	}
	if productCap == "image" && len(product.ImageParameters) > 0 && len(bounds.Union.ImageParameters) > 0 {
		routeParamNames := make(map[string]bool, len(bounds.Union.ImageParameters))
		for _, p := range bounds.Union.ImageParameters {
			if p.IsEnabled() && strings.TrimSpace(p.Name) != "" {
				routeParamNames[strings.TrimSpace(p.Name)] = true
			}
		}
		paramConstraints := imageParameterConstraints(product.ImageParameters)
		for _, p := range product.ImageParameters {
			if !p.IsEnabled() {
				continue
			}
			name := strings.TrimSpace(p.Name)
			if name == "" {
				continue
			}
			if !routeParamNames[name] {
				return kernel.BadRequest(fmt.Sprintf("创作端图片参数「%s」不受任何供应线路支持", name))
			}
			if constraint, ok := paramConstraints[name]; ok {
				if detail := optionConstraintViolationDetail(constraint, name, normalizedRoutes); detail != "" {
					return kernel.BadRequest(fmt.Sprintf("创作端图片参数「%s」超出供应线路能力：%s", name, detail))
				}
			}
		}
	}
	return nil
}

// optionConstraintViolationDetail 返回越界参数的具体说明；合法覆盖时返回空字符串。
func optionConstraintViolationDetail(candidate OptionConstraint, name string, routeSpecs []CapabilitySpec) string {
	routeConstraints := make([]OptionConstraint, 0, len(routeSpecs))
	for _, routeSpec := range routeSpecs {
		if constraint, exists := routeSpec.Options[name]; exists {
			routeConstraints = append(routeConstraints, constraint)
		}
	}
	if len(routeConstraints) == 0 {
		return "所选供应线路均不支持该参数"
	}
	for _, routeConstraint := range routeConstraints {
		if isWildcardOptionConstraint(routeConstraint) {
			return ""
		}
	}
	if len(candidate.Values) > 0 {
		unsupported := make([]string, 0)
		for _, value := range candidate.Values {
			if !optionValueSupported(name, value, routeConstraints) {
				unsupported = append(unsupported, fmt.Sprint(value))
			}
		}
		if len(unsupported) > 0 {
			return "包含不支持的取值 " + strings.Join(unsupported, "、")
		}
		return ""
	}
	if !optionConstraintCovered(candidate, name, routeSpecs) {
		if candidate.Min != nil && candidate.Max != nil {
			return fmt.Sprintf("范围 %v-%v 超出线路支持区间", *candidate.Min, *candidate.Max)
		}
		return "范围定义超出线路支持区间"
	}
	return ""
}

func inputConstraintCovered(candidate InputConstraint, name string, routeSpecs []CapabilitySpec) bool {
	next := candidate.Min
	for next <= candidate.Max {
		coveredUntil := next - 1
		for _, routeSpec := range routeSpecs {
			constraint, exists := routeSpec.Inputs[name]
			if !exists {
				constraint = InputConstraint{Min: 0, Max: 0}
			}
			if constraint.Min <= next && constraint.Max >= next && constraint.Max > coveredUntil {
				coveredUntil = constraint.Max
			}
		}
		if coveredUntil < next {
			return false
		}
		next = coveredUntil + 1
	}
	return true
}

func optionConstraintCovered(candidate OptionConstraint, name string, routeSpecs []CapabilitySpec) bool {
	routeConstraints := make([]OptionConstraint, 0, len(routeSpecs))
	for _, routeSpec := range routeSpecs {
		if constraint, exists := routeSpec.Options[name]; exists {
			routeConstraints = append(routeConstraints, constraint)
		}
	}
	return optionConstraintCoveredByList(candidate, name, routeConstraints)
}

// optionConstraintCoveredByList 判定候选选项约束是否被给定线路约束集合完整覆盖（无空洞）；
// 由保存校验（ValidateProductSpecWithinRoutes）与能力预览（unionOptionConstraints）共用，确保区间语义 100% 一致。
func optionConstraintCoveredByList(candidate OptionConstraint, name string, routeConstraints []OptionConstraint) bool {
	if len(routeConstraints) == 0 {
		return false
	}
	for _, routeConstraint := range routeConstraints {
		if isWildcardOptionConstraint(routeConstraint) {
			return true
		}
	}
	if len(candidate.Values) > 0 {
		for _, value := range candidate.Values {
			if !optionValueSupported(name, value, routeConstraints) {
				return false
			}
		}
		return true
	}
	if candidate.Min == nil || candidate.Max == nil {
		return false
	}
	if math.Abs(*candidate.Max-*candidate.Min) < 1e-9 {
		return optionValueSupported(name, *candidate.Min, routeConstraints)
	}
	if candidate.Step == nil {
		return continuousOptionRangeCovered(*candidate.Min, *candidate.Max, routeConstraints)
	}
	step := *candidate.Step
	count := int(math.Floor((*candidate.Max-*candidate.Min)/step+1e-9)) + 1
	if count <= 10000 {
		for index := 0; index < count; index++ {
			value := *candidate.Min + float64(index)*step
			if !optionValueSupported(name, value, routeConstraints) {
				return false
			}
		}
		return true
	}
	// 超大离散范围不逐点展开；只有单条连续范围或步长完全兼容的线路才能作为可靠来源。
	for _, routeConstraint := range routeConstraints {
		if routeConstraint.Min == nil || routeConstraint.Max == nil || *routeConstraint.Min > *candidate.Min || *routeConstraint.Max < *candidate.Max {
			continue
		}
		if routeConstraint.Step == nil {
			return true
		}
		startSteps := (*candidate.Min - *routeConstraint.Min) / *routeConstraint.Step
		stepRatio := step / *routeConstraint.Step
		if math.Abs(startSteps-math.Round(startSteps)) < 1e-9 && math.Abs(stepRatio-math.Round(stepRatio)) < 1e-9 {
			return true
		}
	}
	return false
}

func optionValueSupported(name string, value any, constraints []OptionConstraint) bool {
	for _, constraint := range constraints {
		if isWildcardOptionConstraint(constraint) {
			return true
		}
		if MatchOptionConstraint(name, constraint, value) {
			return true
		}
	}
	return false
}

func isWildcardOptionConstraint(constraint OptionConstraint) bool {
	for _, value := range constraint.Values {
		if NormalizedScalar(value) == "*" {
			return true
		}
	}
	return false
}

func continuousOptionRangeCovered(minimum float64, maximum float64, constraints []OptionConstraint) bool {
	next := minimum
	for next <= maximum+1e-9 {
		coveredUntil := next
		advanced := false
		for _, constraint := range constraints {
			if constraint.Min == nil || constraint.Max == nil || constraint.Step != nil {
				continue
			}
			if *constraint.Min <= next+1e-9 && *constraint.Max >= next-1e-9 && *constraint.Max > coveredUntil {
				coveredUntil = *constraint.Max
				advanced = true
			}
		}
		if coveredUntil >= maximum-1e-9 {
			return true
		}
		if !advanced {
			return false
		}
		next = coveredUntil
	}
	return true
}

func anyValues(values []string) OptionConstraint {
	result := make([]any, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return OptionConstraint{Values: result}
}

func boolValues(supportsTrue bool) OptionConstraint {
	values := []any{false}
	if supportsTrue {
		values = append(values, true)
	}
	return OptionConstraint{Values: values}
}

func numericRange(minimum float64, maximum float64, step float64) OptionConstraint {
	return OptionConstraint{Min: &minimum, Max: &maximum, Step: &step}
}
