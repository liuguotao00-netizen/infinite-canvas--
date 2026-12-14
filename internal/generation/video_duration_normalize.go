package generation

import (
	"sort"
	"strings"
)

// NormalizeVideoDurationConfig 整包规范化视频时长合同（影策同构）。
// 始终写出完整的 selection + 对应字段；enum 清空 range 字段，range 清空 values。
// 禁止留下 selection="" 的半截 duration。
func NormalizeVideoDurationConfig(input VideoDurationConfig) VideoDurationConfig {
	selection := strings.TrimSpace(input.Selection)
	if selection != "range" && selection != "enum" {
		if len(input.Values) > 0 {
			selection = "enum"
		} else {
			selection = "range"
		}
	}
	fallbackDefault := input.Default
	if fallbackDefault < 1 {
		fallbackDefault = 5
	}
	if selection == "enum" {
		values := make([]int, 0, len(input.Values))
		seen := map[int]bool{}
		for _, item := range input.Values {
			if item < 1 || item > 3600 || seen[item] {
				continue
			}
			seen[item] = true
			values = append(values, item)
		}
		if len(values) == 0 {
			values = []int{fallbackDefault}
		}
		sort.Ints(values)
		defaultValue := fallbackDefault
		if !containsInt(values, defaultValue) {
			defaultValue = values[0]
		}
		return VideoDurationConfig{Selection: "enum", Values: values, Default: defaultValue}
	}

	min := input.Min
	if min < 1 {
		min = 1
	}
	max := input.Max
	if max < min {
		max = min
		if max < 15 {
			max = 15
		}
	}
	if max > 3600 {
		max = 3600
	}
	step := input.Step
	if step < 1 {
		step = 1
	}
	defaultValue := fallbackDefault
	if defaultValue < min || defaultValue > max || (defaultValue-min)%step != 0 {
		defaultValue = min
	}
	return VideoDurationConfig{Selection: "range", Min: min, Max: max, Step: step, Default: defaultValue}
}

// NormalizeVideoCapabilityContract 保存/解析前整包规范化视频合同关键字段。
func NormalizeVideoCapabilityContract(video *VideoCapabilityConfig) {
	if video == nil {
		return
	}
	video.Duration = NormalizeVideoDurationConfig(video.Duration)
	normalizeVideoScreenDefaults(video)
	normalizeVideoOperations(video)
}

// normalizeVideoScreenDefaults 整包对齐 ratios/resolutions 与 default*，禁止列表清空后残留默认值。
func normalizeVideoScreenDefaults(video *VideoCapabilityConfig) {
	ratios := make([]string, 0, len(video.Ratios))
	seenRatio := map[string]bool{}
	for _, item := range video.Ratios {
		name := strings.TrimSpace(item)
		if name == "" || seenRatio[name] {
			continue
		}
		seenRatio[name] = true
		ratios = append(ratios, name)
	}
	video.Ratios = ratios
	defaultRatio := strings.TrimSpace(video.DefaultRatio)
	if len(ratios) == 0 {
		video.DefaultRatio = ""
	} else if defaultRatio == "" || !containsCapabilityString(ratios, defaultRatio) {
		video.DefaultRatio = ratios[0]
	} else {
		video.DefaultRatio = defaultRatio
	}

	resolutions := make([]string, 0, len(video.Resolutions))
	seenRes := map[string]bool{}
	for _, item := range video.Resolutions {
		name := strings.TrimSpace(item)
		if name == "" || seenRes[name] {
			continue
		}
		seenRes[name] = true
		resolutions = append(resolutions, name)
	}
	video.Resolutions = resolutions
	defaultResolution := strings.TrimSpace(video.DefaultResolution)
	if len(resolutions) == 0 {
		video.DefaultResolution = ""
	} else if defaultResolution == "" || !containsCapabilityString(resolutions, defaultResolution) {
		video.DefaultResolution = resolutions[0]
	} else {
		video.DefaultResolution = defaultResolution
	}
}

func normalizeVideoOperations(video *VideoCapabilityConfig) {
	ops := make([]string, 0, len(video.Operations))
	seen := map[string]bool{}
	for _, operation := range video.Operations {
		name := strings.TrimSpace(operation)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		ops = append(ops, name)
	}
	if len(ops) == 0 && len(video.ModeLimits) > 0 {
		for operation := range video.ModeLimits {
			name := strings.TrimSpace(operation)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			ops = append(ops, name)
		}
		sort.Strings(ops)
	}
	// 不臆造 operations：无 ModeLimits 可回填时保持空，交给 Validate fail-closed（影策同构）。
	video.Operations = ops
	if len(ops) == 0 {
		video.DefaultOperation = ""
		return
	}
	defaultOp := strings.TrimSpace(video.DefaultOperation)
	if defaultOp == "" || !containsCapabilityString(ops, defaultOp) {
		video.DefaultOperation = ops[0]
	} else {
		video.DefaultOperation = defaultOp
	}
}

func containsInt(values []int, want int) bool {
	for _, item := range values {
		if item == want {
			return true
		}
	}
	return false
}
