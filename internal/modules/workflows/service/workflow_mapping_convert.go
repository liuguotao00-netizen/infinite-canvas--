package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/shared/billingrules"
	"strconv"
	"strings"
)

func workflowDimensionPart(mode string, size string, videoQuality string, index int) string {
	if index < 0 || index > 1 {
		return ""
	}
	if dimensions, ok := workflowPixelDimensions(size); ok {
		return strconv.Itoa(dimensions[index])
	}
	if strings.EqualFold(strings.TrimSpace(mode), "video") {
		dimensions, ok := workflowVideoDimensions(size, videoQuality)
		if !ok {
			return ""
		}
		return strconv.Itoa(dimensions[index])
	}
	dimensions, ok := workflowImageDimensions(size)
	if !ok {
		return ""
	}
	return strconv.Itoa(dimensions[index])
}

func workflowPixelDimensions(value string) ([2]int, bool) {
	var result [2]int
	normalized := strings.ToLower(strings.TrimSpace(value))
	if !strings.Contains(normalized, "x") {
		return result, false
	}
	parts := strings.FieldsFunc(normalized, func(r rune) bool { return r == 'x' || r == ' ' || r == ',' })
	if len(parts) != 2 {
		return result, false
	}
	for index, part := range parts {
		parsed, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || parsed <= 0 {
			return result, false
		}
		result[index] = parsed
	}
	return result, true
}

func workflowAspectRatio(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	// RunningHub 的 ResolutionSelector 选项带有展示文案（例如
	// "9:16 (Portrait Widescreen)"），协议比较只需要比例前缀。
	if cut := strings.IndexAny(normalized, " ("); cut >= 0 {
		normalized = strings.TrimSpace(normalized[:cut])
	}
	for _, suffix := range []string{"-1k", "-2k", "-4k"} {
		if strings.HasSuffix(normalized, suffix) {
			normalized = strings.TrimSuffix(normalized, suffix)
			break
		}
	}
	if width, height, ok := workflowRatioParts(normalized); ok {
		divisor := workflowGreatestCommonDivisor(width, height)
		return fmt.Sprintf("%d:%d", width/divisor, height/divisor)
	}
	dimensions, ok := workflowPixelDimensions(normalized)
	if !ok {
		return ""
	}
	ratio := float64(dimensions[0]) / float64(dimensions[1])
	known := [][2]int{{1, 1}, {3, 2}, {2, 3}, {4, 3}, {3, 4}, {4, 5}, {5, 4}, {16, 9}, {9, 16}, {2, 1}, {1, 2}, {21, 9}}
	bestDifference := math.MaxFloat64
	best := [2]int{}
	for _, candidate := range known {
		expected := float64(candidate[0]) / float64(candidate[1])
		difference := math.Abs(ratio-expected) / expected
		if difference < bestDifference {
			bestDifference = difference
			best = candidate
		}
	}
	if bestDifference <= 0.03 {
		return fmt.Sprintf("%d:%d", best[0], best[1])
	}
	divisor := workflowGreatestCommonDivisor(dimensions[0], dimensions[1])
	return fmt.Sprintf("%d:%d", dimensions[0]/divisor, dimensions[1]/divisor)
}

func workflowAspectRatioValue(field settingsdto.WorkflowFieldMapping, value string) string {
	raw := strings.TrimSpace(value)
	if options := workflowFieldAllowedOptions(field); len(options) > 0 {
		requested := workflowAspectRatio(raw)
		for _, option := range options {
			candidate := strings.TrimSpace(workflowOptionString(option))
			if candidate != "" && strings.EqualFold(workflowAspectRatio(candidate), requested) {
				return candidate
			}
		}
		if fallback := workflowFieldConfiguredDefault(field); fallback != "" {
			return fallback
		}
		return raw
	}
	// “auto/adaptive” 是工作流的真实模式，不应被画布当前像素尺寸反推成
	// 一个并不存在的比例；宽高字段仍按工作流自身的默认值或显式尺寸处理。
	if fallback := strings.TrimSpace(workflowFieldConfiguredDefault(field)); strings.EqualFold(fallback, "auto") || strings.EqualFold(fallback, "adaptive") {
		return fallback
	}
	return workflowAspectRatio(raw)
}

