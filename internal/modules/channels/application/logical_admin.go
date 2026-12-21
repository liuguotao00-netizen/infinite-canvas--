package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/shared/billingrules"
)

const maxLogicalModelTokenPriceMicrocredits = int64(1_000_000) * creditsScale

func (svc Service) loadAdminSystemChannelChecked(store *gorm.DB, channelID string) (channelsdto.ModelChannel, error) {
	channelID = strings.TrimSpace(channelID)
	channel, found, err := channelsrepository.NewStore(store).GetModelChannel(channelID)
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	if !found {
		return channelsdto.ModelChannel{}, settingsservice.BadRequest("渠道不存在")
	}
	return channelssvc.NormalizeModelChannel(channel), nil
}

func validateTokenPrices(capability string, inputPrice, outputPrice, cachedPrice, cacheWritePrice int64) error {
	if inputPrice < 0 || outputPrice < 0 || cachedPrice < 0 || cacheWritePrice < 0 {
		return settingsservice.BadRequest("模型积分价格不能小于 0")
	}
	if capability == "video" && (inputPrice != 0 || cachedPrice != 0 || cacheWritePrice != 0) {
		return settingsservice.BadRequest("视频 Token 仅按视频用量计费，输入和缓存 Token 价格必须为 0")
	}
	if inputPrice > maxLogicalModelTokenPriceMicrocredits || outputPrice > maxLogicalModelTokenPriceMicrocredits || cachedPrice > maxLogicalModelTokenPriceMicrocredits || cacheWritePrice > maxLogicalModelTokenPriceMicrocredits {
		return settingsservice.BadRequest("Token 每百万用量价格不能超过 1,000,000 积分")
	}
	return nil
}

// AdminLogicalModels 返回全部前台逻辑模型（含停用）及线路诊断；损坏配置保留可见便于修复。
func (svc Service) AdminLogicalModels(actor Actor) ([]channelssvc.AdminLogicalModel, error) {
	store := svc.store
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	items, err := channelsrepository.NewStore(store).ListLogicalModels(true)
	if err != nil {
		return nil, err
	}
	graphs, err := channelsrepository.NewStore(store).LogicalModelGraphs(items, true)
	if err != nil {
		return nil, err
	}
	systemChannelIDs := make([]string, 0)
	for _, graph := range graphs {
		if graph == nil {
			continue
		}
		for _, channelModel := range graph.ChannelModels {
			systemChannelIDs = append(systemChannelIDs, channelModel.ChannelID)
		}
	}
	systemChannels, err := channelsrepository.NewStore(store).SystemChannelsByIDs(systemChannelIDs, true)
	if err != nil {
		return nil, err
	}
	systemChannelByID := make(map[string]channelsdto.ModelChannel, len(systemChannels))
	for _, channel := range systemChannels {
		systemChannelByID[channel.ID] = channel
	}
	result := make([]channelssvc.AdminLogicalModel, 0, len(items))
	for _, item := range items {
		graph := graphs[item.ID]
		if graph == nil || graph.Revision == nil {
			continue
		}
		admin, buildErr := channelssvc.BuildAdminLogicalModel(item, graph, systemChannelByID)
		if buildErr != nil {
			result = append(result, channelssvc.AdminLogicalModel{
				PublicLogicalModel: channelssvc.PublicLogicalModel{ID: item.ID, Code: item.Code, Name: item.Name, Capability: item.Capability, Available: false},
				Enabled:            item.Enabled,
				ActiveRevisionID:   graph.Revision.ID,
				RevisionVersion:    graph.Revision.Version,
				ConfigurationError: buildErr.Error(),
				Routes:             []channelssvc.AdminLogicalRoute{},
			})
			continue
		}
		result = append(result, *admin)
	}
	return result, nil
}

