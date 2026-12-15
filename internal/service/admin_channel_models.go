package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func adminChannelModelDisplayName(value string) string {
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

func AdminAllChannelModels(actor model.AuthUser, query AdminChannelModelsListQuery) ([]AdminChannelModelListItem, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	channels, err := LoadSystemChannels()
	if err != nil {
		return nil, err
	}
	channelByID := map[string]model.ModelChannel{}
	for _, ch := range channels {
		channelByID[ch.ID] = ch
	}
	rows, err := repository.ListChannelModels(repository.ChannelModelListFilter{
		ChannelID:  strings.TrimSpace(query.ChannelID),
		Capability: strings.TrimSpace(query.Capability),
		Enabled:    query.Enabled,
	})
	if err != nil {
		return nil, err
	}
	keyword := strings.ToLower(strings.TrimSpace(query.Keyword))
	out := make([]AdminChannelModelListItem, 0, len(rows))
	for _, row := range rows {
		ch := channelByID[row.ChannelID]
		channelName := ch.Name
		if keyword != "" {
			haystack := strings.ToLower(strings.TrimSpace(row.ModelKey + " " + adminChannelModelDisplayName(row.DisplayName) + " " + channelName))
			if !strings.Contains(haystack, keyword) {
				continue
			}
		}
		out = append(out, AdminChannelModelListItem{
			ID:                row.ID,
			ChannelID:         row.ChannelID,
			ModelKey:          row.ModelKey,
			DisplayName:       adminChannelModelDisplayName(row.DisplayName),
			Capability:        row.Capability,
			Protocol:          row.Protocol,
			ProtocolRelease:   row.ProtocolRelease,
			Enabled:           row.Enabled,
			PriceVersion:      int(row.PriceVersion),
			CapabilityVersion: int(row.CapabilityVersion),
			UpdatedAt:         row.UpdatedAt.UTC().Format(time.RFC3339Nano),
			ChannelName:       channelName,
			ChannelEnabled:    ch.Enabled,
			ProviderModelKey:  adminFirstNonEmpty(row.ProviderModelKey, row.ModelKey),
			PricingEnabled:    channelModelPricingEnabled(row),
			Icon:              strings.TrimSpace(row.Icon),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ChannelName != out[j].ChannelName {
			return out[i].ChannelName < out[j].ChannelName
		}
		return out[i].ModelKey < out[j].ModelKey
	})
	return out, nil
}

// adminChannelModelPriceTier 管理员接口显式投影成本字段（模型层 CostPricing 不对外序列化）。
type adminChannelModelPriceTier struct {
	model.ChannelModelPriceTier
	CostPricing model.CreditCostPricing `json:"costPricing,omitempty"`
}

func adminMapPriceTiers(tiers []model.ChannelModelPriceTier) []adminChannelModelPriceTier {
	out := make([]adminChannelModelPriceTier, 0, len(tiers))
	for i := range tiers {
		model.HydrateChannelModelPriceTier(&tiers[i])
		out = append(out, adminChannelModelPriceTier{
			ChannelModelPriceTier: tiers[i],
			CostPricing:           tiers[i].CostPricing,
		})
	}
	return out
}

func applyCanonicalPriceTierSelector(item *model.ChannelModelPriceTier, selector map[string]any) error {
	if item == nil {
		return BadAuthRequest("价格档无效")
	}
	canonical, key, err := model.CanonicalSKUSelector(selectorStringMapFromAny(selector))
	if err != nil {
		return BadAuthRequest("价格档选择器无法规范化")
	}
	item.Selector = canonical
	item.SelectorKey = key
	item.SelectorJSON = key
	return nil
}

type AdminChannelModelPriceTierInput struct {
	ID                                         string                   `json:"id"`
	Name                                       string                   `json:"name"`
	Selector                                   map[string]string        `json:"selector"`
	ProviderModelKey                           string                   `json:"providerModelKey,omitempty"`
	BillingMode                                string                   `json:"billingMode"`
	UnitPriceMicrocredits                      int64                    `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                    `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                    `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                    `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                    `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                    `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                    `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                     `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []model.TokenPriceRule   `json:"tokenPriceRules"`
	ImagePricing                               *model.ImagePricing      `json:"imagePricing,omitempty"`
	CostPricing                                *model.CreditCostPricing `json:"costPricing,omitempty"`
	Enabled                                    bool                     `json:"enabled"`
	PriceConfigured                            bool                     `json:"priceConfigured"`
	SortOrder                                  int                      `json:"sortOrder"`
}

type AdminChannelModelDetail struct {
	ID                    string                       `json:"id"`
	ChannelID             string                       `json:"channelId"`
	ModelKey              string                       `json:"modelKey"`
	DisplayName           string                       `json:"displayName"`
	Description           string                       `json:"description,omitempty"`
	Capability            string                       `json:"capability"`
	Protocol              string                       `json:"protocol"`
	ProtocolRelease       string                       `json:"protocolRelease,omitempty"`
	Enabled               bool                         `json:"enabled"`
	ChannelEnabled        bool                         `json:"channelEnabled"`
	PriceConfigured       bool                         `json:"priceConfigured"`
	PriceCurrency         string                       `json:"priceCurrency"`
	BillingMode           string                       `json:"billingMode"`
	PriceVersion          int64                        `json:"priceVersion"`
	CapabilityVersion     int64                        `json:"capabilityVersion"`
	ProviderModelKey      string                       `json:"providerModelKey,omitempty"`
	ChannelLabel          string                       `json:"channelLabel,omitempty"`
	Icon                  string                       `json:"icon,omitempty"`
	SortOrder             int                          `json:"sortOrder"`
	Tags                  []model.ChannelModelTag      `json:"tags"`
	ReferenceVideoBilling bool                         `json:"referenceVideoBilling"`
	ChannelName           string                       `json:"channelName,omitempty"`
	CapabilityConfig      json.RawMessage              `json:"capabilityConfig,omitempty"`
	PriceTiers            []adminChannelModelPriceTier `json:"priceTiers"`
}

type AdminChannelModelSaveInput struct {
	DisplayName           string                            `json:"displayName"`
	Description           string                            `json:"description"`
	ProviderModelKey      string                            `json:"providerModelKey"`
	ChannelLabel          string                            `json:"channelLabel"`
	Icon                  string                            `json:"icon"`
	SortOrder             int                               `json:"sortOrder"`
	Tags                  []model.ChannelModelTag           `json:"tags"`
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

func AdminGetChannelModel(actor model.AuthUser, id string) (AdminChannelModelDetail, error) {
	if actor.Role != model.UserRoleAdmin {
		return AdminChannelModelDetail{}, ForbiddenError("需要管理员权限")
	}
	row, found, err := repository.GetChannelModelByID(strings.TrimSpace(id))
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	if !found {
		return AdminChannelModelDetail{}, BadAuthRequest("渠道模型不存在")
	}
	if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
		return AdminChannelModelDetail{}, err
	}
	channels, _ := LoadSystemChannels()
	channelName := ""
	channelEnabled := false
	for _, ch := range channels {
		if ch.ID == row.ChannelID {
			channelName = ch.Name
			channelEnabled = ch.Enabled
			break
		}
	}
	return AdminChannelModelDetail{
		ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey,
		DisplayName: adminChannelModelDisplayName(row.DisplayName), Description: row.Description,
		Capability: row.Capability, Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease,
		Enabled: row.Enabled, ChannelEnabled: channelEnabled,
		PriceConfigured: row.PriceConfigured, PriceCurrency: adminFirstNonEmpty(row.PriceCurrency, "credits"),
		BillingMode: row.BillingMode, PriceVersion: row.PriceVersion, CapabilityVersion: row.CapabilityVersion,
		ProviderModelKey: adminFirstNonEmpty(row.ProviderModelKey, row.ModelKey),
		ChannelLabel:     row.ChannelLabel, Icon: row.Icon, SortOrder: row.SortOrder, Tags: row.Tags,
		ReferenceVideoBilling: row.ReferenceVideoBilling,
		ChannelName:           channelName, CapabilityConfig: row.CapabilityConfig, PriceTiers: adminMapPriceTiers(row.PriceTiers),
	}, nil
}

func AdminSaveChannelModel(actor model.AuthUser, id string, input AdminChannelModelSaveInput) (AdminChannelModelDetail, error) {
	if actor.Role != model.UserRoleAdmin {
		return AdminChannelModelDetail{}, ForbiddenError("需要管理员权限")
	}
	row, found, err := repository.GetChannelModelByID(strings.TrimSpace(id))
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	if !found {
		return AdminChannelModelDetail{}, BadAuthRequest("渠道模型不存在")
	}
	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	if capability == "" {
		return AdminChannelModelDetail{}, BadAuthRequest("请选择模型能力")
	}
	protocol, err := CanonicalizeChannelModelProtocolForSave(input.Protocol, capability)
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	if strings.TrimSpace(protocol) == "" {
		return AdminChannelModelDetail{}, BadAuthRequest("请选择有效的模型请求协议")
	}

	var prepared json.RawMessage
	modelName := adminFirstNonEmpty(strings.TrimSpace(input.ProviderModelKey), row.ModelKey)
	if IsWorkflowProviderProtocol(protocol) {
		prepared, err = prepareWorkflowCapabilityConfigForSave(modelName, input.CapabilityConfig)
		if err != nil {
			if bad, ok := err.(*AppError); ok {
				return AdminChannelModelDetail{}, bad
			}
			return AdminChannelModelDetail{}, BadAuthRequest(err.Error())
		}
	} else if capability == "audio" {
		prepared = nil
	} else {
		if len(strings.TrimSpace(string(input.CapabilityConfig))) == 0 {
			return AdminChannelModelDetail{}, BadAuthRequest("请配置能力合同")
		}
		prepared, err = generation.PrepareCapabilityConfigForSave(capability, protocol, row.ModelKey, input.CapabilityConfig)
		if err != nil {
			return AdminChannelModelDetail{}, BadAuthRequest("capabilityConfig 无法解析")
		}
		prepared, err = normalizeCapabilityConfigForSave(capability, protocol, modelName, prepared)
		if err != nil {
			if bad, ok := err.(*AppError); ok {
				return AdminChannelModelDetail{}, bad
			}
			return AdminChannelModelDetail{}, BadAuthRequest(err.Error())
		}
		var probe any
		if err := json.Unmarshal(prepared, &probe); err != nil {
			return AdminChannelModelDetail{}, BadAuthRequest("capabilityConfig 须为 JSON 对象")
		}
		if probe == nil || (func() bool { _, ok := probe.(map[string]any); return !ok })() {
			return AdminChannelModelDetail{}, BadAuthRequest("capabilityConfig 须为 JSON 对象")
		}
	}

	selectors := make([]map[string]any, 0, len(input.PriceTiers))
	for _, tier := range input.PriceTiers {
		selectorJSON := ""
		if len(tier.Selector) > 0 {
			encoded, err := json.Marshal(tier.Selector)
			if err != nil {
				return AdminChannelModelDetail{}, BadAuthRequest("价格档选择器无法序列化")
			}
			selectorJSON = string(encoded)
		}
		_, parsed, err := normalizePriceTierSelectorJSON(capability, prepared, selectorJSON)
		if err != nil {
			return AdminChannelModelDetail{}, err
		}
		selectors = append(selectors, parsed)
	}
	if err := validatePriceTierSelectorOverlap(selectors); err != nil {
		return AdminChannelModelDetail{}, err
	}

	refVideoBilling := capability == "video" && input.ReferenceVideoBilling
	row.ReferenceVideoBilling = refVideoBilling
	if capability != "video" {
		row.ReferenceVideoBilling = false
	}

	priceConfigured := false
	seenSelectorKeys := make(map[string]bool, len(input.PriceTiers))
	row.PriceTiers = make([]model.ChannelModelPriceTier, 0, len(input.PriceTiers))
	for i, tier := range input.PriceTiers {
		billingMode := adminFirstNonEmpty(tier.BillingMode, strings.TrimSpace(input.BillingMode))
		if err := validateAdminChannelModelTierPricing(capability, protocol, billingMode, tier); err != nil {
			return AdminChannelModelDetail{}, err
		}
		legacyResolution, legacyVideoSeconds := priceTierLegacyColumns(capability, selectors[i])
		item := model.ChannelModelPriceTier{
			ID: strings.TrimSpace(tier.ID), Name: tier.Name,
			Resolution: legacyResolution, VideoSeconds: legacyVideoSeconds,
			ProviderModelKey:                           strings.TrimSpace(tier.ProviderModelKey),
			BillingMode:                                billingMode,
			UnitPriceMicrocredits:                      tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:                tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:               tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:               tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits:           tier.CacheWriteTokenPriceMicrocredits,
			ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
			ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
			TokenPriceRulesEnabled:                     tier.TokenPriceRulesEnabled,
			TokenPriceRules:                            tier.TokenPriceRules,
			ImagePricing:                               tier.ImagePricing,
			Enabled:                                    tier.Enabled,
			PriceConfigured:                            tier.PriceConfigured,
			SortOrder:                                  i,
		}
		if capability != "video" {
			item.ReferenceVideoUnitPriceMicrocredits = 0
			item.ReferenceVideoOutputTokenPriceMicrocredits = 0
		}
		if tier.CostPricing != nil {
			item.CostPricing = *tier.CostPricing
			if capability != "video" {
				item.CostPricing.ReferenceVideoUnitPriceMicrocredits = 0
				item.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits = 0
			}
		}
		if err := applyCanonicalPriceTierSelector(&item, selectors[i]); err != nil {
			return AdminChannelModelDetail{}, err
		}
		if seenSelectorKeys[item.SelectorKey] {
			return AdminChannelModelDetail{}, BadAuthRequest("同一个操作和规格组合只能配置一个价格档")
		}
		seenSelectorKeys[item.SelectorKey] = true
		if item.Enabled && item.PriceConfigured {
			priceConfigured = true
		}
		row.PriceTiers = append(row.PriceTiers, item)
	}
	if err := validateReferenceVideoTierPrices(refVideoBilling, row.PriceTiers); err != nil {
		return AdminChannelModelDetail{}, err
	}
	if input.Enabled && !priceConfigured {
		return AdminChannelModelDetail{}, BadAuthRequest("启用前请先配置至少一个有效价档")
	}

	row.DisplayName = adminChannelModelDisplayName(input.DisplayName)
	row.Description = strings.TrimSpace(input.Description)
	if len([]rune(row.Description)) > 500 {
		return AdminChannelModelDetail{}, BadAuthRequest("模型描述不能超过 500 字")
	}
	row.ProviderModelKey = strings.TrimSpace(input.ProviderModelKey)
	row.ChannelLabel = strings.TrimSpace(input.ChannelLabel)
	row.Icon = strings.TrimSpace(input.Icon)
	row.SortOrder = input.SortOrder
	if len(input.Tags) > 5 {
		return AdminChannelModelDetail{}, BadAuthRequest("标签最多 5 个")
	}
	row.Tags = input.Tags
	row.Capability = capability
	row.Protocol = protocol
	registry, err := activeProtocolRegistry()
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	selectedRelease, err := selectEditedModelRelease(registry, &row, protocol, strings.TrimSpace(input.ProtocolRelease))
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	row.ProtocolRelease = selectedRelease.SHA256
	row.Enabled = input.Enabled
	row.PriceCurrency = adminFirstNonEmpty(strings.TrimSpace(input.PriceCurrency), "credits")
	row.BillingMode = strings.TrimSpace(input.BillingMode)
	if IsWorkflowProviderProtocol(protocol) {
		row.CapabilityConfig = prepared
	} else if capability == "audio" {
		row.CapabilityConfig = nil
		row.CapabilityConfigJSON = ""
		row.CapabilityVersion = 0
	} else {
		row.CapabilityConfig = prepared
	}
	if err := repository.SaveChannelModelWithPriceTiers(&row); err != nil {
		return AdminChannelModelDetail{}, err
	}
	_ = refreshChannelModelsCache(row.ChannelID)
	return AdminGetChannelModel(actor, row.ID)
}

func AdminSetChannelModelEnabled(actor model.AuthUser, id string, enabled bool) (AdminChannelModelDetail, error) {
	if actor.Role != model.UserRoleAdmin {
		return AdminChannelModelDetail{}, ForbiddenError("需要管理员权限")
	}
	row, found, err := repository.GetChannelModelByID(strings.TrimSpace(id))
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	if !found {
		return AdminChannelModelDetail{}, BadAuthRequest("渠道模型不存在")
	}
	if enabled {
		if err := assertChannelModelReadyToEnable(row); err != nil {
			return AdminChannelModelDetail{}, err
		}
	}
	row, found, err = repository.SetChannelModelEnabled(id, enabled)
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	if !found {
		return AdminChannelModelDetail{}, BadAuthRequest("渠道模型不存在")
	}
	_ = refreshChannelModelsCache(row.ChannelID)
	return AdminGetChannelModel(actor, row.ID)
}

func assertChannelModelReadyToEnable(row model.ChannelModel) error {
	if strings.TrimSpace(row.Protocol) == "" || strings.TrimSpace(row.Capability) == "" {
		return BadAuthRequest("模型尚未配置能力与请求协议，请先编辑模型")
	}
	if !row.PriceConfigured {
		if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
			return err
		}
		ok := false
		for _, tier := range row.PriceTiers {
			if tier.Enabled && tier.PriceConfigured {
				ok = true
				break
			}
		}
		if !ok {
			return BadAuthRequest("启用前请先配置至少一个有效价档")
		}
	}
	capability := strings.ToLower(strings.TrimSpace(row.Capability))
	if IsWorkflowProviderProtocol(row.Protocol) {
		if strings.TrimSpace(row.CapabilityConfigJSON) == "" {
			return BadAuthRequest("启用前请先配置工作流合同")
		}
	} else if capability != "audio" && strings.TrimSpace(row.CapabilityConfigJSON) == "" {
		return BadAuthRequest("启用前请先配置能力合同")
	}
	return nil
}

func prepareWorkflowCapabilityConfigForSave(modelName string, raw json.RawMessage) (json.RawMessage, error) {
	if strings.TrimSpace(modelName) == "" {
		return nil, BadAuthRequest("请填写工作流标识")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, BadAuthRequest("请配置工作流合同")
	}
	profile, err := generation.DecodeModelCapabilityConfig(raw)
	if err != nil || profile == nil || profile.Workflow == nil {
		return nil, BadAuthRequest("请配置工作流合同")
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return nil, BadAuthRequest("工作流类型须为 workflow 或 app")
	}
	profile.Workflow.Kind = kind
	if profile.Version <= 0 {
		profile.Version = 1
	}
	var probe any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, BadAuthRequest("capabilityConfig 须为 JSON 对象")
	}
	if probe == nil || (func() bool { _, ok := probe.(map[string]any); return !ok })() {
		return nil, BadAuthRequest("capabilityConfig 须为 JSON 对象")
	}
	out, err := json.Marshal(profile)
	if err != nil {
		return nil, BadAuthRequest("capabilityConfig 无法解析")
	}
	return out, nil
}

func adminFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func supportsTokenBilling(capability, protocol string) bool {
	capability = strings.ToLower(strings.TrimSpace(capability))
	protocol = strings.TrimSpace(protocol)
	if capability == "text" || capability == "video" {
		return true
	}
	if capability == "audio" {
		return protocol == string(model.ChannelInterfaceEvoLinkQwenAudioTTS)
	}
	return false
}

func validateAdminChannelModelTierPricing(capability, protocol, billingMode string, tier AdminChannelModelPriceTierInput) error {
	capability = strings.ToLower(strings.TrimSpace(capability))
	billingMode = strings.TrimSpace(billingMode)
	if billingMode == model.BillingModePerSecond && capability != "video" && capability != "audio" {
		return BadAuthRequest("只有视频或音频模型可以按秒计费")
	}
	if billingMode == model.BillingModeToken && !supportsTokenBilling(capability, protocol) {
		return BadAuthRequest("Token 计费仅支持文本、视频和 EvoLink Qwen TTS 音频模型")
	}
	if tier.UnitPriceMicrocredits < 0 || tier.InputTokenPriceMicrocredits < 0 || tier.OutputTokenPriceMicrocredits < 0 ||
		tier.CachedTokenPriceMicrocredits < 0 || tier.CacheWriteTokenPriceMicrocredits < 0 ||
		tier.ReferenceVideoUnitPriceMicrocredits < 0 || tier.ReferenceVideoOutputTokenPriceMicrocredits < 0 {
		return BadAuthRequest("模型积分价格不能小于 0")
	}
	if capability != "video" && (tier.ReferenceVideoUnitPriceMicrocredits != 0 || tier.ReferenceVideoOutputTokenPriceMicrocredits != 0) {
		return BadAuthRequest("只有视频模型可以配置带参考视频的价格")
	}
	if tier.CostPricing != nil && capability != "video" &&
		(tier.CostPricing.ReferenceVideoUnitPriceMicrocredits != 0 || tier.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits != 0) {
		return BadAuthRequest("只有视频模型可以配置带参考视频的成本价")
	}
	if tier.TokenPriceRulesEnabled && len(tier.TokenPriceRules) > model.MaxTokenPriceRules {
		return BadAuthRequest(fmt.Sprintf("分时 Token 规则最多 %d 条", model.MaxTokenPriceRules))
	}
	return nil
}