func workflowFieldAllowedOptions(field settingsdto.WorkflowFieldMapping) []interface{} {
	classType := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(field.ClassType), "_", ""), "-", ""))
	fieldName := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(field.FieldName), "_", ""), "-", ""))
	if classType == "resolutionselector" && fieldName == "aspectratio" {
		// RunningHub 的工作流 API 不返回 object_info；ResolutionSelector 的完整枚举
		// 是节点协议的一部分，通用比例预设（9:16 等）不能直接提交给该节点。
		return []interface{}{
			"1:1 (Square)",
			"2:3 (Portrait Photo)",
			"3:2 (Photo)",
			"3:4 (Portrait Standard)",
			"4:3 (Standard)",
			"9:16 (Portrait Widescreen)",
			"16:9 (Widescreen)",
			"21:9 (Ultrawide)",
		}
	}
	return field.Options
}

func workflowRatioParts(value string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, heightErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	return width, height, widthErr == nil && heightErr == nil && width > 0 && height > 0
}

func workflowGreatestCommonDivisor(left int, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left <= 0 {
		return 1
	}
	return left
}

func workflowImageDimensions(value string) ([2]int, bool) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	preset := map[string][2]int{
		"1:1": {1024, 1024}, "3:2": {1536, 1024}, "2:3": {1024, 1536},
		"4:3": {1360, 1024}, "3:4": {1024, 1360}, "4:5": {1024, 1280}, "5:4": {1280, 1024},
		"16:9": {1824, 1024}, "9:16": {1024, 1824}, "2:1": {2048, 1024}, "1:2": {1024, 2048},
		"21:9": {2352, 1008}, "1:1-2k": {2048, 2048}, "16:9-2k": {2048, 1152},
		"9:16-2k": {1152, 2048}, "16:9-4k": {3840, 2160}, "9:16-4k": {2160, 3840},
	}
	if dimensions, ok := preset[normalized]; ok {
		return dimensions, true
	}
	ratio := workflowAspectRatio(normalized)
	widthRatio, heightRatio, ok := workflowRatioParts(ratio)
	if !ok {
		return [2]int{}, false
	}
	tier := "1k"
	if strings.HasSuffix(normalized, "-2k") {
		tier = "2k"
	} else if strings.HasSuffix(normalized, "-4k") {
		tier = "4k"
	}
	if tier == "1k" {
		if widthRatio >= heightRatio {
			return [2]int{workflowRoundToStep(1024*float64(widthRatio)/float64(heightRatio), 16), 1024}, true
		}
		return [2]int{1024, workflowRoundToStep(1024*float64(heightRatio)/float64(widthRatio), 16)}, true
	}
	longEdge := 2048
	if tier == "4k" {
		longEdge = 3840
	}
	if widthRatio >= heightRatio {
		return [2]int{longEdge, workflowRoundToStep(float64(longEdge)*float64(heightRatio)/float64(widthRatio), 16)}, true
	}
	return [2]int{workflowRoundToStep(float64(longEdge)*float64(widthRatio)/float64(heightRatio), 16), longEdge}, true
}

func workflowVideoDimensions(size string, quality string) ([2]int, bool) {
	ratio := workflowAspectRatio(size)
	widthRatio, heightRatio, ok := workflowRatioParts(ratio)
	shortEdge := workflowVideoResolutionPixels(quality)
	if !ok || shortEdge <= 0 {
		return [2]int{}, false
	}
	if widthRatio >= heightRatio {
		return [2]int{workflowRoundToStep(float64(shortEdge)*float64(widthRatio)/float64(heightRatio), 2), shortEdge}, true
	}
	return [2]int{shortEdge, workflowRoundToStep(float64(shortEdge)*float64(heightRatio)/float64(widthRatio), 2)}, true
}

