package dto

// WorkflowFieldMapping 描述工作流参数绑定，供渠道能力合同与工作流执行共同使用。
type WorkflowFieldMapping struct {
	ID              string `json:"id,omitempty"`
	NodeID          string `json:"nodeId"`
	ClassType       string `json:"classType,omitempty"`
	FieldName       string `json:"fieldName"`
	FieldType       string `json:"fieldType,omitempty"`
	Label           string `json:"label,omitempty"`
	Role            string `json:"role,omitempty"`
	SafeToOverride  *bool  `json:"safeToOverride,omitempty"`
	OptionsSource   string `json:"optionsSource,omitempty"`
	Source          string `json:"source,omitempty"`
	SourceIndex     int    `json:"sourceIndex,omitempty"`
	ImageOrder      int    `json:"imageOrder,omitempty"`
	FieldValue      any    `json:"fieldValue,omitempty"`
	Value           any    `json:"value,omitempty"`
	Default         any    `json:"default,omitempty"`
	DefaultValue    any    `json:"defaultValue,omitempty"`
	Enabled         *bool  `json:"enabled,omitempty"`
	Required        bool   `json:"required,omitempty"`
	RandomEnabled   bool   `json:"randomEnabled,omitempty"`
	SourceAutomatic *bool  `json:"sourceAutomatic,omitempty"`
	Options         []any  `json:"options,omitempty"`
	Min             any    `json:"min,omitempty"`
	Max             any    `json:"max,omitempty"`
	Step            any    `json:"step,omitempty"`
}
