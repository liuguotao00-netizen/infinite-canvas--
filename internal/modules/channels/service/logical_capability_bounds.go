package service

import (
	"math"
	"sort"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

// LogicalCapabilityBoundsResult 是基于供应线路能力规格推导的单一权威边界（并集与交集）。
// 后端保存校验（ValidateProductSpecWithinRoutes）与管理端预览接口（PreviewLogicalModelCapability）共用该实现。
type LogicalCapabilityBoundsResult struct {
	Capability   string         `json:"capability"`
	Union        CapabilitySpec `json:"union"`
	Intersection CapabilitySpec `json:"intersection"`
}

// LogicalCapabilityPreviewRequest 是 POST /api/admin/logical-models/capability-preview 请求体。
type LogicalCapabilityPreviewRequest struct {
	Capability  string                `json:"capability"`
	PricePolicy string                `json:"pricePolicy,omitempty"`
	BillingMode string                `json:"billingMode,omitempty"`
	Routes      []LogicalRouteRequest `json:"routes"`
}

// LogicalCapabilityPreviewRoute 是能力预览接口中单条供应线路的诊断与规格快照。
type LogicalCapabilityPreviewRoute struct {
	ChannelModelID string         `json:"channelModelId"`
	ChannelID      string         `json:"channelId,omitempty"`
	ModelKey       string         `json:"modelKey,omitempty"`
	DisplayName    string         `json:"displayName,omitempty"`
	Enabled        bool           `json:"enabled"`
	Available      bool           `json:"available"`
	BillingReady   bool           `json:"billingReady"`
	Broken         bool           `json:"broken,omitempty"`
	BrokenReason   string         `json:"brokenReason,omitempty"`
	CapabilitySpec CapabilitySpec `json:"capabilitySpec"`
}

// LogicalCapabilityPreviewResponse 是 POST /api/admin/logical-models/capability-preview 响应体。
type LogicalCapabilityPreviewResponse struct {
	Capability       string                          `json:"capability"`
	Union            CapabilitySpec                  `json:"union"`
	Intersection     CapabilitySpec                  `json:"intersection"`
	VideoDraft       *VideoDraftCapability           `json:"videoDraft,omitempty"`
	ActiveRouteCount int                             `json:"activeRouteCount"`
	TotalRouteCount  int                             `json:"totalRouteCount"`
	RouteSpecs       []LogicalCapabilityPreviewRoute `json:"routeSpecs"`
	Warnings         []string                        `json:"warnings"`
}

// LogicalCapabilityBounds 从已收紧价档的供应线路能力规格列表推导逻辑模型的权威并集与交集边界。
// 规则：
//   - 每条线路的 CapabilitySpec 应已由 ChannelModelCapabilitySpecForPolicy（含 CapabilitySpecWithPriceTiers）生成；
//   - 文本模型的 thinkingLevel 隐式支持 "off"；
//   - 图片模型复用 EffectiveImageParameterSpec 作为并集参数权威来源。
func LogicalCapabilityBounds(routes []CapabilitySpec) LogicalCapabilityBoundsResult {
	capability := ""
	for _, route := range routes {
		if normalized := NormalizeCapability(route.Capability); normalized != "" {
			capability = normalized
			break
		}
	}
	emptyUnion := CapabilitySpec{
		Version:    1,
		Capability: capability,
		Operations: []string{},
		Inputs:     map[string]InputConstraint{},
		Options:    map[string]OptionConstraint{},
	}
	emptyInter := CapabilitySpec{
		Version:    1,
		Capability: capability,
		Operations: []string{},
		Inputs:     map[string]InputConstraint{},
		Options:    map[string]OptionConstraint{},
	}
	if len(routes) == 0 {
		return LogicalCapabilityBoundsResult{
			Capability:   capability,
			Union:        emptyUnion,
			Intersection: emptyInter,
		}
	}

	normalizedRoutes := normalizeRoutesForCapabilityBounds(capability, routes)
	unionSpec := computeUnionCapabilitySpec(capability, normalizedRoutes)
	interSpec := computeIntersectionCapabilitySpec(capability, normalizedRoutes)
	return LogicalCapabilityBoundsResult{
		Capability:   capability,
		Union:        unionSpec,
		Intersection: interSpec,
	}
}

// normalizeRoutesForCapabilityBounds 统一补齐文本 thinkingLevel 隐式 "off" 语义，
// 保证 LogicalCapabilityBounds 与 ValidateProductSpecWithinRoutes 对同一组线路得出完全一致的边界。
func normalizeRoutesForCapabilityBounds(capability string, routes []CapabilitySpec) []CapabilitySpec {
	capability = NormalizeCapability(capability)
	if capability == "" {
		for _, r := range routes {
			if c := NormalizeCapability(r.Capability); c != "" {
				capability = c
				break
			}
		}
	}
	anyThinking := false
	if capability == "text" {
		for _, r := range routes {
			if c, ok := r.Options["thinkingLevel"]; ok && len(c.Values) > 0 {
				anyThinking = true
				break
			}
		}
	}
	out := make([]CapabilitySpec, len(routes))
	for i, r := range routes {
		cp := r
		cp.Capability = capability
		if cp.Version == 0 {
			cp.Version = 1
		}
		cp.Options = make(map[string]OptionConstraint, len(r.Options)+1)
		for k, v := range r.Options {
			cp.Options[k] = v
		}
		if capability == "text" && anyThinking {
			// 与前台 publicLogicalThinking 保持完全一致的真实交集口径：
			// 已声明 thinkingLevel 的线路保留其真实档位（如 always 模式不含 off，不伪造 off），
			// 未声明思考的线路视为仅支持 off。
			if c, ok := cp.Options["thinkingLevel"]; ok && len(c.Values) > 0 {
				cp.Options["thinkingLevel"] = normalizeThinkingConstraint(c)
			} else {
				cp.Options["thinkingLevel"] = OptionConstraint{Values: []any{ThinkingLevelOff}}
			}
		}
		out[i] = cp
	}
	return out
}

func normalizeThinkingConstraint(constraint OptionConstraint) OptionConstraint {
	if isWildcardOptionConstraint(constraint) {
		return constraint
	}
	seen := make(map[string]bool, len(constraint.Values))
	for _, raw := range constraint.Values {
		level := strings.ToLower(strings.TrimSpace(NormalizedScalar(raw)))
		if level != "" {
			seen[level] = true
		}
	}
	return OptionConstraint{Values: orderedThinkingValues(seen)}
}

func orderedThinkingValues(set map[string]bool) []any {
	ordered := make([]any, 0, len(set))
	used := make(map[string]bool, len(set))
	for _, level := range thinkingLevelOrder() {
		if set[level] {
			ordered = append(ordered, level)
			used[level] = true
		}
	}
	extras := make([]string, 0)
	for level := range set {
		if !used[level] {
			extras = append(extras, level)
		}
	}
	sort.Strings(extras)
	for _, extra := range extras {
		ordered = append(ordered, extra)
	}
	return ordered
}

func computeUnionCapabilitySpec(capability string, routes []CapabilitySpec) CapabilitySpec {
	spec := CapabilitySpec{
		Version:    1,
		Capability: capability,
		Operations: unionOperations(routes),
		Inputs:     unionInputs(routes),
		Options:    unionOptions(routes),
	}
	if capability == "image" {
		hasImageParams := false
		for _, r := range routes {
			if len(r.ImageParameters) > 0 {
				hasImageParams = true
				break
			}
		}
		if hasImageParams {
			reconciled := EffectiveImageParameterSpec(spec, routes)
			spec.ImageParameters = reconciled.ImageParameters
			spec.Options = reconciled.Options
			spec.ImageSize = reconciled.ImageSize
		} else {
			spec.ImageSize = filterCapabilityImageSizeByOptions(mergeCapabilityImageSize(routes), spec.Options)
		}
	}
	return spec
}

func computeIntersectionCapabilitySpec(capability string, routes []CapabilitySpec) CapabilitySpec {
	spec := CapabilitySpec{
		Version:    1,
		Capability: capability,
		Operations: intersectOperations(routes),
		Inputs:     intersectInputs(routes),
		Options:    intersectOptions(routes),
	}
	// 与前台 publicLogicalThinking 保持完全一致：当存在声明了 thinkingLevel 的文本线路但真实交集为空时，回退仅支持 off。
	if capability == "text" {
		if _, hasThinkingInter := spec.Options["thinkingLevel"]; !hasThinkingInter {
			for _, r := range routes {
				if c, ok := r.Options["thinkingLevel"]; ok && len(c.Values) > 0 {
					spec.Options["thinkingLevel"] = OptionConstraint{Values: []any{ThinkingLevelOff}}
					break
				}
			}
		}
	}
	if capability == "image" {
		hasImageParams := false
		for _, r := range routes {
			if len(r.ImageParameters) > 0 {
				hasImageParams = true
				break
			}
		}
		if hasImageParams {
			spec.ImageParameters = intersectImageParameters(routes)
			spec.Options = imageParameterConstraints(spec.ImageParameters)
		}
		if _, hasSize := spec.Options["size"]; hasSize || len(spec.Options) == 0 {
			spec.ImageSize = filterCapabilityImageSizeByOptions(intersectCapabilityImageSize(routes), spec.Options)
		}
	}
	return spec
}

func unionOperations(routes []CapabilitySpec) []string {
	seen := make(map[string]bool)
	result := make([]string, 0)
	for _, r := range routes {
		if len(r.Operations) == 0 {
			return []string{}
		}
		for _, op := range r.Operations {
			normalized := NormalizeCapabilityValue(op)
			if normalized != "" && !seen[normalized] {
				seen[normalized] = true
				result = append(result, normalized)
			}
		}
	}
	return result
}

func intersectOperations(routes []CapabilitySpec) []string {
	var common []string
	initialized := false
	for _, r := range routes {
		if len(r.Operations) == 0 {
			continue
		}
		if !initialized {
			seen := make(map[string]bool, len(r.Operations))
			for _, op := range r.Operations {
				normalized := NormalizeCapabilityValue(op)
				if normalized != "" && !seen[normalized] {
					seen[normalized] = true
					common = append(common, normalized)
				}
			}
			initialized = true
			continue
		}
		next := make([]string, 0, len(common))
		for _, op := range common {
			if ContainsCapabilityString(r.Operations, op) {
				next = append(next, op)
			}
		}
		common = next
	}
	if !initialized || common == nil {
		return []string{}
	}
	return common
}

func unionInputs(routes []CapabilitySpec) map[string]InputConstraint {
	names := make(map[string]bool)
	for _, r := range routes {
		for name := range r.Inputs {
			names[name] = true
		}
	}
	result := make(map[string]InputConstraint, len(names))
	for name := range names {
		minVal := math.MaxInt
		maxVal := 0
		for _, r := range routes {
			c, ok := r.Inputs[name]
			if !ok {
				c = InputConstraint{Min: 0, Max: 0}
			}
			if c.Min < minVal {
				minVal = c.Min
			}
			if c.Max > maxVal {
				maxVal = c.Max
			}
		}
		if minVal == math.MaxInt {
			minVal = 0
		}
		if minVal > 0 || maxVal > 0 {
			result[name] = InputConstraint{Min: minVal, Max: maxVal}
		}
	}
	return result
}

func intersectInputs(routes []CapabilitySpec) map[string]InputConstraint {
	if len(routes) == 0 {
		return map[string]InputConstraint{}
	}
	result := make(map[string]InputConstraint)
	for name, first := range routes[0].Inputs {
		minVal := first.Min
		maxVal := first.Max
		allHave := true
		for _, r := range routes[1:] {
			c, ok := r.Inputs[name]
			if !ok {
				allHave = false
				break
			}
			if c.Min > minVal {
				minVal = c.Min
			}
			if c.Max < maxVal {
				maxVal = c.Max
			}
		}
		if allHave && minVal <= maxVal && (minVal > 0 || maxVal > 0) {
			result[name] = InputConstraint{Min: minVal, Max: maxVal}
		}
	}
	return result
}

func unionOptions(routes []CapabilitySpec) map[string]OptionConstraint {
	names := make(map[string]bool)
	for _, r := range routes {
		for name := range r.Options {
			names[name] = true
		}
	}
	result := make(map[string]OptionConstraint, len(names))
	for name := range names {
		constraints := make([]OptionConstraint, 0, len(routes))
		for _, r := range routes {
			if c, ok := r.Options[name]; ok {
				constraints = append(constraints, c)
			}
		}
		if merged, ok := unionOptionConstraints(name, constraints); ok {
			result[name] = merged
		}
	}
	return result
}

func intersectOptions(routes []CapabilitySpec) map[string]OptionConstraint {
	if len(routes) == 0 {
		return map[string]OptionConstraint{}
	}
	result := make(map[string]OptionConstraint)
	for name := range routes[0].Options {
		constraints := make([]OptionConstraint, 0, len(routes))
		allHave := true
		for _, r := range routes {
			c, ok := r.Options[name]
			if !ok {
				allHave = false
				break
			}
			constraints = append(constraints, c)
		}
		if !allHave {
			continue
		}
		if merged, ok := intersectOptionConstraints(name, constraints); ok {
			result[name] = merged
		}
	}
	return result
}

func unionOptionConstraints(name string, constraints []OptionConstraint) (OptionConstraint, bool) {
	if len(constraints) == 0 {
		return OptionConstraint{}, false
	}
	for _, c := range constraints {
		if isWildcardOptionConstraint(c) {
			return OptionConstraint{Values: []any{"*"}}, true
		}
	}
	allRange := true
	for _, c := range constraints {
		if c.Min == nil || c.Max == nil || len(c.Values) > 0 {
			allRange = false
			break
		}
	}
	if allRange {
		minVal := *constraints[0].Min
		maxVal := *constraints[0].Max
		step := constraints[0].Step
		for _, c := range constraints[1:] {
			if *c.Min < minVal {
				minVal = *c.Min
			}
			if *c.Max > maxVal {
				maxVal = *c.Max
			}
			if step == nil || c.Step == nil {
				step = nil
			} else if *c.Step < *step {
				s := *c.Step
				step = &s
			}
		}
		candidate := OptionConstraint{Min: &minVal, Max: &maxVal, Step: step}
		// 与 ValidateProductSpecWithinRoutes 共用同一套区间覆盖语义：
		// 仅当合并后的区间真正被线路无空洞覆盖时才输出连续区间，绝不把非连续区间伪合并成跨空洞区间。
		if optionConstraintCoveredByList(candidate, name, constraints) {
			return candidate, true
		}
		// 非连续且可离散展开时（全部带正步长且总点数 <= 1000），展开为精确离散值并集（不含空洞）。
		if discrete, ok := expandDiscreteRangeConstraints(name, constraints); ok {
			return discrete, true
		}
		// 含无步长连续区间且存在空洞无法枚举时，返回覆盖跨度最大的单个真实连续段，避免预览产出保存会被拒的假边界。
		return largestCoveredContinuousSegment(constraints), true
	}

	seen := make(map[string]bool)
	values := make([]any, 0)
	for _, c := range constraints {
		if len(c.Values) > 0 {
			for _, v := range c.Values {
				key := canonicalOptionKey(name, v)
				if key != "" && !seen[key] {
					seen[key] = true
					values = append(values, v)
				}
			}
			continue
		}
		// 混合离散枚举与小步进数值区间时，将离散点展开进并集（最多 1000 点，避免大区间爆炸）。
		if c.Min != nil && c.Max != nil && c.Step != nil && *c.Step > 0 {
			count := int(math.Floor((*c.Max-*c.Min)/(*c.Step)+1e-9)) + 1
			if count > 0 && count <= 1000 {
				for i := 0; i < count; i++ {
					v := *c.Min + float64(i)*(*c.Step)
					key := canonicalOptionKey(name, v)
					if key != "" && !seen[key] {
						seen[key] = true
						values = append(values, v)
					}
				}
			}
		}
	}
	if len(values) == 0 {
		return OptionConstraint{}, false
	}
	if name == "thinkingLevel" {
		return OptionConstraint{Values: orderedThinkingValues(seen)}, true
	}
	return OptionConstraint{Values: values}, true
}

func intersectOptionConstraints(name string, constraints []OptionConstraint) (OptionConstraint, bool) {
	if len(constraints) == 0 {
		return OptionConstraint{}, false
	}
	nonWildcard := make([]OptionConstraint, 0, len(constraints))
	for _, c := range constraints {
		if !isWildcardOptionConstraint(c) {
			nonWildcard = append(nonWildcard, c)
		}
	}
	if len(nonWildcard) == 0 {
		return OptionConstraint{Values: []any{"*"}}, true
	}
	allRange := true
	for _, c := range nonWildcard {
		if c.Min == nil || c.Max == nil || len(c.Values) > 0 {
			allRange = false
			break
		}
	}
	if allRange {
		minVal := *nonWildcard[0].Min
		maxVal := *nonWildcard[0].Max
		step := nonWildcard[0].Step
		for _, c := range nonWildcard[1:] {
			if *c.Min > minVal {
				minVal = *c.Min
			}
			if *c.Max < maxVal {
				maxVal = *c.Max
			}
			if c.Step != nil {
				if step == nil || *c.Step > *step {
					s := *c.Step
					step = &s
				}
			}
		}
		if minVal > maxVal+1e-9 {
			return OptionConstraint{}, false
		}
		return OptionConstraint{Min: &minVal, Max: &maxVal, Step: step}, true
	}

	// 取首个枚举集合作为候选，筛选被全部约束接受的取值。
	var seed []any
	for _, c := range nonWildcard {
		if len(c.Values) > 0 {
			seed = c.Values
			break
		}
	}
	if len(seed) == 0 {
		return OptionConstraint{}, false
	}
	seen := make(map[string]bool)
	values := make([]any, 0, len(seed))
	for _, v := range seed {
		key := canonicalOptionKey(name, v)
		if key == "" || seen[key] {
			continue
		}
		supportedByAll := true
		for _, c := range nonWildcard {
			if !MatchOptionConstraint(name, c, v) {
				supportedByAll = false
				break
			}
		}
		if supportedByAll {
			seen[key] = true
			values = append(values, v)
		}
	}
	if len(values) == 0 {
		return OptionConstraint{}, false
	}
	if name == "thinkingLevel" {
		return OptionConstraint{Values: orderedThinkingValues(seen)}, true
	}
	return OptionConstraint{Values: values}, true
}

func canonicalOptionKey(name string, value any) string {
	normalized := normalizeModelRequestOption(name, value)
	return strings.ToLower(strings.TrimSpace(NormalizedScalar(normalized)))
}

func intersectImageParameters(routes []CapabilitySpec) []protocol.ImageParameter {
	structured := make([][]protocol.ImageParameter, 0, len(routes))
	for _, r := range routes {
		if len(r.ImageParameters) > 0 {
			structured = append(structured, r.ImageParameters)
		}
	}
	if len(structured) == 0 {
		return nil
	}
	firstByName := make(map[string]protocol.ImageParameter, len(structured[0]))
	order := make([]string, 0, len(structured[0]))
	for _, p := range structured[0] {
		if !p.IsEnabled() {
			continue
		}
		firstByName[p.Name] = p
		order = append(order, p.Name)
	}
	result := make([]protocol.ImageParameter, 0, len(order))
	for _, name := range order {
		acc := firstByName[name]
		valid := true
		for _, params := range structured[1:] {
			var found *protocol.ImageParameter
			for i := range params {
				if params[i].Name == name && params[i].IsEnabled() {
					found = &params[i]
					break
				}
			}
			if found == nil || found.Type != acc.Type {
				valid = false
				break
			}
			acc.Pricing = acc.Pricing && found.Pricing
			if len(acc.Values) > 0 && len(found.Values) > 0 {
				nextVals := make([]any, 0, len(acc.Values))
				for _, v := range acc.Values {
					if found.Accepts(v) {
						nextVals = append(nextVals, v)
					}
				}
				if len(nextVals) == 0 {
					valid = false
					break
				}
				acc.Values = nextVals
			} else if len(found.Values) > 0 {
				acc.Values = append([]any(nil), found.Values...)
			}
			if found.Min != nil && (acc.Min == nil || *found.Min > *acc.Min) {
				v := *found.Min
				acc.Min = &v
			}
			if found.Max != nil && (acc.Max == nil || *found.Max < *acc.Max) {
				v := *found.Max
				acc.Max = &v
			}
			if acc.Min != nil && acc.Max != nil && *acc.Min > *acc.Max {
				valid = false
				break
			}
		}
		if valid {
			if acc.Default != nil && !acc.Accepts(acc.Default) {
				acc.Default = nil
				if len(acc.Values) > 0 {
					acc.Default = acc.Values[0]
				}
			}
			acc.Binding, acc.Models, acc.Encoding = "", nil, ""
			result = append(result, acc)
		}
	}
	return result
}

// expandDiscreteRangeConstraints 将全为带正步长的小数值区间集合展开为有序去重的离散值列表（上限 1000 点）。
func expandDiscreteRangeConstraints(name string, constraints []OptionConstraint) (OptionConstraint, bool) {
	seen := make(map[string]bool)
	nums := make([]float64, 0)
	for _, c := range constraints {
		if c.Min == nil || c.Max == nil || c.Step == nil || *c.Step <= 0 {
			return OptionConstraint{}, false
		}
		count := int(math.Floor((*c.Max-*c.Min)/(*c.Step)+1e-9)) + 1
		if count <= 0 || len(nums)+count > 1000 {
			return OptionConstraint{}, false
		}
		for i := 0; i < count; i++ {
			v := *c.Min + float64(i)*(*c.Step)
			key := canonicalOptionKey(name, v)
			if key != "" && !seen[key] {
				seen[key] = true
				nums = append(nums, v)
			}
		}
	}
	if len(nums) == 0 {
		return OptionConstraint{}, false
	}
	sort.Float64s(nums)
	values := make([]any, len(nums))
	for i, n := range nums {
		values[i] = n
	}
	return OptionConstraint{Values: values}, true
}

// largestCoveredContinuousSegment 将含空洞的连续区间合并为若干不重叠连通段，返回跨度最大的真实连续段。
func largestCoveredContinuousSegment(constraints []OptionConstraint) OptionConstraint {
	type seg struct{ lo, hi float64 }
	segs := make([]seg, 0, len(constraints))
	for _, c := range constraints {
		if c.Min != nil && c.Max != nil {
			segs = append(segs, seg{lo: *c.Min, hi: *c.Max})
		}
	}
	sort.Slice(segs, func(i, j int) bool {
		if segs[i].lo != segs[j].lo {
			return segs[i].lo < segs[j].lo
		}
		return segs[i].hi < segs[j].hi
	})
	best := segs[0]
	cur := segs[0]
	for _, s := range segs[1:] {
		if s.lo <= cur.hi+1e-9 {
			if s.hi > cur.hi {
				cur.hi = s.hi
			}
		} else {
			if cur.hi-cur.lo > best.hi-best.lo {
				best = cur
			}
			cur = s
		}
	}
	if cur.hi-cur.lo > best.hi-best.lo {
		best = cur
	}
	lo, hi := best.lo, best.hi
	return OptionConstraint{Min: &lo, Max: &hi}
}