func workflowRoundToStep(value float64, step int) int {
	if step <= 1 {
		return int(math.Round(value))
	}
	return int(math.Round(value/float64(step))) * step
}

// workflowVideoResolutionPixels 按全仓唯一视频分辨率规则 billingrules.CanonicalVideoResolution
// 推导工作流目标短边像素高度：支持 <digits>p（含纯数字）与 2k/4k，auto/default 回落 720；
// 已移除 low/medium/high 旧别名，无法识别的标记返回 0。
func workflowVideoResolutionPixels(value string) int {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	switch trimmed {
	case "auto", "default":
		return 720
	}
	canonical := strings.ToLower(billingrules.CanonicalVideoResolution(value))
	switch canonical {
	case "":
		return 0
	case "2k":
		return 1440
	case "4k":
		return 2160
	}
	if !strings.HasSuffix(canonical, "p") {
		return 0
	}
	bare := strings.TrimSuffix(canonical, "p")
	parsed, err := strconv.Atoi(bare)
	if err != nil || parsed <= 0 || strconv.Itoa(parsed) != bare {
		return 0
	}
	return parsed
}

func workflowVideoFieldValue(field settingsdto.WorkflowFieldMapping, value string, normalize func(string) string) interface{} {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	if len(field.Options) > 0 {
		requested := normalize(raw)
		for _, option := range field.Options {
			candidate := strings.TrimSpace(workflowOptionString(option))
			if candidate != "" && normalize(candidate) == requested {
				return candidate
			}
		}
		if fallback := workflowFieldConfiguredDefault(field); fallback != "" {
			for _, option := range field.Options {
				candidate := strings.TrimSpace(workflowOptionString(option))
				if candidate != "" && normalize(candidate) == normalize(fallback) {
					return candidate
				}
			}
			return fallback
		}
		return raw
	}
	if numeric := workflowNumericResolutionValue(field, raw); numeric != nil {
		return numeric
	}
	if fallback := workflowFieldConfiguredDefault(field); fallback != "" && !workflowResolutionShapeCompatible(fallback, raw) {
		return fallback
	}
	return raw
}

func normalizeWorkflowDurationToken(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, "s"), "秒")))
}

func workflowFieldConfiguredDefault(field settingsdto.WorkflowFieldMapping) string {
	value := field.FieldValue
	if value == nil {
		value = field.Value
	}
	if value == nil {
		return ""
	}
	return strings.TrimSpace(workflowOptionString(value))
}

func normalizeWorkflowResolutionToken(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, "p"), "P")))
}

func workflowNumericValue(value string) *float64 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(value, "p"), "P")), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}
	return &parsed
}

func workflowResolutionShapeCompatible(defaultValue string, requested string) bool {
	defaultNumeric := workflowNumericValue(defaultValue)
	requestedNumeric := workflowNumericValue(requested)
	if defaultNumeric != nil && requestedNumeric != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(defaultValue), strings.TrimSpace(requested))
}

func workflowNumericResolutionValue(field settingsdto.WorkflowFieldMapping, raw string) interface{} {
	parsed := workflowNumericValue(raw)
	if parsed == nil {
		return nil
	}
	min, minOK := workflowNumericBound(field.Min)
	max, maxOK := workflowNumericBound(field.Max)
	step, stepOK := workflowNumericBound(field.Step)
	if !minOK && !maxOK && !stepOK && !strings.EqualFold(strings.TrimSpace(field.FieldType), "NUMBER") {
		return nil
	}
	value := *parsed
	if minOK && value < min {
		value = min
	}
	if maxOK && value > max {
		value = max
	}
	if stepOK && step > 0 {
		anchor := min
		if !minOK {
			anchor = 0
		}
		value = anchor + math.Round((value-anchor)/step)*step
	}
	if strings.EqualFold(strings.TrimSpace(field.FieldType), "NUMBER") && math.Trunc(value) == value {
		return int64(value)
	}
	return value
}

