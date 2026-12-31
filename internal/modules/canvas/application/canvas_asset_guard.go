package application

import (
	"encoding/json"
	"errors"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"strings"

	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// validateMediaTx 保存画布前校验媒体节点必须同时指向本人就绪 Resource 与素材库 Asset。
// 安全边界：若已持久化旧文档（before）中同一节点已绑定该本人 ready 资源，且原素材已被删除且无其他关联素材行
// 导致陈旧 assetId 被清除，允许保留有效 resource 通过保存，防止 409 canvas_media_assets_pending 永久锁死；
// 本次新引入或更换资源的媒体节点仍强制要求有效 assetId。
func (svc CanvasDocumentService) validateMediaTx(tx *gorm.DB, userID string, before, raw json.RawMessage) error {
	var candidateDoc map[string]any
	if err := json.Unmarshal(raw, &candidateDoc); err != nil {
		return kernel.BadRequest("画布媒体数据格式错误")
	}
	var loadBefore func() (map[string]any, error)
	if len(before) > 0 {
		loadBefore = func() (map[string]any, error) {
			var beforeDoc map[string]any
			if err := json.Unmarshal(before, &beforeDoc); err != nil {
				return nil, err
			}
			return beforeDoc, nil
		}
	}
	_, err := svc.validateMediaDocTx(tx, userID, loadBefore, candidateDoc, nil)
	return err
}

// validateMediaDocTx 直接基于内存画布文档执行媒体与素材库归属校验（零反序列化），
// 返回已提取的全文档 resourceIDs 供落库时直接同步 resource_references；
// 当 knownReady 非 nil 且覆盖全部 resourceIDs 时直接复用本事务既有就绪集合，避免重复查询 resources 表。
func (svc CanvasDocumentService) validateMediaDocTx(
	tx *gorm.DB,
	userID string,
	loadBefore func() (map[string]any, error),
	candidateDoc map[string]any,
	knownReady map[string]struct{},
) ([]string, error) {
	if candidateDoc == nil {
		return nil, kernel.BadRequest("画布媒体数据格式错误")
	}
	references, resourceIDs := canvassvc.CanvasMediaAssetReferencesFromDoc(candidateDoc)
	if len(references) == 0 && len(resourceIDs) == 0 {
		return []string{}, nil
	}
	assetIDs := make([]string, 0, len(references))
	for _, reference := range references {
		if reference.AssetID != "" {
			assetIDs = append(assetIDs, reference.AssetID)
		}
	}
	var assetPayload map[string]string
	var err error
	if len(assetIDs) > 0 {
		if svc.ActiveAssets == nil {
			return nil, errors.New("活跃素材加载器未初始化")
		}
		assetPayload, err = svc.ActiveAssets(tx, userID, assetIDs)
		if err != nil {
			return nil, err
		}
	}
	ready := knownReady
	needQueryReady := ready == nil
	if !needQueryReady {
		for _, resourceID := range resourceIDs {
			if _, ok := ready[resourceID]; !ok {
				needQueryReady = true
				break
			}
		}
	}
	if needQueryReady {
		ready, err = storagesvc.ReadyResourceIDs(tx, userID, resourceIDs)
		if err != nil {
			return nil, err
		}
	}
	missing := make([]string, 0)
	for _, resourceID := range resourceIDs {
		if _, exists := ready[resourceID]; !exists {
			missing = append(missing, resourceID)
		}
	}
	if len(missing) > 0 {
		return nil, canvassvc.CanvasResourcesMissingError(missing)
	}
	var persistedNodeResources map[string]struct{}
	for _, reference := range references {
		// 角色卡/商品卡与本地预处理媒体（RequiresAssetBinding == false）不强绑定 user_assets：
		// 其 ResourceID 已在上方完成归属与 ready 状态校验，并随返回的 resourceIDs 同步登记进 resource_references。
		if !reference.RequiresAssetBinding && reference.AssetID == "" {
			continue
		}
		if reference.AssetID == "" {
			if persistedNodeResources == nil && loadBefore != nil {
				if beforeDoc, loadErr := loadBefore(); loadErr == nil && beforeDoc != nil {
					persistedNodeResources = persistedCanvasNodeResourceSetFromDoc(beforeDoc)
				} else {
					persistedNodeResources = map[string]struct{}{}
				}
			}
			if _, existed := persistedNodeResources[reference.NodeID+"\x00"+reference.ResourceID]; existed {
				continue
			}
			return nil, canvassvc.CanvasMediaAssetsPendingError()
		}
		payload, exists := assetPayload[reference.AssetID]
		if !exists {
			return nil, canvassvc.CanvasMediaAssetsPendingError()
		}
		if !canvassvc.DocumentContainsResource(payload, reference.ResourceID) {
			return nil, canvassvc.CanvasMediaAssetsPendingError()
		}
	}
	return resourceIDs, nil
}

func persistedCanvasNodeResourceSetFromDoc(beforeDoc map[string]any) map[string]struct{} {
	set := make(map[string]struct{})
	refs, _ := canvassvc.CanvasMediaAssetReferencesFromDoc(beforeDoc)
	for _, ref := range refs {
		if ref.NodeID != "" && ref.ResourceID != "" {
			set[ref.NodeID+"\x00"+ref.ResourceID] = struct{}{}
		}
	}
	return set
}

// CanvasAssetUsageCheck 是一次素材变更需要反向校验的画布引用范围。
type CanvasAssetUsageCheck struct {
	AssetID string
	// ResourceIDs 是素材的主资源集合（替换前后并集或删除/归档前的资源）。
	ResourceIDs []string
	// CheckHistory 为 true 时同时校验历史版本与预览/其他引用（归档、删除、回收）；
	// 替换主资源只校验主媒体引用，历史和预览引用分开处理。
	CheckHistory bool
}

// CanvasAssetUsageConflict 是素材被画布引用时的冲突摘要。
type CanvasAssetUsageConflict struct {
	AssetID   string   `json:"assetId"`
	CanvasIDs []string `json:"canvasIds"`
	NodeIDs   []string `json:"nodeIds,omitempty"`
	Scopes    []string `json:"scopes"`
}

// LockCanvasOwnerTx 获取账号级画布锁；素材用例与画布用例共用同一锁顺序 owner → 素材 → 画布。
func LockCanvasOwnerTx(tx *gorm.DB, ownerKey string) error {
	return canvasrepo.LockCanvasOwnerTx(tx, ownerKey)
}

// LockCanvasForRunStartTx 在 Agent Run 创建事务内校验画布存在并锁画布：
// 与删除画布事务共享 owner → canvas 锁顺序，避免 Agent 启动与删除竞态。
func (svc CanvasDocumentService) LockCanvasForRunStartTx(tx *gorm.DB, ownerKey, canvasID string) error {
	if tx == nil {
		return errors.New("缺失画布事务")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	canvasID = strings.TrimSpace(canvasID)
	if ownerKey == "" || canvasID == "" {
		return kernel.BadRequest("画布标识无效")
	}
	if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
		return err
	}
	if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
		return err
	}
	found, err := canvasrepo.LiveCanvasProjectExistsTx(tx, ownerKey, canvasID)
	if err != nil {
		return err
	}
	if !found {
		return kernel.NotFound("画布不存在或已删除")
	}
	return nil
}

