package canvascap

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// MaxNodeCoordLimit 是画布节点坐标与宽高的硬上限（±1e6），防止异常大数或 NaN/Inf 污染布局与空间索引。
const MaxNodeCoordLimit = 1e6

// ConnectionPolicy 描述节点在画布连线中的静态方向与输入类型策略。
type ConnectionPolicy struct {
	CanSource          bool     `json:"canSource"`
	CanTarget          bool     `json:"canTarget"`
	CanReference       bool     `json:"canReference"`
	AcceptedInputKinds []string `json:"acceptedInputKinds,omitempty"`
	RejectedInputKinds []string `json:"rejectedInputKinds,omitempty"`
	MaxInputCount      int      `json:"maxInputCount,omitempty"`
}

// PatchField 描述单个可通过声明式补丁修改的节点字段约束。
type PatchField struct {
	Path        string   `json:"path"`
	Kind        string   `json:"kind"` // string | number | bool | enum | object
	Label       string   `json:"label"`
	Order       int      `json:"order"`
	Description string   `json:"description,omitempty"`
	MaxRunes    int      `json:"maxRunes,omitempty"`
	Limit       float64  `json:"limit,omitempty"`
	Positive    bool     `json:"positive,omitempty"`
	EnumValues  []string `json:"enumValues,omitempty"`
}

// NodeVariant 描述基于基础节点类型、由 metadata.workflowKind 区分的专用语义变体。
type NodeVariant struct {
	BaseType     string `json:"baseType"`
	WorkflowKind string `json:"workflowKind"`
}

// Descriptor 是画布节点类型（或变体）的权威能力描述器，由后端、Agent 与跨端契约门禁共用。
type Descriptor struct {
	Type           string                `json:"type"`
	Version        string                `json:"version"`
	Label          string                `json:"label"`
	Purpose        string                `json:"purpose"`
	GoodFor        []string              `json:"goodFor,omitempty"`
	NotIdealFor    []string              `json:"notIdealFor,omitempty"`
	Tradeoffs      []string              `json:"tradeoffs,omitempty"`
	Actions        []string              `json:"actions,omitempty"`
	DefaultWidth   float64               `json:"defaultWidth"`
	DefaultHeight  float64               `json:"defaultHeight"`
	InputKind      string                `json:"inputKind"`
	GenerationMode string                `json:"generationMode,omitempty"`
	Connection     ConnectionPolicy      `json:"connection"`
	CanUpdate      bool                  `json:"canUpdate"`
	PatchFields    map[string]PatchField `json:"patchFields,omitempty"`
	Variant        *NodeVariant          `json:"variant,omitempty"`
}

// ValidatePath 校验点分隔字段路径，禁止空段、".." 与原型污染段（__proto__/constructor/prototype）。
func ValidatePath(path string) error {
	if path == "" || strings.TrimSpace(path) != path {
		return errors.New("字段路径不能为空或包含首尾空白")
	}
	if strings.Contains(path, "..") {
		return fmt.Errorf("字段路径 %q 包含非法连续分隔符", path)
	}
	parts := strings.Split(path, ".")
	for _, seg := range parts {
		if seg == "" || strings.TrimSpace(seg) != seg {
			return fmt.Errorf("字段路径 %q 包含空段或非法空白", path)
		}
		if isForbiddenPathSegment(seg) {
			return fmt.Errorf("字段路径 %q 包含禁止的危险键 %q", path, seg)
		}
	}
	return nil
}

func isForbiddenPathSegment(seg string) bool {
	switch seg {
	case "__proto__", "constructor", "prototype":
		return true
	default:
		return false
	}
}

// ValidateFiniteLimit 校验数值为有限值、在 [-limit, +limit] 内，且按需严格为正数。
func ValidateFiniteLimit(v, limit float64, positive bool) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return errors.New("数值必须为有限实数")
	}
	if positive && v <= 0 {
		return errors.New("尺寸或正数约束字段必须大于 0")
	}
	bound := limit
	if bound <= 0 {
		bound = MaxNodeCoordLimit
	}
	if math.Abs(v) > bound {
		return fmt.Errorf("数值 %.6g 超出允许范围 ±%.6g", v, bound)
	}
	return nil
}

