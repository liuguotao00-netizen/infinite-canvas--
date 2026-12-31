package service

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
)

func AdminChannelModelDisplayName(value string) string {
	if strings.TrimSpace(value) == "" {
		return "未分类"
	}
	return strings.TrimSpace(value)
}

// AdminChannelModelListItem 跨渠道模型视图（GET /admin/channels/models；真相源 channel_models 表）。
type AdminChannelModelListItem struct {
	ID                string `json:"id"`
	ChannelID         string `json:"channelId"`
	ModelKey          string `json:"modelKey"`
	DisplayName       string `json:"displayName"`
	Capability        string `json:"capability"`
	Protocol          string `json:"protocol"`
	ProtocolRelease   string `json:"protocolRelease,omitempty"`
	Enabled           bool   `json:"enabled"`
	PriceVersion      int    `json:"priceVersion"`
	CapabilityVersion int    `json:"capabilityVersion"`
	UpdatedAt         string `json:"updatedAt"`
	ChannelName       string `json:"channelName"`
	ChannelEnabled    bool   `json:"channelEnabled"`
	ProviderModelKey  string `json:"providerModelKey,omitempty"`
	PricingEnabled    bool   `json:"pricingEnabled"`
	Icon              string `json:"icon,omitempty"`
}

type BatchChannelModelChanges struct {
	Capability         *string                       `json:"capability,omitempty"`
	Protocol           *string                       `json:"protocol,omitempty"`
	ProtocolRelease    *string                       `json:"protocolRelease,omitempty"`
	DisplayName        *string                       `json:"displayName,omitempty"`
	Description        *string                       `json:"description,omitempty"`
	Enabled            *bool                         `json:"enabled,omitempty"`
	PricingEnabled     *bool                         `json:"pricingEnabled,omitempty"`
	CapabilityTemplate *BatchModelCapabilityTemplate `json:"capabilityTemplate,omitempty"`
	PricingTemplate    *BatchModelPricingTemplate    `json:"pricingTemplate,omitempty"`
}

type BatchChannelModelUpdate struct {
	ModelID           string                   `json:"modelId"`
	PriceVersion      int                      `json:"priceVersion"`
	CapabilityVersion int                      `json:"capabilityVersion"`
	UpdatedAt         string                   `json:"updatedAt"`
	Changes           BatchChannelModelChanges `json:"changes"`
}

// AdminChannelModelsListQuery GET /admin/channels/models 查询参数。
type AdminChannelModelsListQuery struct {
	ChannelID  string
	Capability string
	Keyword    string
	Enabled    *bool
}

// adminChannelModelPriceTier 管理员接口显式投影成本字段（模型层 CostPricing 不对外序列化）。
type adminChannelModelPriceTier struct {
	channelsdto.ChannelModelPriceTier
	CostPricing pricevalue.CreditCostPricing `json:"costPricing,omitempty"`
}

func AdminMapPriceTiers(tiers []channelsdto.ChannelModelPriceTier) []adminChannelModelPriceTier {
	out := make([]adminChannelModelPriceTier, 0, len(tiers))
	for i := range tiers {
		channelsdto.HydrateChannelModelPriceTier(&tiers[i])
		out = append(out, adminChannelModelPriceTier{
			ChannelModelPriceTier: tiers[i],
			CostPricing:           tiers[i].CostPricing,
		})
	}
	return out
}

func ApplyCanonicalPriceTierSelector(item *channelsdto.ChannelModelPriceTier, selector map[string]any) error {
	if item == nil {
		return kernel.BadRequest("价格档无效")
	}
	canonical, key, err := pricevalue.CanonicalSKUSelector(selectorStringMapFromAny(selector))
	if err != nil {
		return kernel.BadRequest("价格档选择器无法规范化")
	}
	item.Selector = canonical
	item.SelectorKey = key
	item.SelectorJSON = key
	return nil
}

type AdminChannelModelPriceTierInput struct {
	ID                                         string                        `json:"id"`
	Name                                       string                        `json:"name"`
	Selector                                   map[string]string             `json:"selector"`
	ProviderModelKey                           string                        `json:"providerModelKey,omitempty"`
	BillingMode                                string                        `json:"billingMode"`
	UnitPriceMicrocredits                      int64                         `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                         `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                         `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                         `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                         `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                         `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                         `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                          `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []pricevalue.TokenPriceRule   `json:"tokenPriceRules"`
	ImagePricing                               *pricevalue.ImagePricing      `json:"imagePricing,omitempty"`
	CostPricing                                *pricevalue.CreditCostPricing `json:"costPricing,omitempty"`
	Enabled                                    bool                          `json:"enabled"`
	PriceConfigured                            bool                          `json:"priceConfigured"`
	SortOrder                                  int                           `json:"sortOrder"`
}