// assetGuardPrefilter 是素材反向引用扫描的保守快速路径：
// 待检查 ID 全部为无需 JSON 转义的 ASCII 令牌且数量有界时，未出现任何目标令牌的文档
// 只需通过 JSON 有效性校验即可跳过完整解析（损坏文档仍 fail-closed）；令牌过多时回退全量解析，
// 避免逐令牌扫描把批量删除放大为多倍字符串扫描。
const assetGuardPrefilterMaxTokens = 64

type assetGuardPrefilter struct {
	tokens  []string
	enabled bool
}

func newAssetGuardPrefilter(checks []CanvasAssetUsageCheck) assetGuardPrefilter {
	tokens := make([]string, 0, len(checks)*2)
	seen := map[string]bool{}
	add := func(value string) bool {
		value = strings.TrimSpace(value)
		if value == "" {
			return true
		}
		for i := 0; i < len(value); i++ {
			char := value[i]
			if char < 0x20 || char > 0x7e || char == '"' || char == '\\' || char == '/' {
				return false
			}
		}
		if !seen[value] {
			seen[value] = true
			tokens = append(tokens, value)
		}
		return len(tokens) <= assetGuardPrefilterMaxTokens
	}
	for _, check := range checks {
		if !add(check.AssetID) {
			return assetGuardPrefilter{}
		}
		for _, resourceID := range check.ResourceIDs {
			if !add(resourceID) {
				return assetGuardPrefilter{}
			}
		}
	}
	return assetGuardPrefilter{tokens: tokens, enabled: len(tokens) > 0}
}

func (p assetGuardPrefilter) canSkip(projectData string) bool {
	if !p.enabled || strings.Contains(projectData, `\u`) {
		return false
	}
	for _, token := range p.tokens {
		if strings.Contains(projectData, token) {
			return false
		}
	}
	return json.Valid([]byte(projectData))
}

func (p assetGuardPrefilter) canSkipOptionalJSON(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return true
	}
	return p.canSkip(raw)
}