// SaveAdminLogicalModel 保存前台模型、能力合同与供应线路（单事务），并写入审计。
func (svc Service) SaveAdminLogicalModel(actor Actor, id string, req channelssvc.LogicalModelRequest) (*channelssvc.AdminLogicalModel, error) {
	store := svc.store
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	item, revision, routes, creating, err := svc.logicalModelBundle(store, actor, id, req)
	if err != nil {
		return nil, err
	}
	if err := channelsrepository.NewStore(store).SaveLogicalModelBundle(item, revision, routes, creating); err != nil {
		return nil, err
	}
	svc.InvalidateCatalog()
	action := "logical_model.update"
	if creating {
		action = "logical_model.create"
	}
	// 模型、版本和路由属于后台关键配置，保存成功却缺失审计记录不能静默返回成功。
	if err := svc.appendAudit(map[string]any{"revisionId": revision.ID, "routeCount": len(routes)}, actor.ID, action, "logical_model", item.ID, "保存前台模型及供应线路"); err != nil {
		return nil, err
	}
	graph, err := channelsrepository.NewStore(store).LoadLogicalModelGraph(item.ID, true)
	if err != nil {
		return nil, err
	}
	channelIDs := make([]string, 0, len(graph.ChannelModels))
	for _, channelModel := range graph.ChannelModels {
		channelIDs = append(channelIDs, channelModel.ChannelID)
	}
	systemChannels, err := channelsrepository.NewStore(store).SystemChannelsByIDs(channelIDs, true)
	if err != nil {
		return nil, err
	}
	systemChannelByID := make(map[string]channelsdto.ModelChannel, len(systemChannels))
	for _, channel := range systemChannels {
		systemChannelByID[channel.ID] = channel
	}
	return channelssvc.BuildAdminLogicalModel(*item, graph, systemChannelByID)
}

// DeleteAdminLogicalModel 归档前台模型；系统同步项与被进行中任务引用的模型拒绝删除。
func (svc Service) DeleteAdminLogicalModel(actor Actor, id string, taskUsage func(tx *gorm.DB, id string) (int64, error)) error {
	store := svc.store
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	item, err := channelsrepository.NewStore(store).GetLogicalModel(strings.TrimSpace(id))
	if channelssvc.LogicalModelNotFound(err) {
		return settingsservice.BadRequest("前台模型不存在或已删除")
	}
	if err != nil {
		return err
	}
	if item.ArchivedAt != nil {
		return settingsservice.BadRequest("前台模型不存在或已删除")
	}
	if item.SourceChannelModelID != "" {
		return settingsservice.BadRequest("该前台模型由系统渠道自动同步，请在系统渠道模型中停用")
	}
	if err := channelsrepository.NewStore(store).ArchiveLogicalModel(taskUsage, item.ID, actor.ID, time.Now()); err != nil {
		if errors.Is(err, channelsrepository.ErrLogicalModelInUse) {
			return settingsservice.BadRequest("前台模型仍被排队中或进行中任务使用，请等待任务结束后再归档")
		}
		if channelssvc.LogicalModelNotFound(err) {
			return settingsservice.BadRequest("前台模型不存在或已删除")
		}
		return err
	}
	_ = svc.appendAudit(map[string]any{"code": item.Code, "name": item.Name}, actor.ID, "logical_model.archive", "logical_model", item.ID, "归档前台模型")
	svc.InvalidateCatalog()
	return nil
}

// SimulateLogicalModelRoute 用给定意图模拟前台模型的路由匹配与候选项。
func (svc Service) SimulateLogicalModelRoute(actor Actor, id string, intent channelssvc.ModelRequestIntent) (*channelssvc.RouteSimulationResult, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[id]
	if !ok {
		return nil, settingsservice.BadRequest("前台模型未启用或尚未发布")
	}
	intent.Options = channelssvc.MergeIntentDefaults(intent.Options, cached.Defaults)
	return &channelssvc.RouteSimulationResult{ProductMatch: MatchCapability(cached.ProductSpec, intent), Candidates: sortedRouteDiagnostics(cached.Routes, intent)}, nil
}