// ValidateConnection 校验当前节点（作为连线目标）能否接收来自 (fromType, fromInputKind) 的连线。
func (d Descriptor) ValidateConnection(fromType, fromInputKind string) error {
	fromType = strings.TrimSpace(fromType)
	fromKind := strings.TrimSpace(fromInputKind)
	if fromKind == "" {
		fromKind = fromType
	}
	if !d.Connection.CanTarget {
		return fmt.Errorf("%s节点不能作为连线目标", d.Label)
	}
	if fromType == "group" || fromKind == "group" {
		return errors.New("分组节点不能连接")
	}
	if (fromType == "config" || fromKind == "config") && (d.Type == "config" || d.InputKind == "config") {
		return errors.New("配置节点之间不能连接")
	}
	if (fromType == "director" || fromKind == "director") && d.InputKind != "image" && d.InputKind != "video" {
		return errors.New("导演台仅支持连接到图片或视频节点")
	}
	if len(d.Connection.AcceptedInputKinds) > 0 {
		if !containsString(d.Connection.AcceptedInputKinds, fromKind) {
			if d.Type == "director" || d.InputKind == "director" {
				return errors.New("导演台只接受图片节点连接")
			}
			return fmt.Errorf("%s节点不支持接入 %s 类型输入", d.Label, fromKind)
		}
	}
	if len(d.Connection.RejectedInputKinds) > 0 && containsString(d.Connection.RejectedInputKinds, fromKind) {
		return fmt.Errorf("%s节点不支持接入 %s 类型输入", d.Label, fromKind)
	}
	return nil
}

// ValidatePatch 按描述器的 PatchFields 白名单严格校验补丁路径、类型、长度与数值边界。
func (d Descriptor) ValidatePatch(patch map[string]any) error {
	if !d.CanUpdate {
		return fmt.Errorf("%s节点不允许通过补丁修改", d.Label)
	}
	if len(patch) == 0 {
		return nil
	}
	keys := sortedKeys(patch)
	for _, path := range keys {
		if err := ValidatePath(path); err != nil {
			return err
		}
		field, ok := d.PatchFields[path]
		if !ok {
			return fmt.Errorf("节点类型 %q 不允许修改字段 %q", d.Type, path)
		}
		if err := validatePatchFieldValue(field, patch[path]); err != nil {
			return fmt.Errorf("字段 %q 校验失败: %w", path, err)
		}
	}
	return nil
}

// ApplyPatch 先原子校验补丁，再按嵌套路径写入节点对象；校验失败不产生任何副作用。
func (d Descriptor) ApplyPatch(node, patch map[string]any) error {
	if node == nil {
		return errors.New("节点对象不能为空")
	}
	if err := d.ValidatePatch(patch); err != nil {
		return err
	}
	for _, path := range sortedKeys(patch) {
		val := patch[path]
		if num, ok := asFiniteFloat(val); ok && d.PatchFields[path].Kind == "number" {
			val = num
		}
		setNestedPath(node, path, val)
	}
	return nil
}

func validatePatchFieldValue(field PatchField, value any) error {
	switch field.Kind {
	case "string":
		s, ok := value.(string)
		if !ok {
			return errors.New("必须为字符串")
		}
		if field.MaxRunes > 0 && utf8.RuneCountInString(s) > field.MaxRunes {
			return fmt.Errorf("长度超出 %d 字符上限", field.MaxRunes)
		}
		return nil
	case "number":
		num, ok := asFiniteFloat(value)
		if !ok {
			return errors.New("必须为有限数值")
		}
		return ValidateFiniteLimit(num, field.Limit, field.Positive)
	case "bool":
		if _, ok := value.(bool); !ok {
			return errors.New("必须为布尔值")
		}
		return nil
	case "enum":
		s, ok := value.(string)
		if !ok {
			return errors.New("必须为枚举字符串")
		}
		if !containsString(field.EnumValues, s) {
			return fmt.Errorf("不支持的枚举值 %q", s)
		}
		return nil
	case "object":
		obj, ok := value.(map[string]any)
		if !ok || obj == nil {
			return errors.New("必须为对象")
		}
		return validateObjectKeysSafe(obj)
	default:
		return fmt.Errorf("不支持的字段类型定义 %q", field.Kind)
	}
}

func validateObjectKeysSafe(obj map[string]any) error {
	for k, v := range obj {
		if err := ValidatePath(k); err != nil {
			return err
		}
		if nested, ok := v.(map[string]any); ok {
			if err := validateObjectKeysSafe(nested); err != nil {
				return err
			}
		}
	}
	return nil
}

func setNestedPath(target map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok || next == nil {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

func asFiniteFloat(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case float32:
		f := float64(n)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
