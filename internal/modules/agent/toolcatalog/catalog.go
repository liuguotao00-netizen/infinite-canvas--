// Package toolcatalog 是服务端 Agent 工具元数据的唯一规范源。
// 这里只描述工具定义与运行条件，不依赖任何业务模块或执行实现。
package toolcatalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ExpectedToolCount 是服务端工具规范数量；与 specs/*.json 一一对应。
const ExpectedToolCount = 49

//go:embed specs/*.json
var specsFS embed.FS

// ConditionKey 是运行时可见条件的稳定标识。
type ConditionKey string

const (
	// ConditionVideoAnalysis 表示仅在本次运行启用视频分析时可用。
	ConditionVideoAnalysis ConditionKey = "video_analysis_required"
	// ConditionSkillPoolAvailable 表示仅在本轮存在可用技能（已启用系统或个人技能）时可用。
	ConditionSkillPoolAvailable ConditionKey = "skill_pool_available"
	// ConditionKnowledgeAvailable 表示仅在本轮开启系统知识库或挂载/点名了用户私有知识库时可用。
	ConditionKnowledgeAvailable ConditionKey = "knowledge_available"
	// ConditionMemoryEnabled 表示仅在用户未关闭长期记忆时可读写记忆。
	ConditionMemoryEnabled ConditionKey = "memory_enabled"
	// ConditionVisionModel 表示仅在本轮解析后的文本模型支持图片输入时可用。
	ConditionVisionModel ConditionKey = "vision_model_required"
	// ConditionLocalBridgeAvailable 表示仅在本地连接开关启用且当前账号存在活跃绑定设备时可用。
	ConditionLocalBridgeAvailable ConditionKey = "local_bridge_available"
)

// Condition 是返回给管理端展示的运行条件说明。
type Condition struct {
	Key         ConditionKey `json:"key"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	Source      string       `json:"source"`
}

// RuntimeContext 是判定运行条件所需的请求上下文。
type RuntimeContext struct {
	EnableVideoAnalysis   bool
	HasAvailableSkills    bool
	HasAvailableKnowledge bool
	MemoryEnabled         bool
	SupportsVision        bool
	LocalBridgeAvailable  bool
}

// Policy 是工具执行行为的集中声明；规范文件逐工具声明，PolicyFor 只读取并校验，不在入口散落名称判断。
type Policy struct {
	ReadOnly      bool     `json:"readOnly"`
	Write         bool     `json:"write"`
	Billing       bool     `json:"billing"`
	AlwaysApprove bool     `json:"alwaysApprove"` // 计费工具：必须逐笔走媒体授权通道并记录来源（人工确认或自动模式受限授权），不得合并普通写审批
	Undoable      bool     `json:"undoable"`
	Prepare       bool     `json:"prepare,omitempty"` // 准备类工具（KindPrepare）：不修改画布也不提交收费任务，仅准备临时观察图片、文字识别输入或标注覆层
	Vision        bool     `json:"vision,omitempty"`  // 视觉输入工具：向后续模型步交付真实图片，需视觉模型能力
	CacheScope    string   `json:"cacheScope"`
	Scope         string   `json:"scope"`
	Environments  []string `json:"environments"`
}

func clonePolicy(p Policy) Policy {
	p.Environments = append([]string(nil), p.Environments...)
	return p
}

// PolicyFor 返回工具执行策略；未知工具返回 false，由调用方拒绝执行。
func PolicyFor(name string) (Policy, bool) {
	definition, ok := Lookup(strings.TrimSpace(name))
	if !ok {
		return Policy{}, false
	}
	return clonePolicy(definition.Policy), true
}

// Definition 是 specs/*.json 加载后的规范定义。
type Definition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Domain      string         `json:"domain"`
	Risk        string         `json:"risk"`
	Conditions  []ConditionKey `json:"conditions,omitempty"`
	Policy      Policy         `json:"policy"`
	InputSchema map[string]any `json:"inputSchema"`
}

func validPolicy(domain string, policy Policy) error {
	if len(policy.Environments) == 0 {
		return fmt.Errorf("policy 缺少可用环境")
	}
	seenEnv := map[string]bool{}
	for _, env := range policy.Environments {
		if env != "api" && env != "external" && env != "cloud" {
			return fmt.Errorf("policy 环境无效: %q", env)
		}
		if seenEnv[env] {
			return fmt.Errorf("policy 环境重复: %q", env)
		}
		seenEnv[env] = true
	}
	if policy.ReadOnly && policy.Write {
		return fmt.Errorf("policy 不能同时只读和写入")
	}
	if policy.Billing && !policy.AlwaysApprove {
		return fmt.Errorf("计费工具必须逐笔授权（不得合并到普通画布审批）")
	}
	if policy.CacheScope != "" && !policy.ReadOnly {
		return fmt.Errorf("只有只读工具可以声明缓存来源")
	}
	switch domain {
	case "read", "vision":
		if !policy.ReadOnly || policy.Write || policy.Billing || policy.Undoable || policy.Prepare {
			return fmt.Errorf("只读域的策略与域不一致")
		}
	case "prepare":
		if policy.ReadOnly || policy.Write || policy.Billing || policy.AlwaysApprove || policy.Undoable || !policy.Prepare {
			return fmt.Errorf("准备域的策略与域不一致")
		}
	case "canvas_write":
		if policy.ReadOnly || !policy.Write || !policy.Undoable || policy.Billing || policy.AlwaysApprove || policy.Prepare {
			return fmt.Errorf("画布写入域的策略与域不一致")
		}
	case "media":
		if policy.ReadOnly || !policy.Write || !policy.Billing || !policy.AlwaysApprove || policy.Undoable || policy.Prepare {
			return fmt.Errorf("媒体域的策略与域不一致")
		}
	case "bridge":
		if policy.ReadOnly || !policy.Write || policy.Billing || !policy.AlwaysApprove || policy.Undoable || policy.Prepare {
			return fmt.Errorf("本地连接域的策略与域不一致")
		}
	case "control":
		if policy.ReadOnly || policy.Write || policy.Billing || policy.AlwaysApprove || policy.Undoable || policy.Prepare {
			return fmt.Errorf("控制域的策略与域不一致")
		}
	}
	if policy.Scope == "" {
		return fmt.Errorf("policy 缺少作用域")
	}
	return nil
}

func conditionByKey(key ConditionKey) (Condition, bool) {
	switch key {
	case ConditionVideoAnalysis:
		return Condition{
			Key:         ConditionVideoAnalysis,
			Label:       "需开启视频分析",
			Description: "仅在本次 Run 开启视频分析能力时提供给 Agent。",
			Source:      "run_context",
		}, true
	case ConditionSkillPoolAvailable:
		return Condition{
			Key:         ConditionSkillPoolAvailable,
			Label:       "需存在可用技能",
			Description: "仅在本轮存在已启用的系统或个人技能时可检索与按需读取技能文档。",
			Source:      "run_context",
		}, true
	case ConditionKnowledgeAvailable:
		return Condition{
			Key:         ConditionKnowledgeAvailable,
			Label:       "需启用知识库",
			Description: "仅在本轮开启系统知识库或挂载了私有知识库时可按需检索行业规范与品牌/商品事实。",
			Source:      "run_context",
		}, true
	case ConditionMemoryEnabled:
		return Condition{
			Key:         ConditionMemoryEnabled,
			Label:       "需开启长期记忆",
			Description: "仅在用户未关闭长期记忆时可读写长期记忆与检索历史回忆。",
			Source:      "run_context",
		}, true
	case ConditionVisionModel:
		return Condition{
			Key:         ConditionVisionModel,
			Label:       "需支持视觉的模型",
			Description: "仅在本轮解析后的文本模型支持图片输入（maxImages > 0）时向 Agent 暴露画布看图工具。",
			Source:      "run_context",
		}, true
	case ConditionLocalBridgeAvailable:
		return Condition{
			Key:         ConditionLocalBridgeAvailable,
			Label:       "需已连接本地设备",
			Description: "仅在站点开启本地连接开关且当前账号存在活跃已绑定本地设备时向 Agent 暴露本机协同工具。",
			Source:      "run_context",
		}, true
	default:
		return Condition{}, false
	}
}

// 条件判定：键必须来自条件注册表，避免 UI 或业务代码判断工具名字符串。
func conditionMet(key ConditionKey, ctx RuntimeContext) bool {
	switch key {
	case ConditionVideoAnalysis:
		return ctx.EnableVideoAnalysis
	case ConditionSkillPoolAvailable:
		return ctx.HasAvailableSkills
	case ConditionKnowledgeAvailable:
		return ctx.HasAvailableKnowledge
	case ConditionMemoryEnabled:
		return ctx.MemoryEnabled
	case ConditionVisionModel:
		return ctx.SupportsVision
	case ConditionLocalBridgeAvailable:
		return ctx.LocalBridgeAvailable
	default:
		return false
	}
}

// Available 判断目录项在当前运行上下文下是否满足可见条件。
func (definition Definition) Available(ctx RuntimeContext) bool {
	for _, key := range definition.Conditions {
		if !conditionMet(key, ctx) {
			return false
		}
	}
	return true
}

// ConditionDetails 返回定义关联条件的展示信息。
func ConditionDetails(definition Definition) []Condition {
	if len(definition.Conditions) == 0 {
		return []Condition{}
	}
	conditions := make([]Condition, 0, len(definition.Conditions))
	for _, key := range definition.Conditions {
		if detail, ok := conditionByKey(key); ok {
			conditions = append(conditions, detail)
		}
	}
	return conditions
}

// ConditionByKey 按 key 查询条件说明。
func ConditionByKey(key ConditionKey) (Condition, bool) {
	return conditionByKey(key)
}

type Catalog struct {
	definitions map[string]Definition
	order       []string
}

// archtest:immutable 只读嵌入规范解析结果，加载后所有对外方法均返回副本且不修改内部状态。
var defaultCatalog = mustLoad()

func mustLoad() *Catalog {
	catalog, err := load()
	if err != nil {
		panic(err)
	}
	return catalog
}

func load() (*Catalog, error) {
	entries, err := specsFS.ReadDir("specs")
	if err != nil {
		return nil, err
	}
	definitions := make(map[string]Definition, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasPrefix(entry.Name(), "._") {
			continue
		}
		raw, err := specsFS.ReadFile("specs/" + entry.Name())
		if err != nil {
			return nil, err
		}
		var definition Definition
		if err := json.Unmarshal(raw, &definition); err != nil {
			return nil, fmt.Errorf("tool spec %s 无效: %w", entry.Name(), err)
		}
		definition.Name = strings.TrimSpace(definition.Name)
		if definition.Name == "" {
			return nil, fmt.Errorf("tool spec %s 缺少名称", entry.Name())
		}
		if definition.Description == "" {
			return nil, fmt.Errorf("tool spec %s 缺少描述", entry.Name())
		}
		if !validDomain(definition.Domain) {
			return nil, fmt.Errorf("tool spec %s domain 无效: %q", entry.Name(), definition.Domain)
		}
		if !validRisk(definition.Risk) {
			return nil, fmt.Errorf("tool spec %s risk 无效: %q", entry.Name(), definition.Risk)
		}
		if err := validPolicy(definition.Domain, definition.Policy); err != nil {
			return nil, fmt.Errorf("tool spec %s %w", entry.Name(), err)
		}
		if definition.InputSchema == nil || definition.InputSchema["type"] != "object" {
			return nil, fmt.Errorf("tool spec %s inputSchema 必须是 object", entry.Name())
		}
		seenConditions := make(map[ConditionKey]bool, len(definition.Conditions))
		for _, key := range definition.Conditions {
			if _, ok := conditionByKey(key); !ok {
				return nil, fmt.Errorf("tool spec %s 使用未知运行条件: %q", entry.Name(), key)
			}
			if seenConditions[key] {
				return nil, fmt.Errorf("tool spec %s 运行条件重复: %q", entry.Name(), key)
			}
			seenConditions[key] = true
		}
		if _, duplicate := definitions[definition.Name]; duplicate {
			return nil, fmt.Errorf("tool spec 重复: %s", definition.Name)
		}
		definitions[definition.Name] = definition
	}
	if len(definitions) != ExpectedToolCount {
		return nil, fmt.Errorf("工具规范数量漂移：specs=%d，期望=%d", len(definitions), ExpectedToolCount)
	}
	order := make([]string, 0, len(definitions))
	for name := range definitions {
		order = append(order, name)
	}
	sort.Strings(order)
	return &Catalog{definitions: definitions, order: order}, nil
}

func validDomain(domain string) bool {
	switch domain {
	case "read", "vision", "prepare", "canvas_write", "media", "bridge", "control":
		return true
	default:
		return false
	}
}

func validRisk(risk string) bool {
	switch risk {
	case "read", "prepare", "write", "media", "control":
		return true
	default:
		return false
	}
}

// All 返回稳定排序的全部工具定义副本。
func All() []Definition {
	result := make([]Definition, 0, len(defaultCatalog.order))
	for _, name := range defaultCatalog.order {
		result = append(result, cloneDefinition(defaultCatalog.definitions[name]))
	}
	return result
}

// Names 返回稳定排序的全部工具名称。
func Names() []string {
	return append([]string(nil), defaultCatalog.order...)
}

// Lookup 按名称查询工具定义。
func Lookup(name string) (Definition, bool) {
	definition, ok := defaultCatalog.definitions[strings.TrimSpace(name)]
	if !ok {
		return Definition{}, false
	}
	return cloneDefinition(definition), true
}

// IsAllowed 判断工具名是否在目录白名单中。
func IsAllowed(name string) bool {
	_, ok := defaultCatalog.definitions[strings.TrimSpace(name)]
	return ok
}

// Count 返回工具数量。
func Count() int { return len(defaultCatalog.order) }

func cloneDefinition(definition Definition) Definition {
	definition.Conditions = append([]ConditionKey(nil), definition.Conditions...)
	definition.Policy = clonePolicy(definition.Policy)
	if definition.InputSchema != nil {
		raw, err := json.Marshal(definition.InputSchema)
		if err == nil {
			var copied map[string]any
			if json.Unmarshal(raw, &copied) == nil {
				definition.InputSchema = copied
			}
		}
	}
	return definition
}
