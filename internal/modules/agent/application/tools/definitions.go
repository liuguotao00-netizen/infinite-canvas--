// Package tools 实现服务端画布 Agent 工具。工具只通过 dto 端口访问画布/渠道/媒体/Skill，
// 不直接读写 agent 事件/状态表，也不决定 Run 状态。
package tools

import (
	"mfncanvas/internal/modules/agent/toolcatalog"
)

// ToolSpec 是下发给 Node/Pi 的工具 schema 投影。
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// PiToolSpecs 按运行条件过滤工具并输出 Pi customTools 规范。
func PiToolSpecs(ctx toolcatalog.RuntimeContext) ([]ToolSpec, error) {
	definitions := toolcatalog.All()
	result := make([]ToolSpec, 0, len(definitions))
	for _, definition := range definitions {
		if !definition.Available(ctx) {
			continue
		}
		result = append(result, ToolSpec{Name: definition.Name, Description: definition.Description, Parameters: definition.InputSchema})
	}
	return result, nil
}

// FrontendToolPolicy 是导出到前端 Codex 工具目录的执行策略投影（唯一规范源为 toolcatalog/specs/*.json）。
type FrontendToolPolicy struct {
	Environments []string `json:"environments"`
	ReadOnly     bool     `json:"readOnly"`
	Write        bool     `json:"write"`
	Billing      bool     `json:"billing"`
	Prepare      bool     `json:"prepare"`
	Undoable     bool     `json:"undoable"`
}

// FrontendToolSchema 生成前端 Codex 使用的工具 schema、所属域与执行策略投影。
type FrontendToolSchema struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Domain      string             `json:"domain"`
	Policy      FrontendToolPolicy `json:"policy"`
	Parameters  map[string]any     `json:"parameters"`
}

func FrontendSchemas() ([]FrontendToolSchema, error) {
	definitions := toolcatalog.All()
	out := make([]FrontendToolSchema, 0, len(definitions))
	for _, definition := range definitions {
		out = append(out, FrontendToolSchema{
			Name:        definition.Name,
			Description: definition.Description,
			Domain:      definition.Domain,
			Policy: FrontendToolPolicy{
				Environments: append([]string(nil), definition.Policy.Environments...),
				ReadOnly:     definition.Policy.ReadOnly,
				Write:        definition.Policy.Write,
				Billing:      definition.Policy.Billing,
				Prepare:      definition.Policy.Prepare,
				Undoable:     definition.Policy.Undoable,
			},
			Parameters: definition.InputSchema,
		})
	}
	return out, nil
}

// ValidateArguments 的严格结构化实现位于 validation.go（同一 JSON Schema 唯一契约源）。
