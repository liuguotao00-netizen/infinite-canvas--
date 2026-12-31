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
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

const maxLogicalModelTokenPriceMicrocredits = int64(1_000_000) * creditsScale

func (svc Service) loadAdminSystemChannelChecked(store *gorm.DB, channelID string) (channelsdto.ModelChannel, error) {
	channelID = strings.TrimSpace(channelID)
	channel, found, err := channelsrepository.NewStore(store).GetModelChannelMeta(channelID)
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	if !found {
		return channelsdto.ModelChannel{}, kernel.BadRequest("渠道不存在")
	}
	return channelssvc.NormalizeModelChannel(channel), nil
}

func validateTokenPrices(capability string, inputPrice, outputPrice, cachedPrice, cacheWritePrice int64) error {
	if inputPrice < 0 || outputPrice < 0 || cachedPrice < 0 || cacheWritePrice < 0 {
		return kernel.BadRequest("模型积分价格不能小于 0")
	}
	if capability == "video" && (inputPrice != 0 || cachedPrice != 0 || cacheWritePrice != 0) {
		return kernel.BadRequest("视频 Token 仅按视频用量计费，输入和缓存 Token 价格必须为 0")
	}
	if inputPrice > maxLogicalModelTokenPriceMicrocredits || outputPrice > maxLogicalModelTokenPriceMicrocredits || cachedPrice > maxLogicalModelTokenPriceMicrocredits || cacheWritePrice > maxLogicalModelTokenPriceMicrocredits {
		return kernel.BadRequest("Token 每百万用量价格不能超过 1,000,000 积分")
	}
	return nil
}

func validateUnifiedLogicalModelPricing(capability, billingMode string, req *channelssvc.LogicalModelRequest) error {
	if req == nil {
		return kernel.BadRequest("缺少前台模型定价配置")
	}
	capability = channelssvc.NormalizeCapability(capability)
	switch billingMode {
	case billingModeFixedRequest, billingModePerSecond, billingModeToken, billingrules.Mode:
	default:
		return kernel.BadRequest("前台模型计费方式仅支持按次、按秒、Token 或图片用量")
	}
	if billingMode == billingModePerSecond && capability != "video" && capability != "audio" {
		return kernel.BadRequest("只有视频或音频前台模型可以按秒计费")
	}
	if billingMode == billingModeToken {
		if err := validateTokenPrices(capability, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits); err != nil {
			return err
		}
		if capability == "video" {
			if req.OutputPriceMicrocredits <= 0 {
				return kernel.BadRequest("视频 Token 计费需配置有效的输出 Token 单价")
			}
		} else if req.InputPriceMicrocredits <= 0 && req.OutputPriceMicrocredits <= 0 {
			return kernel.BadRequest("Token 计费需配置有效的输入或输出 Token 单价")
		}
		req.UnitPriceMicrocredits = 0
		req.ImagePricing = nil
	} else {
		req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits = 0, 0, 0, 0
	}
	if billingMode == billingrules.Mode {
		if capability != "image" {
			return kernel.BadRequest("图片用量计费仅适用于图片前台模型")
		}
		if err := billingrules.Validate(ToBillingImagePricing(req.ImagePricing)); err != nil {
			return kernel.BadRequest(err.Error())
		}
		req.UnitPriceMicrocredits = 0
	} else {
		req.ImagePricing = nil
	}
	if billingMode == billingModeFixedRequest || billingMode == billingModePerSecond {
		if req.UnitPriceMicrocredits <= 0 {
			return kernel.BadRequest("统一价需配置有效的用户售价")
		}
		if req.UnitPriceMicrocredits > maxLogicalModelTokenPriceMicrocredits {
			return kernel.BadRequest("模型积分单价超出允许上限")
		}
	}
	if capability != "video" || (billingMode != billingModePerSecond && billingMode != billingModeToken) {
		req.ReferenceVideoBilling = false
		req.ReferenceVideoUnitPriceMicrocredits, req.ReferenceVideoOutputTokenPriceMicrocredits = 0, 0
	} else {
		if req.ReferenceVideoUnitPriceMicrocredits < 0 || req.ReferenceVideoOutputTokenPriceMicrocredits < 0 {
			return kernel.BadRequest("模型积分价格不能小于 0")
		}
		if req.ReferenceVideoUnitPriceMicrocredits > maxLogicalModelTokenPriceMicrocredits || req.ReferenceVideoOutputTokenPriceMicrocredits > maxLogicalModelTokenPriceMicrocredits {
			return kernel.BadRequest("模型积分单价超出允许上限")
		}
		if req.ReferenceVideoBilling {
			if billingMode == billingModePerSecond && req.UnitPriceMicrocredits > 0 && req.ReferenceVideoUnitPriceMicrocredits <= 0 {
				return kernel.BadRequest("已开启参考视频计费，请配置带参考视频的每秒售价")
			}
			if billingMode == billingModeToken && req.OutputPriceMicrocredits > 0 && req.ReferenceVideoOutputTokenPriceMicrocredits <= 0 {
				return kernel.BadRequest("已开启参考视频计费，请配置带参考视频的视频 Token 售价")
			}
		} else {
			req.ReferenceVideoUnitPriceMicrocredits, req.ReferenceVideoOutputTokenPriceMicrocredits = 0, 0
		}
	}
	return nil
}

