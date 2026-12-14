package service

import (
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// SyncLogicalModelsFromChannels 失效选路缓存，并把各前台模型的修订合同与供应线路对齐（补齐 imageParameters / presets）。
func SyncLogicalModelsFromChannels() (int, error) {
	repaired, err := RepairLogicalModelProductSpecs("system")
	if err != nil {
		return 0, err
	}
	invalidateRouteCatalog()
	return repaired, nil
}

func ListLogicalModels(includeDisabled bool) ([]model.LogicalModel, error) {
	items, err := repository.ListLogicalModels(includeDisabled)
	if err != nil {
		return nil, err
	}
	for i := range items {
		attached, err := attachLogicalModelRoutes(items[i].ID)
		if err != nil {
			return nil, err
		}
		if attached != nil {
			items[i] = *attached
		}
	}
	return items, nil
}

func GetLogicalModel(id string) (*model.LogicalModel, error) {
	return attachLogicalModelRoutes(strings.TrimSpace(id))
}

func SaveLogicalModel(item model.LogicalModel) (*model.LogicalModel, error) {
	item.ModelKey = strings.TrimSpace(item.ModelKey)
	if item.ModelKey == "" {
		return nil, errors.New("模型标识不能为空")
	}
	if item.DisplayName == "" {
		item.DisplayName = item.ModelKey
	}
	currency, err := normalizePriceCurrency(item.PriceCurrency)
	if err != nil {
		return nil, err
	}
	item.PriceCurrency = currency
	if item.BillingMode == "" {
		item.BillingMode = model.BillingModeFixedRequest
	}
	item.PricePolicy = model.NormalizePricePolicy(item.PricePolicy)
	if item.PricePolicy != model.PricePolicyUnified && item.PricePolicy != model.PricePolicyChannel {
		return nil, errors.New("价格策略无效")
	}
	if item.PricePolicy != model.PricePolicyUnified {
		// 跟随渠道：售价权威在渠道档，逻辑模型不维护平行价。
		item.PriceTiers = nil
	} else {
		for i := range item.PriceTiers {
			tier := &item.PriceTiers[i]
			if tier.BillingMode == "" {
				tier.BillingMode = item.BillingMode
			}
			if tier.UnitPriceMicrocredits > 0 || tier.ImagePricing != nil || tier.OutputTokenPriceMicrocredits > 0 {
				tier.PriceConfigured = true
			}
			if !tier.Enabled && tier.ID == "" {
				tier.Enabled = true
			}
		}
	}
	routes := item.Routes
	submittedSpec := item.CapabilitySpec
	submittedDefaults := item.DefaultOptions
	item.Routes = nil
	item.CapabilitySpec = nil
	item.DefaultOptions = nil
	item.ID = strings.TrimSpace(item.ID)
	if item.ID != "" {
		existing, err := repository.GetLogicalModelByID(item.ID)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, errors.New("模型不存在")
		}
		// 管理端 JSON 不含 revision 序号。保存前保留，避免把版本打回 0 后无法再追加线路。
		item.RevisionSequence = existing.RevisionSequence
		item.CreatedAt = existing.CreatedAt
		item.ActiveRevisionID = existing.ActiveRevisionID
	}
	if err := repository.SaveLogicalModel(&item); err != nil {
		return nil, err
	}
	if routes != nil {
		specJSON, defaultsJSON, err := resolveLogicalRevisionContract(item.Capability, item.Enabled, routes, submittedSpec, submittedDefaults)
		if err != nil {
			return nil, err
		}
		saved, err := repository.ReplaceLogicalModelRoutes(item.ID, routes, "admin", specJSON, defaultsJSON)
		if err != nil {
			return nil, err
		}
		item = *saved
	}
	invalidateRouteCatalog()
	return attachLogicalModelRoutes(item.ID)
}

// resolveLogicalRevisionContract 优先使用管理端提交的 CapabilitySpec/defaultOptions；未提交时从供应线路投影。
func resolveLogicalRevisionContract(capability string, enabled bool, routes []model.LogicalModelRoute, rawSpec, rawDefaults json.RawMessage) (string, string, error) {
	capability = normalizeCapability(capability)
	if capability == "" {
		return "", "", BadAuthRequest("逻辑模型能力类型无效")
	}
	routeSpecs, err := collectEnabledRouteCapabilitySpecs(capability, routes)
	if err != nil {
		return "", "", err
	}
	if len(routeSpecs) == 0 {
		if enabled {
			return "", "", BadAuthRequest("启用前台模型前至少需要一条已启用的供应线路")
		}
		if len(rawSpec) == 0 || strings.TrimSpace(string(rawSpec)) == "" || string(rawSpec) == "null" {
			specJSON, marshalErr := json.Marshal(CapabilitySpec{Version: 1, Capability: capability})
			if marshalErr != nil {
				return "", "", marshalErr
			}
			return string(specJSON), "{}", nil
		}
	}
	var product CapabilitySpec
	if len(rawSpec) > 0 && strings.TrimSpace(string(rawSpec)) != "" && string(rawSpec) != "null" {
		decoded, decodeErr := DecodeCapabilitySpec(string(rawSpec))
		if decodeErr != nil {
			return "", "", BadAuthRequest("CapabilitySpec 无效：" + decodeErr.Error())
		}
		normalized, normErr := NormalizeCapabilitySpec(decoded)
		if normErr != nil {
			return "", "", BadAuthRequest(normErr.Error())
		}
		if normalizeCapability(normalized.Capability) != capability {
			return "", "", BadAuthRequest("前台模型类型与能力合同不一致")
		}
		if len(routeSpecs) > 0 {
			if err := validateProductSpecWithinRoutes(normalized, routeSpecs); err != nil {
				return "", "", err
			}
		}
		product = normalized
	} else {
		if len(routeSpecs) == 0 {
			return "", "", BadAuthRequest("缺少能力合同，且无法从供应线路投影")
		}
		product = capabilitySpecWithRoutePresets(routeSpecs[0], routeSpecs)
		if err := validateProductSpecWithinRoutes(product, routeSpecs); err != nil {
			return "", "", err
		}
	}
	if len(routeSpecs) > 0 {
		product = capabilitySpecWithRoutePresets(product, routeSpecs)
	}
	specJSON, err := json.Marshal(product)
	if err != nil {
		return "", "", err
	}
	defaults := map[string]any{}
	if len(rawDefaults) > 0 && strings.TrimSpace(string(rawDefaults)) != "" && string(rawDefaults) != "null" {
		if err := json.Unmarshal(rawDefaults, &defaults); err != nil {
			return "", "", BadAuthRequest("defaultOptions 无效")
		}
	}
	normalizedDefaults, err := normalizeLogicalDefaults(product, defaults)
	if err != nil {
		return "", "", err
	}
	defaultsJSON, err := json.Marshal(normalizedDefaults)
	if err != nil {
		return "", "", err
	}
	return string(specJSON), string(defaultsJSON), nil
}

