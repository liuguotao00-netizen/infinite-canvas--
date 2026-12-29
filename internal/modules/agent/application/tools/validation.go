package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"mfncanvas/internal/modules/agent/toolcatalog"
)

// ValidationIssue 是跨 Go/Pi/Codex/MCP 一致的结构化参数错误字段。
type ValidationIssue struct {
	Field            string         `json:"field"`
	Issue            string         `json:"issue"`
	Expected         string         `json:"expected,omitempty"`
	Guidance         string         `json:"guidance,omitempty"`
	ExampleArguments map[string]any `json:"exampleArguments,omitempty"`
}

// ValidationError 携带工具名与全部错误位置；Error() 保持可读，适配层转结构化结果。
type ValidationError struct {
	Tool     string
	Field    string
	Issue    string
	Expected string
	Guidance string
	Message  string
	Issues   []ValidationIssue
}

func (e *ValidationError) Error() string {
	if e == nil {
		return ""
	}
	if strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	if e.Field != "" {
		return e.Field + " " + e.Issue
	}
	return e.Issue
}

func (e *ValidationError) Result(code string) map[string]any {
	result := map[string]any{
		"ok": false, "code": code, "message": e.Error(),
		"reason": "invalid_tool_arguments", "taskSubmitted": false,
		"errorClass": "invalid_arguments", "errorClassLabel": "参数错误",
		"retryable": false, "requiredAction": "fix_arguments",
	}
	if e.Field != "" {
		result["field"] = e.Field
	}
	if e.Issue != "" {
		result["issue"] = e.Issue
	}
	if e.Expected != "" {
		result["expected"] = e.Expected
	}
	if e.Guidance != "" {
		result["guidance"] = e.Guidance
	}
	if e.Issues != nil && len(e.Issues) > 0 {
		if e.Issues[0].ExampleArguments != nil {
			result["exampleArguments"] = e.Issues[0].ExampleArguments
		}
		issues := make([]map[string]any, 0, len(e.Issues))
		for _, item := range e.Issues {
			issues = append(issues, map[string]any{
				"field": item.Field, "issue": item.Issue, "expected": item.Expected, "guidance": item.Guidance,
			})
		}
		result["issues"] = issues
	}
	return result
}

func newIssue(field, issue, expected, guidance string) ValidationIssue {
	return ValidationIssue{Field: field, Issue: issue, Expected: expected, Guidance: guidance}
}

func issueError(tool string, issues []ValidationIssue) *ValidationError {
	if len(issues) == 0 {
		return nil
	}
	first := issues[0]
	message := ""
	if first.Field != "" {
		message = first.Field + "：" + issueText(first)
	} else {
		message = issueText(first)
	}
	return &ValidationError{
		Tool: tool, Field: first.Field, Issue: first.Issue, Expected: first.Expected,
		Guidance: first.Guidance, Message: message, Issues: issues,
	}
}

func issueText(issue ValidationIssue) string {
	switch issue.Issue {
	case "missing_required":
		return "缺少必填参数"
	case "unknown_property":
		return "包含不支持的参数"
	case "invalid_type":
		return "类型错误" + expectedSuffix(issue.Expected)
	case "invalid_enum":
		return "取值不在允许范围" + expectedSuffix(issue.Expected)
	case "too_few_items":
		return "数量低于下限" + expectedSuffix(issue.Expected)
	case "too_many_items":
		return "数量超过上限" + expectedSuffix(issue.Expected)
	case "too_short":
		return "长度不足" + expectedSuffix(issue.Expected)
	case "too_long":
		return "长度超过上限" + expectedSuffix(issue.Expected)
	case "invalid_pattern":
		return "格式不符合要求" + expectedSuffix(issue.Expected)
	case "invalid_value":
		return "取值不符合约束" + expectedSuffix(issue.Expected)
	case "invalid_ref_usage":
		return "批量引用写法错误" + expectedSuffix(issue.Expected)
	case "invalid_reference":
		return "引用了不存在的中间结果" + expectedSuffix(issue.Expected)
	case "forward_reference":
		return "批量引用不能引用后续动作" + expectedSuffix(issue.Expected)
	case "duplicate_reference":
		return "批量动作 ref 重复"
	default:
		return issue.Issue + expectedSuffix(issue.Expected)
	}
}