func validateReferenceVideoTierPrices(enabled bool, tiers []model.ChannelModelPriceTier) error {
	if !enabled {
		return nil
	}
	for _, tier := range tiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.BillingMode == model.BillingModePerSecond && tier.UnitPriceMicrocredits > 0 && tier.ReferenceVideoUnitPriceMicrocredits == 0 {
			return BadAuthRequest("已开启参考视频计费，请为按秒价格档配置带参考视频的每秒价格")
		}
		if tier.BillingMode == model.BillingModeToken && tier.OutputTokenPriceMicrocredits > 0 && tier.ReferenceVideoOutputTokenPriceMicrocredits == 0 {
			return BadAuthRequest("已开启参考视频计费，请为 Token 价格档配置带参考视频的 Token 价格")
		}
		cost := tier.CostPricing
		if !cost.Configured {
			continue
		}
		if tier.BillingMode == model.BillingModePerSecond && cost.UnitPriceMicrocredits > 0 && cost.ReferenceVideoUnitPriceMicrocredits == 0 {
			return BadAuthRequest("已开启参考视频计费，请为按秒价格档配置带参考视频的每秒成本价")
		}
		if tier.BillingMode == model.BillingModeToken && cost.OutputTokenPriceMicrocredits > 0 && cost.ReferenceVideoOutputTokenPriceMicrocredits == 0 {
			return BadAuthRequest("已开启参考视频计费，请为 Token 价格档配置带参考视频的 Token 成本价")
		}
	}
	return nil
}

func channelModelPricingEnabled(row model.ChannelModel) bool {
	ok, err := repository.ChannelPriceConfigured(row.ChannelID, row.ModelKey)
	if err != nil {
		return row.PriceConfigured
	}
	return ok
}
