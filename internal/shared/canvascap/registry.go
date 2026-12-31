package canvascap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Registry 维护不可变的画布基础节点能力描述器集合。
type Registry struct {
	baseByType map[string]Descriptor
	baseTypes  []string
	hash       string
}

// NewRegistry 构造并校验不可变节点能力注册表。
func NewRegistry(descriptors ...Descriptor) (*Registry, error) {
	if len(descriptors) == 0 {
		return nil, errors.New("节点能力描述器列表不能为空")
	}
	reg := &Registry{
		baseByType: make(map[string]Descriptor, len(descriptors)),
	}
	for _, desc := range descriptors {
		if err := validateDescriptor(desc); err != nil {
			return nil, err
		}
		cloned := cloneDescriptor(desc)
		if _, dup := reg.baseByType[cloned.Type]; dup {
			return nil, fmt.Errorf("重复的节点类型 %q", cloned.Type)
		}
		reg.baseByType[cloned.Type] = cloned
		reg.baseTypes = append(reg.baseTypes, cloned.Type)
	}
	sort.Strings(reg.baseTypes)
	hash, err := computeRegistryHash(reg)
	if err != nil {
		return nil, err
	}
	reg.hash = hash
	return reg, nil
}

func validateDescriptor(desc Descriptor) error {
	if strings.TrimSpace(desc.Type) == "" {
		return errors.New("节点描述器缺少 type")
	}
	if strings.TrimSpace(desc.Version) == "" {
		return fmt.Errorf("节点 %q 缺少 version", desc.Type)
	}
	if err := ValidateFiniteLimit(desc.DefaultWidth, MaxNodeCoordLimit, true); err != nil {
		return fmt.Errorf("节点 %q 默认宽度无效: %w", desc.Type, err)
	}
	if err := ValidateFiniteLimit(desc.DefaultHeight, MaxNodeCoordLimit, true); err != nil {
		return fmt.Errorf("节点 %q 默认高度无效: %w", desc.Type, err)
	}
	for path, field := range desc.PatchFields {
		if path != field.Path {
			return fmt.Errorf("节点 %q 的补丁字段键 %q 与 Path %q 不一致", desc.Type, path, field.Path)
		}
		if err := ValidatePath(path); err != nil {
			return fmt.Errorf("节点 %q 的补丁路径 %q 非法: %w", desc.Type, path, err)
		}
	}
	return nil
}

func cloneDescriptor(src Descriptor) Descriptor {
	dst := src
	dst.GoodFor = append([]string(nil), src.GoodFor...)
	dst.NotIdealFor = append([]string(nil), src.NotIdealFor...)
	dst.Tradeoffs = append([]string(nil), src.Tradeoffs...)
	dst.Actions = append([]string(nil), src.Actions...)
	dst.Connection.AcceptedInputKinds = append([]string(nil), src.Connection.AcceptedInputKinds...)
	dst.Connection.RejectedInputKinds = append([]string(nil), src.Connection.RejectedInputKinds...)
	if len(src.PatchFields) > 0 {
		dst.PatchFields = make(map[string]PatchField, len(src.PatchFields))
		for k, f := range src.PatchFields {
			f.EnumValues = append([]string(nil), f.EnumValues...)
			dst.PatchFields[k] = f
		}
	}
	return dst
}

// Types 返回所有可直接创建的基础节点类型名（按字典序排序），不暴露变体。
func (r *Registry) Types() []string {
	if r == nil {
		return nil
	}
	return append([]string(nil), r.baseTypes...)
}

// HasType 判断 nodeType 是否为合法基础节点类型（不含变体）。
func (r *Registry) HasType(nodeType string) bool {
	if r == nil {
		return false
	}
	_, ok := r.baseByType[strings.TrimSpace(nodeType)]
	return ok
}

// Resolve 按基础节点类型查询描述器。
func (r *Registry) Resolve(nodeType string) (Descriptor, bool) {
	if r == nil {
		return Descriptor{}, false
	}
	desc, ok := r.baseByType[strings.TrimSpace(nodeType)]
	if !ok {
		return Descriptor{}, false
	}
	return cloneDescriptor(desc), true
}

// DefaultSize 返回指定基础节点类型的权威默认宽高。
func (r *Registry) DefaultSize(nodeType string) (float64, float64, bool) {
	desc, ok := r.Resolve(nodeType)
	if !ok {
		return 0, 0, false
	}
	return desc.DefaultWidth, desc.DefaultHeight, true
}