func expectedSuffix(expected string) string {
	if strings.TrimSpace(expected) == "" {
		return ""
	}
	return "（期望：" + expected + "）"
}

// ValidateArguments 以 toolcatalog JSON Schema 为唯一契约源做严格结构化校验。
func ValidateArguments(name string, args map[string]any) error {
	if err := ValidateArgumentsAt(name, args, ""); err != nil {
		return err
	}
	return nil
}

func ValidateArgumentsAt(name string, args map[string]any, basePath string) *ValidationError {
	toolName := strings.TrimSpace(name)
	def, ok := toolcatalog.Lookup(toolName)
	if !ok {
		return issueError(toolName, []ValidationIssue{newIssue(basePath, "unsupported_tool", "目录中声明的工具", "只能调用工具目录中的工具")})
	}
	if args == nil {
		args = map[string]any{}
	}
	var issues []ValidationIssue
	validateSchemaValue(def.InputSchema, args, basePath, &issues)
	if len(issues) > 0 {
		return issueError(toolName, issues)
	}
	return nil
}

func joinField(base, key string) string {
	if base == "" {
		return key
	}
	if key == "" {
		return base
	}
	return base + "." + key
}

func validateSchemaValue(schema map[string]any, value any, path string, issues *[]ValidationIssue) {
	if schema == nil {
		return
	}
	if len(*issues) >= 8 {
		return
	}
	if allOf, ok := schema["allOf"].([]any); ok {
		for _, item := range allOf {
			if child, ok := item.(map[string]any); ok {
				validateSchemaValue(child, value, path, issues)
			}
		}
	}
	if anyOf, ok := schema["anyOf"].([]any); ok && len(anyOf) > 0 {
		matched := false
		for _, item := range anyOf {
			child, _ := item.(map[string]any)
			sub := []ValidationIssue{}
			validateSchemaValue(child, value, path, &sub)
			if len(sub) == 0 {
				matched = true
				break
			}
		}
		if !matched {
			*issues = append(*issues, newIssue(path, "invalid_value", describeAnyOf(anyOf), "参数需满足任一允许结构"))
			return
		}
	}
	if oneOf, ok := schema["oneOf"].([]any); ok && len(oneOf) > 0 {
		matches := 0
		for _, item := range oneOf {
			child, _ := item.(map[string]any)
			sub := []ValidationIssue{}
			validateSchemaValue(child, value, path, &sub)
			if len(sub) == 0 {
				matches++
			}
		}
		if matches != 1 {
			*issues = append(*issues, newIssue(path, "invalid_value", describeAnyOf(oneOf), "参数需精确满足一种允许结构"))
			return
		}
	}
	if constValue, exists := schema["const"]; exists {
		left, _ := json.Marshal(constValue)
		right, _ := json.Marshal(value)
		if string(left) != string(right) {
			*issues = append(*issues, newIssue(path, "invalid_value", fmt.Sprintf("%v", constValue), "取值必须固定"))
			return
		}
	}
	if enumValues, ok := schema["enum"].([]any); ok && len(enumValues) > 0 {
		matched := false
		for _, candidate := range enumValues {
			if jsonEqual(candidate, value) {
				matched = true
				break
			}
		}
		if !matched {
			*issues = append(*issues, newIssue(path, "invalid_enum", describeList(enumValues), "只能使用列出的允许值"))
			return
		}
	}
	expectedType, _ := schema["type"].(string)
	if expectedType != "" && !matchesType(expectedType, value) {
		*issues = append(*issues, newIssue(path, "invalid_type", expectedType, typeGuidance(path, expectedType)))
		return
	}
	if expectedType == "" {
		switch value.(type) {
		case map[string]any:
			expectedType = "object"
		case []any, []string:
			expectedType = "array"
		case string:
			expectedType = "string"
		case float64, float32, int, int64, json.Number:
			expectedType = "number"
		case bool:
			expectedType = "boolean"
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		validateObject(schema, typed, path, issues)
	case []any:
		validateArray(schema, typed, path, issues)
	case []string:
		items := make([]any, len(typed))
		for i, s := range typed {
			items[i] = s
		}
		validateArray(schema, items, path, issues)
	case string:
		validateString(schema, typed, path, issues)
	case float64:
		validateNumber(schema, typed, path, issues)
	case float32:
		validateNumber(schema, float64(typed), path, issues)
	case int:
		validateNumber(schema, float64(typed), path, issues)
	case int64:
		validateNumber(schema, float64(typed), path, issues)
	case json.Number:
		if parsed, err := typed.Float64(); err == nil {
			validateNumber(schema, parsed, path, issues)
		} else {
			*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_type", "number", "请提供有效数值"))
		}
	}
}

func validateObject(schema map[string]any, value map[string]any, path string, issues *[]ValidationIssue) {
	properties, _ := schema["properties"].(map[string]any)
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		childValue := value[key]
		childSchema, known := properties[key]
		if !known {
			additional := schema["additionalProperties"]
			if schemaObj, okObj := additional.(map[string]any); okObj {
				validateSchemaValue(schemaObj, childValue, joinField(path, key), issues)
				continue
			}
			if allow, okBool := additional.(bool); okBool && allow {
				continue
			}
			field := joinField(path, key)
			allowed := make([]string, 0, len(properties))
			for prop := range properties {
				allowed = append(allowed, prop)
			}
			sort.Strings(allowed)
			guidance := "只允许以下字段：" + strings.Join(allowed, "、")
			if strings.Contains(field, "questions") && key == "id" {
				guidance = "questions[] 只允许 question 与 options；id 属于 fields[]，请改用 fields[] 提交结构化表单字段"
			}
			*issues = append(*issues, newIssue(field, "unknown_property", strings.Join(allowed, " | "), guidance))
			continue
		}
		if childMap, ok := childSchema.(map[string]any); ok {
			validateSchemaValue(childMap, childValue, joinField(path, key), issues)
		}
	}
	if required, ok := schema["required"].([]any); ok {
		for _, item := range required {
			key, _ := item.(string)
			if key == "" {
				continue
			}
			if _, exists := value[key]; !exists {
				field := joinField(path, key)
				*issues = append(*issues, newIssue(field, "missing_required", "必填字段", "请补充 "+field+" 后重试"))
			}
		}
	}
}