func workflowNumericBound(value interface{}) (float64, bool) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64)
	return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
}

func workflowOptionString(value interface{}) string {
	if object, ok := value.(map[string]interface{}); ok {
		for _, key := range []string{"value", "id", "key", "label", "name"} {
			if candidate := strings.TrimSpace(fmt.Sprint(object[key])); candidate != "" && candidate != "<nil>" {
				return candidate
			}
		}
	}
	return fmt.Sprint(value)
}

func ValidateWorkflowFieldValue(field settingsdto.WorkflowFieldMapping, value any) (any, error) {
	if _, media := value.(map[string]any); media {
		return value, nil
	}
	kind := strings.ToUpper(strings.TrimSpace(field.FieldType))
	switch kind {
	case "TEXT", "STRING", "COMBO":
		if _, ok := value.(string); !ok {
			value = formatWorkflowScalar(value)
		}
	case "SELECT", "LIST":
		// 枚举类型同时兼容字符串与 JSON float64 数值选项，先保留原值类型供下方选项精确对齐。
		if num, ok := normalizeWorkflowExactInt(value); ok {
			value = num
		}
	case "BOOLEAN", "BOOL":
		if _, ok := value.(bool); !ok {
			switch strings.ToLower(strings.TrimSpace(formatWorkflowScalar(value))) {
			case "true":
				value = true
			case "false":
				value = false
			default:
				return nil, errors.New("需要布尔值")
			}
		}
	case "INTEGER", "INT":
		integer, ok := parseWorkflowExactInt(value)
		if !ok {
			return nil, errors.New("需要整数")
		}
		value = integer
	case "NUMBER", "FLOAT", "SLIDER":
		number, ok := parseWorkflowFiniteFloat(value)
		if !ok {
			return nil, errors.New("需要有效数字")
		}
		value = number
	}
	if kind == "NUMBER" || kind == "FLOAT" || kind == "INTEGER" || kind == "INT" || kind == "SLIDER" {
		number, _ := parseWorkflowFiniteFloat(value)
		minimum, hasMinimum := workflowFieldBound(field.Min, field.Options, "min", "minValue", "min_value")
		maximum, hasMaximum := workflowFieldBound(field.Max, field.Options, "max", "maxValue", "max_value")
		step, hasStep := workflowFieldBound(field.Step, field.Options, "step", "stepValue", "step_value")
		if hasMinimum && hasMaximum && minimum > maximum {
			return nil, errors.New("最小值不能大于最大值")
		}
		if hasMinimum && number < minimum || hasMaximum && number > maximum {
			return nil, errors.New("数值超出允许范围")
		}
		if hasStep && step <= 0 {
			return nil, errors.New("步长必须大于 0")
		}
		if hasStep {
			base := 0.0
			if hasMinimum {
				base = minimum
			}
			steps := (number - base) / step
			if math.Abs(steps-math.Round(steps)) > 0.000001 {
				return nil, errors.New("数值不符合步长")
			}
		}
	}
	type workflowChoice struct {
		label  string
		rawVal any
	}
	rawOptions := workflowFieldAllowedOptions(field)
	choices := make([]workflowChoice, 0, len(rawOptions))
	choiceLabels := make([]string, 0, len(rawOptions))
	for _, option := range rawOptions {
		if candidate, rawVal, ok := workflowOptionEntry(option); ok {
			choices = append(choices, workflowChoice{label: candidate, rawVal: rawVal})
			choiceLabels = append(choiceLabels, candidate)
		}
	}
	if len(choices) > 0 {
		valueText := formatWorkflowScalar(value)
		valueNum, valueIsNum := parseWorkflowFiniteFloat(value)
		isNumericKind := kind == "NUMBER" || kind == "FLOAT" || kind == "INTEGER" || kind == "INT" || kind == "SLIDER"
		isEnumKind := kind == "SELECT" || kind == "LIST" || kind == "COMBO"
		allowed := false
		for _, choice := range choices {
			matches := choice.label == valueText
			if !matches && (isNumericKind || isEnumKind) {
				optionNum, optionIsNum := parseWorkflowFiniteFloat(choice.rawVal)
				if !optionIsNum {
					optionNum, optionIsNum = parseWorkflowFiniteFloat(choice.label)
				}
				if optionIsNum && valueIsNum && optionNum == valueNum {
					matches = true
				}
			}
			if matches {
				allowed = true
				if isEnumKind {
					// 按枚举选项声明的规范形态回填（例如字符串枚举 "20" 对齐 float64(20.0)，整数枚举 20 对齐 int64(20)）。
					switch typed := choice.rawVal.(type) {
					case string:
						value = typed
					default:
						if exactInt, ok := normalizeWorkflowExactInt(choice.rawVal); ok {
							value = exactInt
						} else if choice.rawVal != nil {
							value = choice.rawVal
						}
					}
				}
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("值不在允许选项内：%v", choiceLabels)
		}
	}
	return value, nil
}

func formatWorkflowScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && math.Trunc(typed) == typed && typed >= float64(math.MinInt64) && typed < float64(math.MaxInt64) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return formatWorkflowScalar(float64(typed))
	case json.Number:
		if i, err := typed.Int64(); err == nil {
			return strconv.FormatInt(i, 10)
		}
		if f, err := typed.Float64(); err == nil {
			return formatWorkflowScalar(f)
		}
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func normalizeWorkflowExactInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && math.Trunc(typed) == typed && typed >= float64(math.MinInt64) && typed < float64(math.MaxInt64) {
			return int64(typed), true
		}
		return 0, false
	case float32:
		return normalizeWorkflowExactInt(float64(typed))
	case json.Number:
		if i, err := typed.Int64(); err == nil {
			return i, true
		}
		if f, err := typed.Float64(); err == nil {
			return normalizeWorkflowExactInt(f)
		}
		return 0, false
	default:
		return 0, false
	}
}

