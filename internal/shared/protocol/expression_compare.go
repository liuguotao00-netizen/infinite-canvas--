package protocol

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Manifest expressions are JSON values with a deliberately small set of
// $-prefixed operators. They can construct provider payloads without running
// plugin code or exposing host objects.
func evaluateManifestComparison(operator string, operand any, env map[string]any) (any, error) {
	values, ok := operand.([]any)
	if !ok {
		return nil, fmt.Errorf("%s requires an array", operator)
	}
	evaluated := make([]any, 0, len(values))
	for _, item := range values {
		value, err := evaluateManifestValue(item, env)
		if err != nil {
			return nil, err
		}
		evaluated = append(evaluated, value)
	}
	if operator == "$and" || operator == "$or" {
		result := operator == "$and"
		for _, value := range evaluated {
			if operator == "$and" {
				result = result && manifestTruthy(value)
			} else {
				result = result || manifestTruthy(value)
			}
		}
		return result, nil
	}
	if len(evaluated) != 2 {
		return nil, fmt.Errorf("%s requires two operands", operator)
	}
	left, right := evaluated[0], evaluated[1]
	switch operator {
	case "$eq", "$ne":
		leftJSON, _ := json.Marshal(left)
		rightJSON, _ := json.Marshal(right)
		equal := string(leftJSON) == string(rightJSON)
		if operator == "$ne" {
			return !equal, nil
		}
		return equal, nil
	case "$gt":
		return manifestFloat(left) > manifestFloat(right), nil
	case "$gte":
		return manifestFloat(left) >= manifestFloat(right), nil
	case "$lt":
		return manifestFloat(left) < manifestFloat(right), nil
	case "$lte":
		return manifestFloat(left) <= manifestFloat(right), nil
	case "$in":
		for _, item := range manifestArray(right) {
			leftJSON, _ := json.Marshal(left)
			itemJSON, _ := json.Marshal(item)
			if string(leftJSON) == string(itemJSON) {
				return true, nil
			}
		}
		return false, nil
	}
	return false, nil
}

func interpolateManifestString(value string, env map[string]any) string {
	result := value
	for {
		start := strings.Index(result, "{{")
		if start < 0 {
			return result
		}
		endOffset := strings.Index(result[start+2:], "}}")
		if endOffset < 0 {
			return result
		}
		end := start + 2 + endOffset
		path := strings.TrimSpace(result[start+2 : end])
		result = result[:start] + manifestString(manifestPathValue(env, path)) + result[end+2:]
	}
}

func manifestPathValue(root any, path string) any {
	if strings.TrimSpace(path) == "" {
		return root
	}
	value := root
	for _, part := range strings.Split(strings.Trim(path, "."), ".") {
		switch current := value.(type) {
		case map[string]any:
			value = current[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(current) {
				return nil
			}
			value = current[index]
		default:
			return nil
		}
	}
	return value
}

func cloneManifestEnv(env map[string]any) map[string]any {
	result := make(map[string]any, len(env)+2)
	for key, value := range env {
		result[key] = value
	}
	return result
}

func manifestArray(value any) []any {
	if value == nil {
		return nil
	}
	if items, ok := value.([]any); ok {
		return items
	}
	return []any{value}
}

func manifestObject(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func manifestEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func manifestTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		normalized := strings.ToLower(strings.TrimSpace(typed))
		return normalized != "" && normalized != "false" && normalized != "0" && normalized != "no" && normalized != "null"
	case float64:
		return typed != 0
	case float32:
		return typed != 0
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

func manifestString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case bool:
		return strconv.FormatBool(typed)
	default:
		encoded, _ := json.Marshal(value)
		return string(encoded)
	}
}

func manifestFloat(value any) float64 {
	parsed, _ := manifestFloatValue(value)
	return parsed
}

func manifestFloatValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		result, err := typed.Float64()
		return result, err == nil
	case string:
		result, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return result, err == nil
	default:
		return 0, false
	}
}

func manifestInt(value any) int {
	return int(manifestFloat(value))
}

func normalizeManifestNumber(value float64) any {
	if math.Trunc(value) == value {
		return int(value)
	}
	return value
}