func validateArray(schema map[string]any, value []any, path string, issues *[]ValidationIssue) {
	if items, ok := schema["items"].(map[string]any); ok {
		for index, item := range value {
			itemPath := fmt.Sprintf("%s[%d]", pathOrRoot(path), index)
			if path == "" {
				itemPath = fmt.Sprintf("[%d]", index)
			}
			validateSchemaValue(items, item, itemPath, issues)
		}
	}
	if minItems, ok := toFloat(schema["minItems"]); ok && float64(len(value)) < minItems {
		*issues = append(*issues, newIssue(pathOrRoot(path), "too_few_items", fmt.Sprintf("至少 %d 项", int(minItems)), "请补充至少一项"))
	}
	if maxItems, ok := toFloat(schema["maxItems"]); ok && float64(len(value)) > maxItems {
		*issues = append(*issues, newIssue(pathOrRoot(path), "too_many_items", fmt.Sprintf("最多 %d 项", int(maxItems)), "请拆分或减少条目"))
	}
	if unique, _ := schema["uniqueItems"].(bool); unique {
		seen := map[string]bool{}
		for index, item := range value {
			raw, _ := json.Marshal(item)
			key := string(raw)
			if seen[key] {
				itemPath := fmt.Sprintf("%s[%d]", pathOrRoot(path), index)
				*issues = append(*issues, newIssue(itemPath, "duplicate_item", "不重复的条目", "请移除重复项"))
				break
			}
			seen[key] = true
		}
	}
}