func parseWorkflowExactInt(value any) (int64, bool) {
	if i, ok := normalizeWorkflowExactInt(value); ok {
		return i, true
	}
	text := strings.TrimSpace(formatWorkflowScalar(value))
	if text == "" {
		return 0, false
	}
	if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
		return integer, true
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number || number < float64(math.MinInt64) || number >= float64(math.MaxInt64) {
		return 0, false
	}
	return int64(number), true
}

func parseWorkflowFiniteFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case float32:
		f := float64(typed)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		f, err := typed.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		text := strings.TrimSpace(formatWorkflowScalar(value))
		if text == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(text, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
}

func workflowOptionEntry(option any) (string, any, bool) {
	if item, ok := option.(map[string]any); ok {
		for _, key := range []string{"min", "max", "step", "minValue", "maxValue", "stepValue", "range"} {
			if _, exists := item[key]; exists {
				return "", nil, false
			}
		}
		for _, key := range []string{"value", "id", "key", "name", "label"} {
			if value, exists := item[key]; exists && value != nil {
				return formatWorkflowScalar(value), value, true
			}
		}
		return "", nil, false
	}
	if option == nil {
		return "", nil, false
	}
	return formatWorkflowScalar(option), option, true
}

func workflowFieldBound(direct any, options []any, keys ...string) (float64, bool) {
	read := func(value any) (float64, bool) {
		if value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
			return 0, false
		}
		number, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64)
		return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	}
	if value, ok := read(direct); ok {
		return value, true
	}
	for _, option := range options {
		item, ok := option.(map[string]any)
		if !ok {
			continue
		}
		rangeObject, _ := item["range"].(map[string]any)
		for _, source := range []map[string]any{item, rangeObject} {
			for _, key := range keys {
				if value, ok := read(source[key]); ok {
					return value, true
				}
			}
		}
	}
	return 0, false
}