func collectEnabledRouteCapabilitySpecs(capability string, routes []model.LogicalModelRoute) ([]CapabilitySpec, error) {
	routeSpecs := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		cmID := strings.TrimSpace(route.ChannelModelID)
		if cmID == "" || !route.Enabled {
			continue
		}
		cm, found, err := repository.GetChannelModelByID(cmID)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, BadAuthRequest("供应线路引用的渠道模型不存在")
		}
		if err := repository.AttachChannelModelPriceTiers(&cm); err != nil {
			return nil, err
		}
		spec, err := channelModelCapabilitySpec(cm)
		if err != nil {
			return nil, err
		}
		if normalizeCapability(spec.Capability) != capability && capability != "workflow" {
			return nil, BadAuthRequest("供应线路能力类型与前台模型不一致")
		}
		routeSpecs = append(routeSpecs, spec)
	}
	return routeSpecs, nil
}

// projectLogicalRevisionContract 从供应线路投影前台能力合同（未提交 CapabilitySpec 时的回退）。
func projectLogicalRevisionContract(capability string, routes []model.LogicalModelRoute) (string, string, error) {
	return resolveLogicalRevisionContract(capability, true, routes, nil, nil)
}

func attachLogicalModelRoutes(id string) (*model.LogicalModel, error) {
	item, err := repository.GetLogicalModelByID(id)
	if err != nil || item == nil {
		return item, err
	}
	if strings.TrimSpace(item.ActiveRevisionID) == "" {
		item.Routes = []model.LogicalModelRoute{}
		return item, nil
	}
	graph, err := repository.LoadLogicalModelGraphByID(item.ID)
	if err != nil {
		return nil, err
	}
	if graph == nil {
		item.Routes = []model.LogicalModelRoute{}
		return item, nil
	}
	item.Routes = graph.Routes
	if raw := strings.TrimSpace(graph.Revision.CapabilitySpecJSON); raw != "" {
		item.CapabilitySpec = json.RawMessage(raw)
	}
	if raw := strings.TrimSpace(graph.Revision.DefaultOptionsJSON); raw != "" {
		item.DefaultOptions = json.RawMessage(raw)
	} else {
		item.DefaultOptions = json.RawMessage("{}")
	}
	return item, nil
}

// RepairLogicalModelProductSpecs 按当前供应线路重算各前台模型的 capability spec 修订（仅内容变化时追加 revision）。
func RepairLogicalModelProductSpecs(createdBy string) (int, error) {
	items, err := repository.ListLogicalModels(true)
	if err != nil {
		return 0, err
	}
	repaired := 0
	for _, item := range items {
		graph, err := repository.LoadLogicalModelGraphByID(item.ID)
		if err != nil {
			return repaired, err
		}
		if graph == nil || strings.TrimSpace(graph.Revision.ID) == "" || len(graph.Routes) == 0 {
			continue
		}
		routeSpecs, err := collectEnabledRouteCapabilitySpecs(item.Capability, graph.Routes)
		if err != nil || len(routeSpecs) == 0 {
			continue
		}
		raw := strings.TrimSpace(graph.Revision.CapabilitySpecJSON)
		product := CapabilitySpec{Version: 1, Capability: normalizeCapability(item.Capability)}
		if raw != "" {
			decoded, decodeErr := DecodeCapabilitySpec(raw)
			if decodeErr == nil {
				product = decoded
			}
		}
		next := capabilitySpecWithRoutePresets(product, routeSpecs)
		nextJSON, err := json.Marshal(next)
		if err != nil {
			return repaired, err
		}
		if raw == string(nextJSON) {
			continue
		}
		defaultsJSON := strings.TrimSpace(graph.Revision.DefaultOptionsJSON)
		if defaultsJSON == "" {
			defaultsJSON = "{}"
		}
		if _, err := repository.ReplaceLogicalModelRoutes(item.ID, graph.Routes, createdBy, string(nextJSON), defaultsJSON); err != nil {
			return repaired, err
		}
		repaired++
	}
	return repaired, nil
}

func DeleteLogicalModel(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("模型 ID 无效")
	}
	return repository.DeleteLogicalModel(id)
}

func AdminFinanceKPI(limit int) (map[string]any, error) {
	if limit <= 0 {
		limit = 5000
	}
	orders, err := repository.ListSettledBillingOrders(limit)
	if err != nil {
		return nil, err
	}
	return FinanceKPIFromOrders(orders), nil
}