func validateString(schema map[string]any, value, path string, issues *[]ValidationIssue) {
	runes := len([]rune(value))
	if minLength, ok := toFloat(schema["minLength"]); ok && float64(runes) < minLength {
		*issues = append(*issues, newIssue(pathOrRoot(path), "too_short", fmt.Sprintf("至少 %d 个字符", int(minLength)), "请补充内容"))
	}
	if maxLength, ok := toFloat(schema["maxLength"]); ok && float64(runes) > maxLength {
		*issues = append(*issues, newIssue(pathOrRoot(path), "too_long", fmt.Sprintf("最多 %d 个字符", int(maxLength)), "请缩短内容"))
	}
	if pattern, ok := schema["pattern"].(string); ok && pattern != "" {
		if compiled, err := regexp.Compile(pattern); err == nil && !compiled.MatchString(value) {
			*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_pattern", pattern, "请按指定格式填写"))
		}
	}
}

func validateNumber(schema map[string]any, value float64, path string, issues *[]ValidationIssue) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_value", "有限数字", "请提供有效数值"))
		return
	}
	if minimum, ok := toFloat(schema["minimum"]); ok && value < minimum {
		*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_value", fmt.Sprintf(">= %v", minimum), "请增大数值"))
	}
	if maximum, ok := toFloat(schema["maximum"]); ok && value > maximum {
		*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_value", fmt.Sprintf("<= %v", maximum), "请减小数值"))
	}
	if exclusiveMinimum, ok := toFloat(schema["exclusiveMinimum"]); ok && value <= exclusiveMinimum {
		*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_value", fmt.Sprintf("> %v", exclusiveMinimum), "请增大数值"))
	}
	if exclusiveMaximum, ok := toFloat(schema["exclusiveMaximum"]); ok && value >= exclusiveMaximum {
		*issues = append(*issues, newIssue(pathOrRoot(path), "invalid_value", fmt.Sprintf("< %v", exclusiveMaximum), "请减小数值"))
	}
}

func matchesType(expected string, value any) bool {
	switch expected {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		if ok {
			return true
		}
		_, ok = value.([]string)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer":
		switch typed := value.(type) {
		case float64:
			return typed == math.Trunc(typed)
		case float32:
			f := float64(typed)
			return f == math.Trunc(f)
		case int, int64:
			return true
		case json.Number:
			if _, err := typed.Int64(); err == nil {
				return true
			}
			f, err := typed.Float64()
			return err == nil && f == math.Trunc(f)
		default:
			return false
		}
	case "number":
		switch value.(type) {
		case float64, float32, int, int64, json.Number:
			return true
		default:
			return false
		}
	case "null":
		return value == nil
	default:
		return true
	}
}

func typeGuidance(path, expected string) string {
	if strings.Contains(path, "sourceNodeIds") || strings.Contains(path, "nodeId") || strings.Contains(path, "connectionId") || strings.Contains(path, "fromNodeId") || strings.Contains(path, "toNodeId") {
		if expected == "string" {
			return "节点/连线 ID 位置必须使用字符串 ID 或对象 {\"$ref\":\"前序ref\"}"
		}
		return "请使用允许的字段类型"
	}
	return "请按期望类型提供参数"
}

func describeList(values []any) string {
	parts := make([]string, 0, len(values))
	for _, item := range values {
		parts = append(parts, fmt.Sprintf("%v", item))
	}
	return strings.Join(parts, " | ")
}

func describeAnyOf(items []any) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		child, _ := item.(map[string]any)
		if child == nil {
			continue
		}
		if typ, _ := child["type"].(string); typ != "" {
			parts = append(parts, typ)
		} else if props, ok := child["properties"].(map[string]any); ok && len(props) == 1 {
			for key := range props {
				parts = append(parts, "{"+key+"}")
			}
		}
	}
	return strings.Join(parts, " | ")
}

func jsonEqual(left, right any) bool {
	leftRaw, _ := json.Marshal(left)
	rightRaw, _ := json.Marshal(right)
	return string(leftRaw) == string(rightRaw)
}

func pathOrRoot(path string) string {
	if path == "" {
		return "arguments"
	}
	return path
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