type AdminChannelModelDetail struct {
	ID                    string                        `json:"id"`
	ChannelID             string                        `json:"channelId"`
	ModelKey              string                        `json:"modelKey"`
	DisplayName           string                        `json:"displayName"`
	Description           string                        `json:"description,omitempty"`
	Capability            string                        `json:"capability"`
	Protocol              string                        `json:"protocol"`
	ProtocolRelease       string                        `json:"protocolRelease,omitempty"`
	Enabled               bool                          `json:"enabled"`
	ChannelEnabled        bool                          `json:"channelEnabled"`
	PriceConfigured       bool                          `json:"priceConfigured"`
	PriceCurrency         string                        `json:"priceCurrency"`
	BillingMode           string                        `json:"billingMode"`
	PriceVersion          int64                         `json:"priceVersion"`
	CapabilityVersion     int64                         `json:"capabilityVersion"`
	ProviderModelKey      string                        `json:"providerModelKey,omitempty"`
	ChannelLabel          string                        `json:"channelLabel,omitempty"`
	Icon                  string                        `json:"icon,omitempty"`
	SortOrder             int                           `json:"sortOrder"`
	Tags                  []channelsdto.ChannelModelTag `json:"tags"`
	ReferenceVideoBilling bool                          `json:"referenceVideoBilling"`
	ChannelName           string                        `json:"channelName,omitempty"`
	CapabilityConfig      json.RawMessage               `json:"capabilityConfig,omitempty"`
	PriceTiers            []adminChannelModelPriceTier  `json:"priceTiers"`
}

type AdminChannelModelSaveInput struct {
	ModelKey              string                            `json:"modelKey,omitempty"`
	DisplayName           string                            `json:"displayName"`
	Description           string                            `json:"description"`
	ProviderModelKey      string                            `json:"providerModelKey"`
	ChannelLabel          string                            `json:"channelLabel"`
	Icon                  string                            `json:"icon"`
	SortOrder             int                               `json:"sortOrder"`
	Tags                  []channelsdto.ChannelModelTag     `json:"tags"`
	Capability            string                            `json:"capability"`
	Protocol              string                            `json:"protocol"`
	ProtocolRelease       string                            `json:"protocolRelease"`
	Enabled               bool                              `json:"enabled"`
	ReferenceVideoBilling bool                              `json:"referenceVideoBilling"`
	PriceCurrency         string                            `json:"priceCurrency"`
	BillingMode           string                            `json:"billingMode"`
	CapabilityConfig      json.RawMessage                   `json:"capabilityConfig"`
	PriceTiers            []AdminChannelModelPriceTierInput `json:"priceTiers"`
}

func PrepareWorkflowCapabilityConfigForSave(modelName string, raw json.RawMessage) (json.RawMessage, error) {
	if strings.TrimSpace(modelName) == "" {
		return nil, kernel.BadRequest("请填写工作流标识")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, kernel.BadRequest("请配置工作流合同")
	}
	profile, err := DecodeModelCapabilityConfig(raw)
	if err != nil || profile == nil || profile.Workflow == nil {
		return nil, kernel.BadRequest("请配置工作流合同")
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return nil, kernel.BadRequest("工作流类型须为 workflow 或 app")
	}
	profile.Workflow.Kind = kind
	if err := ValidateWorkflowFieldMappings(profile.Workflow.Fields); err != nil {
		return nil, err
	}
	if profile.Version <= 0 {
		profile.Version = 1
	}
	var probe any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, kernel.BadRequest("capabilityConfig 须为 JSON 对象")
	}
	if probe == nil || (func() bool { _, ok := probe.(map[string]any); return !ok })() {
		return nil, kernel.BadRequest("capabilityConfig 须为 JSON 对象")
	}
	out, err := json.Marshal(profile)
	if err != nil {
		return nil, kernel.BadRequest("capabilityConfig 无法解析")
	}
	return out, nil
}

// isAllowedWorkflowFieldSource 与 workflows/service.WorkflowFieldValue 的支持来源白名单严格对齐。
func isAllowedWorkflowFieldSource(source string) bool {
	switch source {
	case "",
		"prompt",
		"systemPrompt",
		"referenceImage",
		"referenceVideo",
		"referenceAudio",
		"mask",
		"size",
		"aspectRatio",
		"width",
		"height",
		"count",
		"quality",
		"transparentBackground",
		"videoSeconds",
		"vquality",
		"videoGenerateAudio",
		"videoWatermark",
		"audioVoice",
		"audioFormat",
		"audioSpeed",
		"audioInstructions":
		return true
	default:
		return false
	}
}