// CheckCanvasAssetUsageTx 是素材反向资源守卫的唯一实现入口：
// 一次预取该账号全部未删除画布及其媒体版本表（含主图/候选/快照），复用画布媒体引用解析，禁止逐素材扫描全部画布。
// 调用方必须在同一事务中先锁定账号（owner）与素材行；本函数按 id 升序锁画布行（PostgreSQL）。
func CheckCanvasAssetUsageTx(tx *gorm.DB, ownerKey string, checks []CanvasAssetUsageCheck) ([]CanvasAssetUsageConflict, error) {
	if tx == nil {
		return nil, errors.New("缺失素材事务")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" || len(checks) == 0 {
		return nil, nil
	}
	projects, err := canvasrepo.ListCanvasProjectsForAssetGuardTx(tx, ownerKey)
	if err != nil {
		return nil, err
	}
	type conflictState struct {
		assetID   string
		canvasIDs []string
		nodeIDs   []string
		scopes    []string
		canvasSet map[string]bool
		nodeSet   map[string]bool
		scopeSet  map[string]bool
	}
	states := make([]*conflictState, len(checks))
	for i, check := range checks {
		states[i] = &conflictState{
			assetID: check.AssetID, canvasSet: map[string]bool{}, nodeSet: map[string]bool{}, scopeSet: map[string]bool{},
		}
	}
	checksByAsset := map[string][]int{}
	checksByResource := map[string][]int{}
	needHistoryCheck := false
	for i, check := range checks {
		if check.CheckHistory {
			needHistoryCheck = true
		}
		if check.AssetID != "" {
			checksByAsset[check.AssetID] = append(checksByAsset[check.AssetID], i)
		}
		for _, resourceID := range check.ResourceIDs {
			if resourceID != "" {
				checksByResource[resourceID] = append(checksByResource[resourceID], i)
			}
		}
	}
	recordReferences := func(canvasID string, references []canvassvc.CanvasAssetReference) {
		for _, reference := range references {
			assetChecks := checksByAsset[reference.AssetID]
			resourceChecks := checksByResource[reference.ResourceID]
			if len(assetChecks) == 0 && len(resourceChecks) == 0 {
				continue
			}
			matched := make(map[int]bool, len(assetChecks)+len(resourceChecks))
			for _, index := range assetChecks {
				matched[index] = true
			}
			for _, index := range resourceChecks {
				matched[index] = true
			}
			for index := range matched {
				check := checks[index]
				if reference.Scope != canvassvc.CanvasAssetReferenceScopePrimary && !check.CheckHistory {
					continue
				}
				state := states[index]
				if !state.canvasSet[canvasID] {
					state.canvasSet[canvasID] = true
					state.canvasIDs = append(state.canvasIDs, canvasID)
				}
				if reference.NodeID != "" && !state.nodeSet[reference.NodeID] {
					state.nodeSet[reference.NodeID] = true
					state.nodeIDs = append(state.nodeIDs, reference.NodeID)
				}
				if !state.scopeSet[reference.Scope] {
					state.scopeSet[reference.Scope] = true
					state.scopes = append(state.scopes, reference.Scope)
				}
			}
		}
	}
	prefilter := newAssetGuardPrefilter(checks)
	liveCanvasIDs := make([]string, 0, len(projects))
	for _, project := range projects {
		liveCanvasIDs = append(liveCanvasIDs, project.ID)
		if prefilter.canSkip(project.ProjectData) {
			continue
		}
		references, parseErr := canvassvc.CanvasAssetReferences(json.RawMessage(project.ProjectData))
		if parseErr != nil {
			return nil, parseErr
		}
		recordReferences(project.ID, references)
	}
	// 归档/删除/过期回收素材需要检查历史引用时，同时扫描存活画布在 canvas_media_versions 表中的全部版本与候选，
	// 避免文档仅保留 30 条投影导致遗漏持久历史版本或候选原件引用。
	if needHistoryCheck && len(liveCanvasIDs) > 0 {
		versions, verErr := canvasrepo.NewStore(tx).ListCanvasMediaVersionsForAssetGuardTx(tx, ownerKey, liveCanvasIDs)
		if verErr != nil {
			return nil, verErr
		}
		for _, version := range versions {
			if prefilter.canSkipOptionalJSON(version.MediaJSON) &&
				prefilter.canSkipOptionalJSON(version.CandidatesJSON) &&
				prefilter.canSkipOptionalJSON(version.GenerationJSON) &&
				prefilter.canSkipOptionalJSON(version.InputSnapshotJSON) &&
				prefilter.canSkipOptionalJSON(version.ReceiptJSON) {
				continue
			}
			references, parseErr := canvassvc.CanvasMediaVersionAssetReferences(
				version.NodeID, version.MediaJSON, version.CandidatesJSON,
				version.GenerationJSON, version.InputSnapshotJSON, version.ReceiptJSON,
			)
			if parseErr != nil {
				return nil, parseErr
			}
			recordReferences(version.CanvasID, references)
		}
	}
	conflicts := make([]CanvasAssetUsageConflict, 0)
	for _, state := range states {
		if len(state.canvasIDs) == 0 {
			continue
		}
		conflicts = append(conflicts, CanvasAssetUsageConflict{
			AssetID: state.assetID, CanvasIDs: state.canvasIDs, NodeIDs: state.nodeIDs, Scopes: state.scopes,
		})
	}
	return conflicts, nil
}