// ValidateConnection 统一校验两个画布节点间连线是否合法：
// 拦截自环、分组禁连、配置互连、导演台仅连图片/全景图，以及目标节点输入类型限制。
func (r *Registry) ValidateConnection(fromNode, toNode map[string]any) error {
	if r == nil {
		return errors.New("节点能力注册表未初始化")
	}
	if fromNode == nil || toNode == nil {
		return errors.New("连线端点节点不能为空")
	}
	fromID, _ := fromNode["id"].(string)
	toID, _ := toNode["id"].(string)
	if strings.TrimSpace(fromID) != "" && strings.TrimSpace(fromID) == strings.TrimSpace(toID) {
		return errors.New("不能连接节点自身")
	}
	fromType, _ := fromNode["type"].(string)
	fromDesc, ok := r.Resolve(fromType)
	if !ok {
		return fmt.Errorf("不支持的来源节点类型 %q", fromType)
	}
	toType, _ := toNode["type"].(string)
	toDesc, ok := r.Resolve(toType)
	if !ok {
		return fmt.Errorf("不支持的目标节点类型 %q", toType)
	}
	if !fromDesc.Connection.CanSource {
		if fromDesc.Type == "group" {
			return errors.New("分组节点不能连接")
		}
		return fmt.Errorf("%s节点不能作为连线起点", fromDesc.Label)
	}
	if !toDesc.Connection.CanTarget {
		if toDesc.Type == "group" {
			return errors.New("分组节点不能连接")
		}
		return fmt.Errorf("%s节点不能作为连线目标", toDesc.Label)
	}
	return toDesc.ValidateConnection(fromDesc.Type, fromDesc.InputKind)
}

// Hash 返回当前能力注册表的确定性 SHA-256 指纹（64 位小写 hex），含 PatchField.Limit 等全部规格。
func (r *Registry) Hash() string {
	if r == nil {
		return ""
	}
	return r.hash
}

// PromptSummary 生成供 Agent system prompt 注入的简洁中文画布能力摘要（含版本与确定性指纹）。
func (r *Registry) PromptSummary() string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "画布节点能力集：%s（hash=%s，坐标硬上限 ±%.0f）\n", SetVersion, r.hash, MaxNodeCoordLimit)
	b.WriteString("可创建基础节点：\n")
	for _, t := range r.baseTypes {
		d := r.baseByType[t]
		fmt.Fprintf(&b, "- %s（%s，默认 %.0f×%.0f，inputKind=%s）：%s", d.Type, d.Label, d.DefaultWidth, d.DefaultHeight, d.InputKind, d.Purpose)
		if !d.Connection.CanSource && !d.Connection.CanTarget {
			b.WriteString("；禁止连线")
		} else if len(d.Connection.AcceptedInputKinds) > 0 {
			fmt.Fprintf(&b, "；仅接受输入类型=%s", strings.Join(d.Connection.AcceptedInputKinds, "/"))
		} else if len(d.Connection.RejectedInputKinds) > 0 {
			fmt.Fprintf(&b, "；拒绝输入类型=%s", strings.Join(d.Connection.RejectedInputKinds, "/"))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

type canonicalPatchField struct {
	Path        string   `json:"path"`
	Kind        string   `json:"kind"`
	Label       string   `json:"label"`
	Order       int      `json:"order"`
	Description string   `json:"description,omitempty"`
	MaxRunes    int      `json:"maxRunes,omitempty"`
	Limit       float64  `json:"limit,omitempty"`
	Positive    bool     `json:"positive,omitempty"`
	EnumValues  []string `json:"enumValues,omitempty"`
}

type canonicalDescriptor struct {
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
	PatchFields    []canonicalPatchField `json:"patchFields,omitempty"`
}

func toCanonicalDescriptor(d Descriptor) canonicalDescriptor {
	fields := make([]canonicalPatchField, 0, len(d.PatchFields))
	for _, k := range sortedKeys(d.PatchFields) {
		f := d.PatchFields[k]
		fields = append(fields, canonicalPatchField{
			Path:        f.Path,
			Kind:        f.Kind,
			Label:       f.Label,
			Order:       f.Order,
			Description: f.Description,
			MaxRunes:    f.MaxRunes,
			Limit:       f.Limit,
			Positive:    f.Positive,
			EnumValues:  append([]string(nil), f.EnumValues...),
		})
	}
	return canonicalDescriptor{
		Type:           d.Type,
		Version:        d.Version,
		Label:          d.Label,
		Purpose:        d.Purpose,
		GoodFor:        append([]string(nil), d.GoodFor...),
		NotIdealFor:    append([]string(nil), d.NotIdealFor...),
		Tradeoffs:      append([]string(nil), d.Tradeoffs...),
		Actions:        append([]string(nil), d.Actions...),
		DefaultWidth:   d.DefaultWidth,
		DefaultHeight:  d.DefaultHeight,
		InputKind:      d.InputKind,
		GenerationMode: d.GenerationMode,
		Connection:     d.Connection,
		CanUpdate:      d.CanUpdate,
		PatchFields:    fields,
	}
}

func computeRegistryHash(r *Registry) (string, error) {
	payload := struct {
		SetVersion string                `json:"setVersion"`
		CoordLimit float64               `json:"coordLimit"`
		Base       []canonicalDescriptor `json:"base"`
	}{
		SetVersion: SetVersion,
		CoordLimit: MaxNodeCoordLimit,
		Base:       make([]canonicalDescriptor, 0, len(r.baseTypes)),
	}
	for _, t := range r.baseTypes {
		payload.Base = append(payload.Base, toCanonicalDescriptor(r.baseByType[t]))
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
