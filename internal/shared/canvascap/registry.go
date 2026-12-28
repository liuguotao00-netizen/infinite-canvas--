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

// Registry 维护不可变的画布节点能力描述器集合（基础类型与语义变体分离索引）。
type Registry struct {
	baseByType   map[string]Descriptor
	baseTypes    []string
	variants     map[variantKey]Descriptor
	variantOrder []variantKey
	hash         string
}

type variantKey struct {
	baseType     string
	workflowKind string
}

// NewRegistry 构造并校验不可变节点能力注册表。
func NewRegistry(descriptors ...Descriptor) (*Registry, error) {
	if len(descriptors) == 0 {
		return nil, errors.New("节点能力描述器列表不能为空")
	}
	reg := &Registry{
		baseByType: make(map[string]Descriptor),
		variants:   make(map[variantKey]Descriptor),
	}
	pendingVariants := make([]Descriptor, 0)
	for _, desc := range descriptors {
		if err := validateDescriptor(desc); err != nil {
			return nil, err
		}
		cloned := cloneDescriptor(desc)
		if cloned.Variant != nil {
			pendingVariants = append(pendingVariants, cloned)
			continue
		}
		if _, dup := reg.baseByType[cloned.Type]; dup {
			return nil, fmt.Errorf("重复的节点类型 %q", cloned.Type)
		}
		reg.baseByType[cloned.Type] = cloned
		reg.baseTypes = append(reg.baseTypes, cloned.Type)
	}
	sort.Strings(reg.baseTypes)
	for _, v := range pendingVariants {
		if _, ok := reg.baseByType[v.Variant.BaseType]; !ok {
			return nil, fmt.Errorf("变体 %q 引用的基础类型 %q 不存在", v.Type, v.Variant.BaseType)
		}
		if _, dupBase := reg.baseByType[v.Type]; dupBase {
			return nil, fmt.Errorf("变体名称 %q 与基础类型冲突", v.Type)
		}
		key := variantKey{baseType: v.Variant.BaseType, workflowKind: v.Variant.WorkflowKind}
		if _, dup := reg.variants[key]; dup {
			return nil, fmt.Errorf("重复的节点变体 (%s, %s)", key.baseType, key.workflowKind)
		}
		reg.variants[key] = v
		reg.variantOrder = append(reg.variantOrder, key)
	}
	sort.Slice(reg.variantOrder, func(i, j int) bool {
		if reg.variantOrder[i].baseType != reg.variantOrder[j].baseType {
			return reg.variantOrder[i].baseType < reg.variantOrder[j].baseType
		}
		return reg.variantOrder[i].workflowKind < reg.variantOrder[j].workflowKind
	})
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
	if desc.Variant != nil {
		if strings.TrimSpace(desc.Variant.BaseType) == "" || strings.TrimSpace(desc.Variant.WorkflowKind) == "" {
			return fmt.Errorf("变体 %q 必须声明非空 baseType 与 workflowKind", desc.Type)
		}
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
	if src.Variant != nil {
		v := *src.Variant
		dst.Variant = &v
	}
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

// Resolve 按基础节点类型查询描述器；永不暴露变体描述器。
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

// ResolveNode 按节点类型与 workflowKind 查询描述器；存在匹配变体时优先命中变体，否则回退基础类型。
func (r *Registry) ResolveNode(nodeType, workflowKind string) (Descriptor, bool) {
	if r == nil {
		return Descriptor{}, false
	}
	baseType := strings.TrimSpace(nodeType)
	wf := strings.TrimSpace(workflowKind)
	if wf != "" {
		if desc, ok := r.variants[variantKey{baseType: baseType, workflowKind: wf}]; ok {
			return cloneDescriptor(desc), true
		}
	}
	return r.Resolve(baseType)
}

// ResolveMapNode 从弱类型画布节点对象中解析对应能力描述器（自动读取 type 与 metadata.workflowKind）。
func (r *Registry) ResolveMapNode(node map[string]any) (Descriptor, bool) {
	if r == nil || node == nil {
		return Descriptor{}, false
	}
	nodeType, _ := node["type"].(string)
	workflowKind := ""
	if meta, ok := node["metadata"].(map[string]any); ok && meta != nil {
		workflowKind, _ = meta["workflowKind"].(string)
	}
	return r.ResolveNode(nodeType, workflowKind)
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
	fromDesc, ok := r.ResolveMapNode(fromNode)
	if !ok {
		rawType, _ := fromNode["type"].(string)
		return fmt.Errorf("不支持的来源节点类型 %q", rawType)
	}
	toDesc, ok := r.ResolveMapNode(toNode)
	if !ok {
		rawType, _ := toNode["type"].(string)
		return fmt.Errorf("不支持的目标节点类型 %q", rawType)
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
	if len(r.variantOrder) > 0 {
		b.WriteString("受保护语义变体（禁止直接以变体名新建，需遵循变体字段约束）：\n")
		for _, k := range r.variantOrder {
			d := r.variants[k]
			fmt.Fprintf(&b, "- %s（%s，baseType=%s，workflowKind=%s）：%s\n", d.Type, d.Label, d.Variant.BaseType, d.Variant.WorkflowKind, d.Purpose)
		}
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
	Variant        *NodeVariant          `json:"variant,omitempty"`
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
		Variant:        d.Variant,
	}
}

func computeRegistryHash(r *Registry) (string, error) {
	payload := struct {
		SetVersion string                `json:"setVersion"`
		CoordLimit float64               `json:"coordLimit"`
		Base       []canonicalDescriptor `json:"base"`
		Variants   []canonicalDescriptor `json:"variants"`
	}{
		SetVersion: SetVersion,
		CoordLimit: MaxNodeCoordLimit,
		Base:       make([]canonicalDescriptor, 0, len(r.baseTypes)),
		Variants:   make([]canonicalDescriptor, 0, len(r.variantOrder)),
	}
	for _, t := range r.baseTypes {
		payload.Base = append(payload.Base, toCanonicalDescriptor(r.baseByType[t]))
	}
	for _, k := range r.variantOrder {
		payload.Variants = append(payload.Variants, toCanonicalDescriptor(r.variants[k]))
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