func (svc Service) logicalModelBundle(store *gorm.DB, actor Actor, id string, req channelssvc.LogicalModelRequest) (*channelsdto.LogicalModel, *channelsdto.LogicalModelRevision, []channelsdto.LogicalModelRoute, bool, error) {
	code := strings.ToLower(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	capability := channelssvc.NormalizeCapability(req.Capability)
	if !channelssvc.LogicalModelCodePattern.MatchString(code) {
		return nil, nil, nil, false, settingsservice.BadRequest("模型 code 需为 2-80 位小写字母、数字、点、下划线或连字符")
	}
	if name == "" || len([]rune(name)) > 120 {
		return nil, nil, nil, false, settingsservice.BadRequest("请填写 1-120 个字符的模型名称")
	}
	sourceChannelModelID := strings.TrimSpace(req.SourceChannelModelID)
	if sourceChannelModelID != "" {
		source, sourceErr := channelssvc.GetChannelModelForLogicalRoute(store, sourceChannelModelID)
		if sourceErr != nil {
			return nil, nil, nil, false, settingsservice.BadRequest("系统渠道模型不存在")
		}
		if _, channelErr := svc.loadAdminSystemChannelChecked(store, source.ChannelID); channelErr != nil {
			return nil, nil, nil, false, settingsservice.BadRequest("前台模型只能同步系统渠道模型")
		}
		capability = channelssvc.NormalizeCapability(source.Capability)
		profile, err := svc.normalizedChannelModelCapability(source)
		if err != nil {
			return nil, nil, nil, false, err
		}
		derivedSpec, specErr := channelssvc.CapabilitySpecFromModelCapabilityConfig(profile, capability)
		if specErr != nil {
			return nil, nil, nil, false, specErr
		}
		derivedSpec = channelssvc.CapabilitySpecWithPriceTiers(derivedSpec, *source)
		derivedDefaults, defaultsErr := channelssvc.ChannelModelDefaultOptions(*source, derivedSpec, profile)
		if defaultsErr != nil {
			return nil, nil, nil, false, defaultsErr
		}
		if len(req.Routes) == 0 {
			req.CapabilitySpec = derivedSpec
			req.DefaultOptions = derivedDefaults
			req.Routes = []channelssvc.LogicalRouteRequest{{ChannelModelID: source.ID, Enabled: true, Priority: 100, Weight: 100}}
		}
		req.PricePolicy = "channel"
		req.BillingMode = billingModeFixedRequest
		req.UnitPriceMicrocredits, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits = 0, 0, 0, 0, 0
		// 未完成定价的系统模型仅在后台目录保留同步记录，不能暴露到创作端。
		if strings.TrimSpace(id) == "" {
			req.Enabled = source.Enabled && channelssvc.ChannelModelHasActivePriceTier(*source)
		}
	}
	normalizedSpec, err := channelssvc.NormalizeCapabilitySpec(req.CapabilitySpec)
	if err != nil {
		return nil, nil, nil, false, err
	}
	req.CapabilitySpec = normalizedSpec
	if channelssvc.NormalizeCapability(req.CapabilitySpec.Capability) != capability {
		return nil, nil, nil, false, settingsservice.BadRequest("前台模型类型与能力配置不一致")
	}
	normalizedDefaults, err := channelssvc.NormalizeLogicalDefaults(req.CapabilitySpec, req.DefaultOptions)
	if err != nil {
		return nil, nil, nil, false, err
	}
	req.DefaultOptions = normalizedDefaults
	if req.UnitPriceMicrocredits < 0 || req.InputPriceMicrocredits < 0 || req.OutputPriceMicrocredits < 0 || req.CachedPriceMicrocredits < 0 || req.CacheWritePriceMicrocredits < 0 {
		return nil, nil, nil, false, settingsservice.BadRequest("用户价格不能为负数")
	}
	pricePolicy := strings.TrimSpace(req.PricePolicy)
	if pricePolicy != "channel" && pricePolicy != "unified" {
		return nil, nil, nil, false, settingsservice.BadRequest("请选择跟随供应价格或统一定价")
	}
	billingMode := strings.TrimSpace(req.BillingMode)
	if pricePolicy == "channel" {
		billingMode = billingModeFixedRequest
		req.UnitPriceMicrocredits, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits = 0, 0, 0, 0, 0
	} else if billingMode != billingModeFixedRequest && billingMode != billingModePerSecond && billingMode != billingModeToken && billingMode != billingrules.Mode {
		return nil, nil, nil, false, settingsservice.BadRequest("前台模型计费方式仅支持按次、按秒、Token 或图片用量")
	}
	if pricePolicy == "unified" && billingMode == billingModePerSecond && capability != "video" && capability != "audio" {
		return nil, nil, nil, false, settingsservice.BadRequest("只有视频或音频前台模型可以按秒计费")
	}
	if pricePolicy == "unified" && billingMode == billingModeToken {
		if err := validateTokenPrices(capability, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits); err != nil {
			return nil, nil, nil, false, err
		}
	}
	if pricePolicy == "unified" && billingMode == billingrules.Mode {
		if capability != "image" {
			return nil, nil, nil, false, settingsservice.BadRequest("图片用量计费仅适用于图片前台模型")
		}
		if err := billingrules.Validate(ToBillingImagePricing(req.ImagePricing)); err != nil {
			return nil, nil, nil, false, settingsservice.BadRequest(err.Error())
		}
	}
	creating := strings.TrimSpace(id) == ""
	var item *channelsdto.LogicalModel
	if creating {
		id, err = channelssvc.NewLogicalID()
		if err != nil {
			return nil, nil, nil, false, err
		}
		item = &channelsdto.LogicalModel{ID: id, CreatedAt: time.Now()}
	} else {
		item, err = channelsrepository.NewStore(store).GetLogicalModel(id)
		if err != nil {
			return nil, nil, nil, false, err
		}
		if item.ArchivedAt != nil {
			return nil, nil, nil, false, settingsservice.BadRequest("前台模型不存在或已删除")
		}
	}
	item.Code, item.Name, item.Icon, item.Description, item.Capability = code, name, strings.TrimSpace(req.Icon), strings.TrimSpace(req.Description), capability
	if sourceChannelModelID != "" {
		item.SourceChannelModelID = sourceChannelModelID
	}
	item.Enabled, item.SortOrder, item.PricePolicy, item.BillingMode = req.Enabled, req.SortOrder, pricePolicy, billingMode
	item.UnitPriceMicrocredits, item.InputPriceMicrocredits, item.OutputPriceMicrocredits, item.CachedPriceMicrocredits = req.UnitPriceMicrocredits, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits
	item.CacheWritePriceMicrocredits = req.CacheWritePriceMicrocredits
	item.ImagePricing = req.ImagePricing
	item.UpdatedAt = time.Now()
	revisionID, err := channelssvc.NewLogicalID()
	if err != nil {
		return nil, nil, nil, false, err
	}
	specJSON, err := json.Marshal(req.CapabilitySpec)
	if err != nil {
		return nil, nil, nil, false, fmt.Errorf("序列化前台模型能力合同失败：%w", err)
	}
	defaultsJSON, err := json.Marshal(channelssvc.DefaultMap(req.DefaultOptions))
	if err != nil {
		return nil, nil, nil, false, fmt.Errorf("序列化前台模型默认参数失败：%w", err)
	}
	revision := &channelsdto.LogicalModelRevision{ID: revisionID, LogicalModelID: item.ID, CapabilitySpecJSON: string(specJSON), DefaultOptionsJSON: string(defaultsJSON), CreatedBy: actor.ID, CreatedAt: time.Now()}
	routes := make([]channelsdto.LogicalModelRoute, 0, len(req.Routes))
	seenChannelModels := make(map[string]bool, len(req.Routes))
	structuralRouteSpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	settlementRouteSpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	enabledRouteProtocols := make([]string, 0, len(req.Routes))
	for _, input := range req.Routes {
		channelModelID := strings.TrimSpace(input.ChannelModelID)
		if channelModelID == "" || seenChannelModels[channelModelID] {
			return nil, nil, nil, false, settingsservice.BadRequest("供应线路必须选择不重复的渠道模型")
		}
		seenChannelModels[channelModelID] = true
		channelModel, modelErr := channelssvc.GetChannelModelForLogicalRoute(store, channelModelID)
		if modelErr != nil {
			return nil, nil, nil, false, settingsservice.BadRequest("供应线路引用的渠道模型不存在")
		}
		capabilitySpec, specErr := channelssvc.ChannelModelCapabilitySpec(*channelModel)
		if specErr != nil {
			return nil, nil, nil, false, specErr
		}
		if channelssvc.NormalizeCapability(capabilitySpec.Capability) != capability {
			return nil, nil, nil, false, settingsservice.BadRequest("供应线路能力类型与前台模型不一致")
		}
		if input.Enabled {
			enabledRouteProtocols = append(enabledRouteProtocols, channelModel.Protocol)
		}
		if req.Enabled && input.Enabled && input.Weight <= 0 {
			return nil, nil, nil, false, settingsservice.BadRequest("启用供应线路的同级权重必须大于 0")
		}
		if input.Weight < 0 {
			return nil, nil, nil, false, settingsservice.BadRequest("供应线路的同级权重不能为负数")
		}
		if _, channelErr := svc.loadAdminSystemChannelChecked(store, channelModel.ChannelID); channelErr != nil {
			return nil, nil, nil, false, settingsservice.BadRequest("供应线路只能选择系统渠道模型")
		}
		if req.Enabled && input.Enabled && channelModel.Enabled {
			structuralRouteSpecs = append(structuralRouteSpecs, capabilitySpec)
			if pricePolicy != "channel" || channelModel.PriceConfigured {
				settlementRouteSpecs = append(settlementRouteSpecs, capabilitySpec)
			}
		}
		routeID, idErr := channelssvc.NewLogicalID()
		if idErr != nil {
			return nil, nil, nil, false, idErr
		}
		routes = append(routes, channelsdto.LogicalModelRoute{ID: routeID, ChannelModelID: channelModel.ID, Enabled: input.Enabled, Priority: input.Priority, Weight: input.Weight, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	}
	if pricePolicy == "unified" && billingMode == billingModeToken {
		if !channelssvc.SupportsLogicalModelTokenBilling(capability, enabledRouteProtocols) {
			return nil, nil, nil, false, settingsservice.BadRequest("Token 计费仅支持文本和视频前台模型")
		}
	}
	if capability == "image" && len(structuralRouteSpecs) > 0 {
		reconciled := channelssvc.EffectiveImageParameterSpec(req.CapabilitySpec, structuralRouteSpecs)
		if reconciled.ImageParameters != nil {
			if err := channelssvc.ValidateProductSpecWithinRoutes(req.CapabilitySpec, structuralRouteSpecs); err != nil {
				return nil, nil, nil, false, err
			}
			req.CapabilitySpec = reconciled
			encodedSpec, encodeErr := json.Marshal(reconciled)
			if encodeErr != nil {
				return nil, nil, nil, false, encodeErr
			}
			revision.CapabilitySpecJSON = string(encodedSpec)
		}
	}
	if req.Enabled {
		if len(structuralRouteSpecs) == 0 {
			return nil, nil, nil, false, settingsservice.BadRequest("启用前台模型前至少需要一条已启用的供应线路")
		}
		if err := channelssvc.ValidateProductSpecWithinRoutes(req.CapabilitySpec, structuralRouteSpecs); err != nil {
			return nil, nil, nil, false, err
		}
		if availabilityError := channelssvc.LogicalModelAvailabilityError(pricePolicy, req.CapabilitySpec, structuralRouteSpecs, settlementRouteSpecs); availabilityError != "" {
			return nil, nil, nil, false, settingsservice.BadRequest(availabilityError)
		}
	}
	return item, revision, routes, creating, nil
}

func sortedRouteDiagnostics(routes []channelssvc.CachedLogicalRoute, intent channelssvc.ModelRequestIntent) []channelssvc.RouteSimulationCandidate {
	result := make([]channelssvc.RouteSimulationCandidate, 0, len(routes))
	poolPriority := math.MinInt
	for _, route := range routes {
		match := MatchCapability(route.CapabilitySpec, intent)
		if route.Route.Enabled && route.Route.Weight > 0 && match.Matched && route.Route.Priority > poolPriority {
			poolPriority = route.Route.Priority
		}
		result = append(result, channelssvc.RouteSimulationCandidate{
			RouteID: route.Route.ID, ChannelModelID: route.ChannelModel.ID,
			ChannelModelKey: route.ChannelModel.ModelKey, ChannelModelName: route.ChannelModel.DisplayName,
			Priority: route.Route.Priority, Weight: route.Route.Weight, Enabled: route.Route.Enabled,
			Matched: match.Matched, Blocked: false, Reasons: match.Reasons,
		})
	}
	for index := range result {
		result[index].InPool = result[index].Enabled && result[index].Weight > 0 && result[index].Matched && !result[index].Blocked && result[index].Priority == poolPriority
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Priority > result[j].Priority })
	return result
}