// AdminLogicalModels 返回全部前台逻辑模型（含停用）及线路诊断；损坏配置保留可见便于修复。
func (svc Service) AdminLogicalModels(actor Actor) ([]channelssvc.AdminLogicalModel, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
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
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	item, revision, routes, creating, err := svc.logicalModelBundle(store, actor, id, req)
	if err != nil {
		return nil, err
	}
	action := "logical_model.update"
	if creating {
		action = "logical_model.create"
	}
	// 模型、版本和路由属于后台关键配置：保存与审计同事务，缺失审计则整体回滚。
	err = svc.mutateCatalog(actor, action, "logical_model", item.ID, "保存前台模型及供应线路", map[string]any{"revisionId": revision.ID, "routeCount": len(routes)}, func(tx *gorm.DB) error {
		return channelsrepository.NewStore(tx).SaveLogicalModelBundle(item, revision, routes, creating)
	})
	if err != nil {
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
	if err := requireAdminChannelActor(actor); err != nil {
		return err
	}
	item, err := channelsrepository.NewStore(store).GetLogicalModel(strings.TrimSpace(id))
	if channelssvc.LogicalModelNotFound(err) {
		return kernel.BadRequest("前台模型不存在或已删除")
	}
	if err != nil {
		return err
	}
	if item.ArchivedAt != nil {
		return kernel.BadRequest("前台模型不存在或已删除")
	}
	if item.SourceChannelModelID != "" {
		return kernel.BadRequest("该前台模型由系统渠道自动同步，请在系统渠道模型中停用")
	}
	if err := svc.mutateCatalog(actor, "logical_model.archive", "logical_model", item.ID, "归档前台模型", map[string]any{"code": item.Code, "name": item.Name}, func(tx *gorm.DB) error {
		return channelsrepository.NewStore(tx).ArchiveLogicalModel(taskUsage, item.ID, actor.ID, time.Now())
	}); err != nil {
		if errors.Is(err, channelsrepository.ErrLogicalModelInUse) {
			return kernel.BadRequest("前台模型仍被排队中或进行中任务使用，请等待任务结束后再归档")
		}
		if channelssvc.LogicalModelNotFound(err) {
			return kernel.BadRequest("前台模型不存在或已删除")
		}
		return err
	}
	return nil
}

// PreviewLogicalModelCapability 基于所选供应线路计算逻辑模型能力并集/交集边界（与保存校验共用 LogicalCapabilityBounds）。
func (svc Service) PreviewLogicalModelCapability(actor Actor, req channelssvc.LogicalCapabilityPreviewRequest) (*channelssvc.LogicalCapabilityPreviewResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	capability := channelssvc.NormalizeCapability(req.Capability)
	if capability == "" {
		return nil, kernel.BadRequest("请选择有效的模型能力类型")
	}
	pricePolicy := strings.ToLower(strings.TrimSpace(req.PricePolicy))
	if pricePolicy == "" {
		pricePolicy = "channel"
	}
	billingMode := strings.ToLower(strings.TrimSpace(req.BillingMode))
	if billingMode == "" {
		billingMode = billingModeFixedRequest
	}
	probeLogical := channelsdto.LogicalModel{
		Capability:  capability,
		PricePolicy: pricePolicy,
		BillingMode: billingMode,
	}

	seen := make(map[string]bool, len(req.Routes))
	routeViews := make([]channelssvc.LogicalCapabilityPreviewRoute, 0, len(req.Routes))
	structuralSpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	billingReadySpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	structuralCached := make([]channelssvc.CachedLogicalRoute, 0, len(req.Routes))
	billingReadyCached := make([]channelssvc.CachedLogicalRoute, 0, len(req.Routes))
	warnings := make([]string, 0)

	for _, input := range req.Routes {
		channelModelID := strings.TrimSpace(input.ChannelModelID)
		if channelModelID == "" || seen[channelModelID] {
			continue
		}
		seen[channelModelID] = true
		channelModel, modelErr := channelssvc.GetChannelModelForLogicalRoute(svc.store, channelModelID)
		if modelErr != nil {
			warnings = append(warnings, fmt.Sprintf("供应线路 %s 引用的渠道模型不存在或已删除", channelModelID))
			routeViews = append(routeViews, channelssvc.LogicalCapabilityPreviewRoute{
				ChannelModelID: channelModelID,
				Enabled:        input.Enabled,
				Available:      false,
				BillingReady:   false,
				Broken:         true,
				BrokenReason:   "供应线路引用的渠道模型不存在或已删除",
			})
			continue
		}
		spec, specErr := channelssvc.ChannelModelCapabilitySpecForPolicy(*channelModel, pricePolicy)
		if specErr != nil {
			warnings = append(warnings, fmt.Sprintf("渠道模型 %s 能力配置无效：%s", channelModel.ModelKey, specErr.Error()))
			routeViews = append(routeViews, channelssvc.LogicalCapabilityPreviewRoute{
				ChannelModelID: channelModel.ID,
				ChannelID:      channelModel.ChannelID,
				ModelKey:       channelModel.ModelKey,
				DisplayName:    channelModel.DisplayName,
				Enabled:        input.Enabled,
				Available:      false,
				BillingReady:   false,
				Broken:         true,
				BrokenReason:   specErr.Error(),
			})
			continue
		}
		if channelssvc.NormalizeCapability(spec.Capability) != capability {
			warnings = append(warnings, fmt.Sprintf("渠道模型 %s 能力类型（%s）与当前逻辑模型（%s）不一致", channelModel.ModelKey, spec.Capability, capability))
			routeViews = append(routeViews, channelssvc.LogicalCapabilityPreviewRoute{
				ChannelModelID: channelModel.ID,
				ChannelID:      channelModel.ChannelID,
				ModelKey:       channelModel.ModelKey,
				DisplayName:    channelModel.DisplayName,
				Enabled:        input.Enabled,
				Available:      false,
				BillingReady:   false,
				Broken:         true,
				BrokenReason:   "供应线路能力类型与前台模型不一致",
				CapabilitySpec: spec,
			})
			continue
		}
		channel, channelErr := svc.loadAdminSystemChannelChecked(svc.store, channelModel.ChannelID)
		channelReady := channelErr == nil && channel.Enabled
		routeAvailable := input.Enabled && input.Weight > 0 && channelModel.Enabled && channelReady
		billingReady := routeAvailable && channelssvc.LogicalModelRouteBillingReady(probeLogical, *channelModel)
		if routeAvailable {
			structuralSpecs = append(structuralSpecs, spec)
			cachedRoute := channelssvc.CachedLogicalRoute{
				Route:          channelsdto.LogicalModelRoute{ChannelModelID: channelModel.ID, Enabled: input.Enabled, Priority: input.Priority, Weight: input.Weight},
				CapabilitySpec: spec,
				ChannelModel:   *channelModel,
				VideoDraft:     channelssvc.RouteVideoDraft(*channelModel),
			}
			structuralCached = append(structuralCached, cachedRoute)
			if billingReady {
				billingReadySpecs = append(billingReadySpecs, spec)
				billingReadyCached = append(billingReadyCached, cachedRoute)
			} else {
				warnings = append(warnings, fmt.Sprintf("渠道模型 %s 未满足当前计费策略（%s）的价档/成本配置，启用后将无法参与结算路由", channelModel.ModelKey, pricePolicy))
			}
		}
		routeViews = append(routeViews, channelssvc.LogicalCapabilityPreviewRoute{
			ChannelModelID: channelModel.ID,
			ChannelID:      channelModel.ChannelID,
			ModelKey:       channelModel.ModelKey,
			DisplayName:    channelModel.DisplayName,
			Enabled:        input.Enabled,
			Available:      routeAvailable,
			BillingReady:   billingReady,
			CapabilitySpec: spec,
		})
	}

	activeSpecs := billingReadySpecs
	activeCached := billingReadyCached
	if len(billingReadySpecs) == 0 {
		if len(structuralSpecs) > 0 {
			warnings = append(warnings, "当前没有满足计费条件的可用供应线路，启用前台模型前请先补齐对应价档或成本价档")
			activeSpecs = structuralSpecs
			activeCached = structuralCached
		} else if len(routeViews) > 0 {
			warnings = append(warnings, "当前没有已启用的可用供应线路")
		}
	}
	bounds := channelssvc.LogicalCapabilityBounds(activeSpecs)
	if bounds.Capability == "" {
		bounds.Capability = capability
		bounds.Union.Capability = capability
		bounds.Intersection.Capability = capability
	}
	videoDraft := channelssvc.PublicLogicalVideoDraft(channelssvc.CachedLogicalModel{
		Model:       probeLogical,
		ProductSpec: bounds.Union,
		Routes:      activeCached,
	}, nil)
	return &channelssvc.LogicalCapabilityPreviewResponse{
		Capability:       capability,
		Union:            bounds.Union,
		Intersection:     bounds.Intersection,
		VideoDraft:       videoDraft,
		ActiveRouteCount: len(billingReadySpecs),
		TotalRouteCount:  len(routeViews),
		RouteSpecs:       routeViews,
		Warnings:         warnings,
	}, nil
}

// SimulateLogicalModelRoute 用给定意图模拟前台模型的路由匹配与候选项。
func (svc Service) SimulateLogicalModelRoute(actor Actor, id string, intent channelssvc.ModelRequestIntent) (*channelssvc.RouteSimulationResult, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	snapshot, err := svc.getRouteCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[id]
	if !ok {
		return nil, kernel.BadRequest("前台模型未启用或尚未发布")
	}
	rawUserVQuality := intentOptionString(intent.Options, "vquality")
	intent.Options = channelssvc.MergeIntentDefaults(intent.Options, cached.Defaults)
	if intent.VideoDraft != nil {
		intent = preserveRawUserVQuality(intent, rawUserVQuality)
	}
	return &channelssvc.RouteSimulationResult{ProductMatch: MatchCapability(cached.ProductSpec, intent), Candidates: svc.sortedRouteDiagnostics(cached, intent, rawUserVQuality)}, nil
}

func (svc Service) logicalModelBundle(store *gorm.DB, actor Actor, id string, req channelssvc.LogicalModelRequest) (*channelsdto.LogicalModel, *channelsdto.LogicalModelRevision, []channelsdto.LogicalModelRoute, bool, error) {
	code := strings.ToLower(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	capability := channelssvc.NormalizeCapability(req.Capability)
	if !channelssvc.LogicalModelCodePattern.MatchString(code) {
		return nil, nil, nil, false, kernel.BadRequest("模型 code 需为 2-80 位小写字母、数字、点、下划线或连字符")
	}
	if name == "" || len([]rune(name)) > 120 {
		return nil, nil, nil, false, kernel.BadRequest("请填写 1-120 个字符的模型名称")
	}
	sourceChannelModelID := strings.TrimSpace(req.SourceChannelModelID)
	if sourceChannelModelID != "" {
		source, sourceErr := channelssvc.GetChannelModelForLogicalRoute(store, sourceChannelModelID)
		if sourceErr != nil {
			return nil, nil, nil, false, kernel.BadRequest("系统渠道模型不存在")
		}
		if _, channelErr := svc.loadAdminSystemChannelChecked(store, source.ChannelID); channelErr != nil {
			return nil, nil, nil, false, kernel.BadRequest("前台模型只能同步系统渠道模型")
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
		derivedSpec = channelssvc.CapabilitySpecWithPriceTiers(derivedSpec, *source, req.PricePolicy)
		derivedDefaults, defaultsErr := channelssvc.ChannelModelDefaultOptions(*source, derivedSpec, profile)
		if defaultsErr != nil {
			return nil, nil, nil, false, defaultsErr
		}
		if len(req.Routes) == 0 {
			req.CapabilitySpec = derivedSpec
			req.DefaultOptions = derivedDefaults
			req.Routes = []channelssvc.LogicalRouteRequest{{ChannelModelID: source.ID, Enabled: true, Priority: 100, Weight: 100}}
		}
		// 来源同步仅在未显式选择价格策略时默认跟随渠道价；不得静默覆写已选 unified 策略与统一价字段。
		if strings.TrimSpace(req.PricePolicy) == "" {
			req.PricePolicy = "channel"
		}
		// 未完成定价的系统模型仅在后台目录保留同步记录，不能暴露到创作端；仅成本档线路可供统一价使用。
		if strings.TrimSpace(id) == "" {
			req.Enabled = source.Enabled && (channelssvc.ChannelModelHasActivePriceTier(*source) || channelssvc.ChannelModelHasConfiguredCostTier(*source))
		}
	}
	normalizedSpec, err := channelssvc.NormalizeCapabilitySpec(req.CapabilitySpec)
	if err != nil {
		return nil, nil, nil, false, err
	}
	req.CapabilitySpec = normalizedSpec
	if channelssvc.NormalizeCapability(req.CapabilitySpec.Capability) != capability {
		return nil, nil, nil, false, kernel.BadRequest("前台模型类型与能力配置不一致")
	}
	normalizedDefaults, err := channelssvc.NormalizeLogicalDefaults(req.CapabilitySpec, req.DefaultOptions)
	if err != nil {
		return nil, nil, nil, false, err
	}
	req.DefaultOptions = normalizedDefaults
	if req.UnitPriceMicrocredits < 0 || req.InputPriceMicrocredits < 0 || req.OutputPriceMicrocredits < 0 || req.CachedPriceMicrocredits < 0 || req.CacheWritePriceMicrocredits < 0 ||
		req.ReferenceVideoUnitPriceMicrocredits < 0 || req.ReferenceVideoOutputTokenPriceMicrocredits < 0 {
		return nil, nil, nil, false, kernel.BadRequest("用户价格不能为负数")
	}
	pricePolicy := strings.ToLower(strings.TrimSpace(req.PricePolicy))
	if pricePolicy == "" {
		pricePolicy = "unified"
	}
	if pricePolicy != "channel" && pricePolicy != "unified" {
		return nil, nil, nil, false, kernel.BadRequest("请选择跟随供应价格或统一定价")
	}
	billingMode := strings.ToLower(strings.TrimSpace(req.BillingMode))
	if pricePolicy == "channel" {
		billingMode = billingModeFixedRequest
		req.UnitPriceMicrocredits, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits = 0, 0, 0, 0, 0
		req.ReferenceVideoBilling = false
		req.ReferenceVideoUnitPriceMicrocredits, req.ReferenceVideoOutputTokenPriceMicrocredits = 0, 0
		req.ImagePricing = nil
	} else {
		if billingMode == "" {
			billingMode = billingModeFixedRequest
		}
		if err := validateUnifiedLogicalModelPricing(capability, billingMode, &req); err != nil {
			return nil, nil, nil, false, err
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
			return nil, nil, nil, false, kernel.BadRequest("前台模型不存在或已删除")
		}
	}
	item.Code, item.Name, item.Icon, item.Description, item.Capability = code, name, strings.TrimSpace(req.Icon), strings.TrimSpace(req.Description), capability
	if sourceChannelModelID != "" {
		item.SourceChannelModelID = sourceChannelModelID
	}
	item.Enabled, item.SortOrder, item.PricePolicy, item.BillingMode = req.Enabled, req.SortOrder, pricePolicy, billingMode
	item.UnitPriceMicrocredits, item.InputPriceMicrocredits, item.OutputPriceMicrocredits, item.CachedPriceMicrocredits = req.UnitPriceMicrocredits, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits
	item.CacheWritePriceMicrocredits = req.CacheWritePriceMicrocredits
	item.ReferenceVideoBilling = req.ReferenceVideoBilling
	item.ReferenceVideoUnitPriceMicrocredits = req.ReferenceVideoUnitPriceMicrocredits
	item.ReferenceVideoOutputTokenPriceMicrocredits = req.ReferenceVideoOutputTokenPriceMicrocredits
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
	allRouteSpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	structuralRouteSpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	settlementRouteSpecs := make([]channelssvc.CapabilitySpec, 0, len(req.Routes))
	enabledRouteProtocols := make([]string, 0, len(req.Routes))
	for _, input := range req.Routes {
		channelModelID := strings.TrimSpace(input.ChannelModelID)
		if channelModelID == "" || seenChannelModels[channelModelID] {
			return nil, nil, nil, false, kernel.BadRequest("供应线路必须选择不重复的渠道模型")
		}
		seenChannelModels[channelModelID] = true
		channelModel, modelErr := channelssvc.GetChannelModelForLogicalRoute(store, channelModelID)
		if modelErr != nil {
			if !req.Enabled {
				// 停用异常/损坏的逻辑模型时允许放行保存，避免无法下线失效模型。
				routeID, idErr := channelssvc.NewLogicalID()
				if idErr != nil {
					return nil, nil, nil, false, idErr
				}
				routes = append(routes, channelsdto.LogicalModelRoute{ID: routeID, ChannelModelID: channelModelID, Enabled: input.Enabled, Priority: input.Priority, Weight: input.Weight, CreatedAt: time.Now(), UpdatedAt: time.Now()})
				continue
			}
			return nil, nil, nil, false, kernel.BadRequest("供应线路引用的渠道模型不存在")
		}
		capabilitySpec, specErr := channelssvc.ChannelModelCapabilitySpecForPolicy(*channelModel, pricePolicy)
		if specErr != nil {
			if !req.Enabled {
				routeID, idErr := channelssvc.NewLogicalID()
				if idErr != nil {
					return nil, nil, nil, false, idErr
				}
				routes = append(routes, channelsdto.LogicalModelRoute{ID: routeID, ChannelModelID: channelModel.ID, Enabled: input.Enabled, Priority: input.Priority, Weight: input.Weight, CreatedAt: time.Now(), UpdatedAt: time.Now()})
				continue
			}
			return nil, nil, nil, false, specErr
		}
		if channelssvc.NormalizeCapability(capabilitySpec.Capability) != capability {
			if req.Enabled {
				return nil, nil, nil, false, kernel.BadRequest("供应线路能力类型与前台模型不一致")
			}
		}
		if input.Enabled {
			enabledRouteProtocols = append(enabledRouteProtocols, channelModel.Protocol)
		}
		if req.Enabled && input.Enabled && input.Weight <= 0 {
			return nil, nil, nil, false, kernel.BadRequest("启用供应线路的同级权重必须大于 0")
		}
		if input.Weight < 0 {
			return nil, nil, nil, false, kernel.BadRequest("供应线路的同级权重不能为负数")
		}
		channel, channelErr := svc.loadAdminSystemChannelChecked(store, channelModel.ChannelID)
		if channelErr != nil {
			if !req.Enabled {
				routeID, idErr := channelssvc.NewLogicalID()
				if idErr != nil {
					return nil, nil, nil, false, idErr
				}
				routes = append(routes, channelsdto.LogicalModelRoute{ID: routeID, ChannelModelID: channelModel.ID, Enabled: input.Enabled, Priority: input.Priority, Weight: input.Weight, CreatedAt: time.Now(), UpdatedAt: time.Now()})
				continue
			}
			return nil, nil, nil, false, kernel.BadRequest("供应线路只能选择系统渠道模型")
		}
		allRouteSpecs = append(allRouteSpecs, capabilitySpec)
		if req.Enabled && input.Enabled && channelModel.Enabled && channel.Enabled {
			structuralRouteSpecs = append(structuralRouteSpecs, capabilitySpec)
			if channelssvc.LogicalModelRouteBillingReady(*item, *channelModel) {
				settlementRouteSpecs = append(settlementRouteSpecs, capabilitySpec)
			}
		}
		routeID, idErr := channelssvc.NewLogicalID()
		if idErr != nil {
			return nil, nil, nil, false, idErr
		}
		routes = append(routes, channelsdto.LogicalModelRoute{ID: routeID, ChannelModelID: channelModel.ID, Enabled: input.Enabled, Priority: input.Priority, Weight: input.Weight, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	}
	if pricePolicy == "unified" && billingMode == billingModeToken && req.Enabled {
		if !channelssvc.SupportsLogicalModelTokenBilling(capability, enabledRouteProtocols) {
			return nil, nil, nil, false, kernel.BadRequest("Token 计费仅支持文本和视频前台模型")
		}
	}
	validationRouteSpecs := structuralRouteSpecs
	if len(validationRouteSpecs) == 0 {
		validationRouteSpecs = allRouteSpecs
	}
	// 停用已有异常逻辑模型（!creating && !req.Enabled）放行保存，确保管理员可以下线线路缺失或能力失配的存量模型；
	// 新建或启用（creating || req.Enabled）必须先校验原始 req.CapabilitySpec 覆盖范围，严禁先清洗绕过校验。
	if (creating || req.Enabled) && len(validationRouteSpecs) > 0 {
		if err := channelssvc.ValidateProductSpecWithinRoutes(req.CapabilitySpec, validationRouteSpecs); err != nil {
			return nil, nil, nil, false, err
		}
	}
	// 校验通过后再对图片能力执行 EffectiveImageParameterSpec reconcile，并重新校验 DefaultOptions。
	if capability == "image" && len(validationRouteSpecs) > 0 {
		reconciled := channelssvc.EffectiveImageParameterSpec(req.CapabilitySpec, validationRouteSpecs)
		if reconciled.ImageParameters != nil {
			req.CapabilitySpec = reconciled
			encodedSpec, encodeErr := json.Marshal(reconciled)
			if encodeErr != nil {
				return nil, nil, nil, false, encodeErr
			}
			revision.CapabilitySpecJSON = string(encodedSpec)
			reconciledDefaults, defaultsErr := channelssvc.NormalizeLogicalDefaults(req.CapabilitySpec, req.DefaultOptions)
			if defaultsErr != nil {
				return nil, nil, nil, false, defaultsErr
			}
			req.DefaultOptions = reconciledDefaults
			encodedDefaults, encodeDefaultsErr := json.Marshal(channelssvc.DefaultMap(req.DefaultOptions))
			if encodeDefaultsErr != nil {
				return nil, nil, nil, false, encodeDefaultsErr
			}
			revision.DefaultOptionsJSON = string(encodedDefaults)
		}
	}
	if req.Enabled {
		if len(structuralRouteSpecs) == 0 {
			return nil, nil, nil, false, kernel.BadRequest("启用前台模型前至少需要一条已启用的供应线路")
		}
		if availabilityError := channelssvc.LogicalModelAvailabilityError(pricePolicy, req.CapabilitySpec, structuralRouteSpecs, settlementRouteSpecs); availabilityError != "" {
			return nil, nil, nil, false, kernel.BadRequest(availabilityError)
		}
	}
	return item, revision, routes, creating, nil
}

func (svc Service) sortedRouteDiagnostics(cached channelssvc.CachedLogicalModel, intent channelssvc.ModelRequestIntent, rawUserVQuality string) []channelssvc.RouteSimulationCandidate {
	routes := cached.Routes
	pricePolicy := cached.Model.PricePolicy
	result := make([]channelssvc.RouteSimulationCandidate, 0, len(routes))
	poolPriority := math.MinInt
	for _, route := range routes {
		routeIntent := intent
		reasons := make([]string, 0)
		matched := true
		if intent.VideoDraft != nil {
			var supported bool
			var draftErr error
			routeIntent, supported, draftErr = resolveRouteVideoDraftIntent(route, cached.ProductSpec, intent, rawUserVQuality)
			if !supported {
				matched = false
				reasons = append(reasons, "当前线路不支持视频样片模式")
			} else if draftErr != nil {
				matched = false
				reasons = append(reasons, draftErr.Error())
			}
		} else {
			routeIntent = channelssvc.NormalizeImageSizeIntent(route.CapabilitySpec, routeIntent)
		}
		match := MatchCapability(route.CapabilitySpec, routeIntent)
		if !match.Matched {
			matched = false
			reasons = append(reasons, match.Reasons...)
		}
		// 与运行时 eligibleLogicalRoutes 对齐：同步核验当前意图在价格策略下是否命中有效价档/成本价档。
		switch pricePolicy {
		case "channel":
			if channelssvc.ChannelModelPriceTierForIntent(route.ChannelModel, routeIntent, route.CapabilitySpec) == nil {
				matched = false
				reasons = append(reasons, "当前规格未配置销售价档")
			}
			if !channelssvc.ChannelModelHasCompatibleCostTier(route.ChannelModel, routeIntent, route.CapabilitySpec) {
				matched = false
				reasons = append(reasons, "当前规格未配置成本价档")
			}
		case "unified":
			if channelssvc.ChannelModelCostTierForIntent(route.ChannelModel, routeIntent, route.CapabilitySpec) == nil {
				matched = false
				reasons = append(reasons, "当前规格未配置成本价档")
			}
		default:
			matched = false
			reasons = append(reasons, "价格策略无效")
		}
		blocked := svc.isLogicalRouteBlocked(route)
		if route.Route.Enabled && route.Route.Weight > 0 && matched && !blocked && route.Route.Priority > poolPriority {
			poolPriority = route.Route.Priority
		}
		result = append(result, channelssvc.RouteSimulationCandidate{
			RouteID: route.Route.ID, ChannelModelID: route.ChannelModel.ID,
			ChannelModelKey: route.ChannelModel.ModelKey, ChannelModelName: route.ChannelModel.DisplayName,
			Priority: route.Route.Priority, Weight: route.Route.Weight, Enabled: route.Route.Enabled,
			Matched: matched, Blocked: blocked, Reasons: reasons,
		})
	}
	for index := range result {
		result[index].InPool = result[index].Enabled && result[index].Weight > 0 && result[index].Matched && !result[index].Blocked && result[index].Priority == poolPriority
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Priority > result[j].Priority })
	return result
}