// ValidateWorkflowFieldMappings 在工作流模型保存期强校验每个暴露字段映射：
//   - nodeId 与 fieldName 均非空且不含 "::"，使规范 key（nodeId::fieldName）合法且表内唯一；
//   - 若显式提供含 "::" 的 id，须与 nodeId::fieldName 保持一致；
//   - source 必须为空或属于合法画布槽位来源枚举；
//   - 若声明了 min/max/step（含 options[].range），强制合法数值且满足 min <= max、step > 0。
func ValidateWorkflowFieldMappings(fields []settingsdto.WorkflowFieldMapping) error {
	seen := make(map[string]bool, len(fields))
	for i := range fields {
		f := &fields[i]
		nodeID := strings.TrimSpace(f.NodeID)
		fieldName := strings.TrimSpace(f.FieldName)
		if nodeID == "" || fieldName == "" || strings.Contains(nodeID, "::") || strings.Contains(fieldName, "::") {
			return kernel.BadRequest(fmt.Sprintf("第 %d 个工作流字段缺少有效的 nodeId::fieldName 标识", i+1))
		}
		identity := nodeID + "::" + fieldName
		if rawID := strings.TrimSpace(f.ID); rawID != "" && strings.Contains(rawID, "::") && rawID != identity {
			return kernel.BadRequest(fmt.Sprintf("工作流字段标识 %q 与 %q 不一致", rawID, identity))
		}
		if seen[identity] {
			return kernel.BadRequest(fmt.Sprintf("工作流字段标识重复：%s", identity))
		}
		seen[identity] = true

		source := strings.TrimSpace(f.Source)
		if !isAllowedWorkflowFieldSource(source) {
			return kernel.BadRequest(fmt.Sprintf("工作流字段 %s 的映射来源无效：%s", identity, source))
		}
		f.NodeID = nodeID
		f.FieldName = fieldName
		f.Source = source

		minVal, hasMin, err := parseOptionalWorkflowBound(f.Min, "min", identity)
		if err != nil {
			return err
		}
		maxVal, hasMax, err := parseOptionalWorkflowBound(f.Max, "max", identity)
		if err != nil {
			return err
		}
		stepVal, hasStep, err := parseOptionalWorkflowBound(f.Step, "step", identity)
		if err != nil {
			return err
		}
		if hasMin && hasMax && minVal > maxVal {
			return kernel.BadRequest(fmt.Sprintf("工作流字段 %s 的最小值（%g）不能大于最大值（%g）", identity, minVal, maxVal))
		}
		if hasStep && stepVal <= 0 {
			return kernel.BadRequest(fmt.Sprintf("工作流字段 %s 的步长必须大于 0", identity))
		}
		if err := validateWorkflowOptionRangeBounds(f.Options, identity); err != nil {
			return err
		}
	}
	return nil
}

func parseOptionalWorkflowBound(raw any, label, identity string) (float64, bool, error) {
	if raw == nil {
		return 0, false, nil
	}
	if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
		return 0, false, nil
	}
	var (
		val float64
		err error
	)
	switch typed := raw.(type) {
	case float64:
		val = typed
	case float32:
		val = float64(typed)
	case int:
		val = float64(typed)
	case int64:
		val = float64(typed)
	case json.Number:
		val, err = typed.Float64()
	default:
		val, err = strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(raw)), 64)
	}
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false, kernel.BadRequest(fmt.Sprintf("工作流字段 %s 的 %s 不是有效数字", identity, label))
	}
	return val, true, nil
}

func validateWorkflowOptionRangeBounds(options []any, identity string) error {
	for _, opt := range options {
		item, ok := opt.(map[string]any)
		if !ok {
			continue
		}
		sources := []map[string]any{item}
		if r, ok := item["range"].(map[string]any); ok {
			sources = append(sources, r)
		}
		for _, src := range sources {
			minRaw := firstNonNilMapKey(src, "min", "minValue", "min_value")
			maxRaw := firstNonNilMapKey(src, "max", "maxValue", "max_value")
			stepRaw := firstNonNilMapKey(src, "step", "stepValue", "step_value")
			minVal, hasMin, err := parseOptionalWorkflowBound(minRaw, "min", identity)
			if err != nil {
				return err
			}
			maxVal, hasMax, err := parseOptionalWorkflowBound(maxRaw, "max", identity)
			if err != nil {
				return err
			}
			stepVal, hasStep, err := parseOptionalWorkflowBound(stepRaw, "step", identity)
			if err != nil {
				return err
			}
			if hasMin && hasMax && minVal > maxVal {
				return kernel.BadRequest(fmt.Sprintf("工作流字段 %s 的最小值（%g）不能大于最大值（%g）", identity, minVal, maxVal))
			}
			if hasStep && stepVal <= 0 {
				return kernel.BadRequest(fmt.Sprintf("工作流字段 %s 的步长必须大于 0", identity))
			}
		}
	}
	return nil
}

func firstNonNilMapKey(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

func AdminFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func SupportsTokenBilling(capability, protocol string) bool {
	capability = strings.ToLower(strings.TrimSpace(capability))
	protocol = strings.TrimSpace(protocol)
	if capability == "text" || capability == "video" {
		return true
	}
	if capability == "audio" {
		return protocol == string(channelsdto.ChannelInterfaceEvoLinkQwenAudioTTS)
	}
	return false
}
