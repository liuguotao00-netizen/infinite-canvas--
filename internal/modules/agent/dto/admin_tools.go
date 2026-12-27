package dto

// ToolCondition 是管理端返回的运行可见条件说明。
type ToolCondition struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Source      string `json:"source"`
}

// AdminToolItem 是管理端工具目录项。
type AdminToolItem struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Domain      string          `json:"domain"`
	Risk        string          `json:"risk"`
	Conditions  []ToolCondition `json:"conditions"`
	Enabled     bool            `json:"enabled"`
}

// AdminToolPolicyView 是管理端工具开关与策略视图。
type AdminToolPolicyView struct {
	Revision      int64           `json:"revision"`
	DisabledTools []string        `json:"disabledTools"`
	Tools         []AdminToolItem `json:"tools"`
}
