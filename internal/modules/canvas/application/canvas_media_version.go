package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	canvasservice "mfncanvas/internal/modules/canvas/service"
	storageservice "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	sharedassets "mfncanvas/internal/shared/assets"
)

// 画布媒体版本用例：按账号/画布/节点持久化不可变版本与分支，分页读取并校验权限、父链与资源保留。
// 目标节点尚未上云或父版本不存在时直接返回 409 Conflict，绝不落库且绝不占用配额。

func canvasMediaVersionRecord(version canvasmodel.CanvasMediaVersion) canvasservice.CanvasMediaVersionRecord {
	record := canvasservice.CanvasMediaVersionRecord{
		ID: version.ID, NodeID: version.NodeID, Number: version.VersionNumber,
		ParentVersionID: version.ParentVersionID, Source: version.Source,
		CreatedAt: canvasservice.CanvasMediaVersionTimeString(version.CreatedAt),
		Media:     json.RawMessage(version.MediaJSON),
	}
	if strings.TrimSpace(version.CandidatesJSON) != "" {
		record.Candidates = json.RawMessage(version.CandidatesJSON)
	}
	if strings.TrimSpace(version.GenerationJSON) != "" {
		record.Generation = json.RawMessage(version.GenerationJSON)
	}
	if strings.TrimSpace(version.InputSnapshotJSON) != "" {
		record.InputSnapshot = json.RawMessage(version.InputSnapshotJSON)
	}
	if strings.TrimSpace(version.ReceiptJSON) != "" {
		record.Receipt = json.RawMessage(version.ReceiptJSON)
	}
	return record
}

// ListCanvasMediaVersions 分页查询当前账号画布的媒体版本（按版本号倒序，支持加载更多历史）。
// 待处理版本不进入外部历史列表，仍保留在版本表内并参与资源引用保护。
func (projects CanvasDocumentService) ListCanvasMediaVersions(ctx context.Context, canvasID, nodeID string, page, pageSize int) (canvasservice.CanvasMediaVersionPage, error) {
	ownerKey, err := projects.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasMediaVersionPage{}, err
	}
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" || len(canvasID) > 80 {
		return canvasservice.CanvasMediaVersionPage{}, kernel.BadRequest("画布项目参数无效")
	}
	_, found, err := canvasrepo.NewStore(projects.Store).WithContext(ctx).FindUserCanvasProjectMeta(ownerKey, canvasID)
	if err != nil {
		return canvasservice.CanvasMediaVersionPage{}, err
	}
	if !found {
		return canvasservice.CanvasMediaVersionPage{}, kernel.NotFound("画布不存在或已删除")
	}
	query := canvasservice.NormalizeCanvasMediaVersionListQuery(nodeID, page, pageSize)
	rows, total, err := canvasrepo.NewStore(projects.Store).WithContext(ctx).ListCanvasMediaVersionsPage(ownerKey, canvasID, query.NodeID, (query.Page-1)*query.PageSize, query.PageSize)
	if err != nil {
		return canvasservice.CanvasMediaVersionPage{}, err
	}
	items := make([]canvasservice.CanvasMediaVersionRecord, 0, len(rows))
	for _, row := range rows {
		items = append(items, canvasMediaVersionRecord(row))
	}
	return canvasservice.CanvasMediaVersionPage{
		Items: items, Total: total, Page: query.Page, PageSize: query.PageSize,
		HasMore: int64(query.Page*query.PageSize) < total,
	}, nil
}

// CreateCanvasMediaVersion 登记版本或分支：要求父画布与目标节点已存在且归属当前用户；
// 同去重键同参幂等返回原版本，同键异参返回幂等冲突；父版本须存在、同节点且不成环；
// 目标节点或父版本不存在时直接返回 409 Conflict，绝不落库、绝不发号、绝不扣配额。
func (projects CanvasDocumentService) CreateCanvasMediaVersion(ctx context.Context, canvasID string, req canvasservice.CanvasMediaVersionCreateRequest) (canvasservice.CanvasMediaVersionRecord, error) {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" || len(canvasID) > 80 {
		return canvasservice.CanvasMediaVersionRecord{}, kernel.BadRequest("画布项目参数无效")
	}
	if err := canvasservice.NormalizeCanvasMediaVersionCreateRequest(&req); err != nil {
		return canvasservice.CanvasMediaVersionRecord{}, err
	}
	ownerKey, err := projects.OwnerKey(ctx)
	if err != nil {
		return canvasservice.CanvasMediaVersionRecord{}, err
	}
	requestDigest := canvasservice.CanvasMediaVersionRequestDigest(req)
	now := time.Now().UTC()
	var record canvasservice.CanvasMediaVersionRecord
	txErr := projects.withQuota(ownerKey, func() error {
		return projects.Store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
				return err
			}
			repo := canvasrepo.NewStore(tx)
			project, projectFound, err := repo.FindUserCanvasProject(ownerKey, canvasID)
			if err != nil {
				return err
			}
			if !projectFound {
				return kernel.NotFound("画布不存在或已删除")
			}
			projectData := project.ProjectData

			// 同去重键重放：先核对请求内容摘要，同键异参必须冲突而不是静默返回旧版本；
			// 已就绪回执在只读态下也允许幂等读回，与 ApplyCanvasOperations 语义保持一致。
			if existing, found, findErr := repo.GetCanvasMediaVersionByDedup(ownerKey, canvasID, req.NodeID, req.DedupKey); findErr != nil {
				return findErr
			} else if found {
				if req.ID != "" && req.ID != existing.ID {
					return canvasVersionIdempotencyConflict("相同去重键已登记为其他版本，拒绝覆盖")
				}
				if storedDigest(existing) != requestDigest {
					return canvasVersionIdempotencyConflict("相同去重键对应的版本内容不一致")
				}
				record = canvasMediaVersionRecord(*existing)
				return nil
			}

			// 重复客户端版本 ID：全局唯一主键；归属/内容一致视为同请求重放，否则稳定幂等冲突。
			if req.ID != "" {
				if byID, found, findErr := repo.GetCanvasMediaVersionByID(req.ID); findErr != nil {
					return findErr
				} else if found {
					if byID.OwnerKey != ownerKey || byID.CanvasID != canvasID || byID.NodeID != req.NodeID || storedDigest(byID) != requestDigest {
						return canvasVersionIdempotencyConflict("客户端版本 ID 已被其他版本使用")
					}
					record = canvasMediaVersionRecord(*byID)
					return nil
				}
			}

			if projects.RequireWritable != nil {
				if err := projects.RequireWritable(tx, ownerKey); err != nil {
					return err
				}
			}

			// 目标节点与父版本必须已就绪，否则直接返回 409 Conflict，绝不落库、绝不发号、绝不扣配额。
			if !canvasservice.CanvasProjectNodeExists(projectData, req.NodeID) {
				return canvasservice.CanvasMediaVersionConflict("画布节点尚未同步到云端，请先保存画布后再登记版本")
			}
			versionID := req.ID
			if versionID == "" {
				versionID = "ver_" + uuid.NewString()
			}
			if err := projects.validateCanvasMediaVersionParentTx(tx, repo, ownerKey, canvasID, req.NodeID, req.ParentVersionID, versionID); err != nil {
				return err
			}

			mediaJSON := compactCanvasVersionJSON(req.Media)
			candidatesJSON := compactCanvasVersionJSON(req.Candidates)
			generationJSON := compactCanvasVersionJSON(req.Generation)
			inputSnapshotJSON := compactCanvasVersionJSON(req.InputSnapshot)
			receiptJSON := compactCanvasVersionJSON(req.Receipt)

			if err := projects.validateCanvasMediaVersionPayloadTx(tx, ownerKey, req, mediaJSON, candidatesJSON, generationJSON, inputSnapshotJSON, receiptJSON); err != nil {
				return err
			}

			number, err := repo.CanvasMediaVersionNextNumberTx(tx, ownerKey, canvasID, req.NodeID)
			if err != nil {
				return err
			}
			version := &canvasmodel.CanvasMediaVersion{
				ID: versionID, OwnerKey: ownerKey, CanvasID: canvasID, NodeID: req.NodeID,
				VersionNumber: number, ParentVersionID: req.ParentVersionID, Source: req.Source,
				DedupKey: req.DedupKey, MediaFingerprint: canvasservice.CanvasMediaVersionFingerprint(req.Media, req.Source),
				MediaJSON: mediaJSON, CandidatesJSON: candidatesJSON, GenerationJSON: generationJSON,
				InputSnapshotJSON: inputSnapshotJSON, ReceiptJSON: receiptJSON,
				CreatedAt: now,
			}
			if err := projects.admitCanvasVersionSaveTx(tx, ownerKey, version); err != nil {
				return err
			}
			if err := repo.CreateCanvasMediaVersionTx(tx, version); err != nil {
				return err
			}
			record = canvasMediaVersionRecord(*version)
			return nil
		})
	})
	if txErr != nil {
		if mapped, mappedErr, handled := projects.mapCanvasVersionWriteConflict(ctx, ownerKey, canvasID, req, requestDigest, txErr); handled {
			return mapped, mappedErr
		}
		return canvasservice.CanvasMediaVersionRecord{}, txErr
	}
	return record, nil
}

func storedDigest(version *canvasmodel.CanvasMediaVersion) string {
	return canvasservice.CanvasMediaVersionStoredDigest(
		version.NodeID, version.ParentVersionID, version.Source,
		version.MediaJSON, version.CandidatesJSON, version.GenerationJSON,
		version.InputSnapshotJSON, version.ReceiptJSON,
	)
}

func canvasVersionIdempotencyConflict(message string) *kernel.AppError {
	return kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, message)
}

// mapCanvasVersionWriteConflict 把唯一约束并发冲突映射为稳定业务结果：先按去重键/客户端 ID 核对回执，
// 找不到对应回执时返回可重试的 409，绝不向外抛出数据库 500。
func (projects CanvasDocumentService) mapCanvasVersionWriteConflict(ctx context.Context, ownerKey, canvasID string, req canvasservice.CanvasMediaVersionCreateRequest, requestDigest string, writeErr error) (canvasservice.CanvasMediaVersionRecord, error, bool) {
	if !isCanvasVersionUniqueErr(writeErr) {
		return canvasservice.CanvasMediaVersionRecord{}, nil, false
	}
	repo := canvasrepo.NewStore(projects.Store).WithContext(ctx)
	if existing, found, err := repo.GetCanvasMediaVersionByDedup(ownerKey, canvasID, req.NodeID, req.DedupKey); err == nil && found {
		if req.ID != "" && req.ID != existing.ID {
			return canvasservice.CanvasMediaVersionRecord{}, canvasVersionIdempotencyConflict("相同去重键已登记为其他版本，拒绝覆盖"), true
		}
		if storedDigest(existing) != requestDigest {
			return canvasservice.CanvasMediaVersionRecord{}, canvasVersionIdempotencyConflict("相同去重键对应的版本内容不一致"), true
		}
		return canvasMediaVersionRecord(*existing), nil, true
	}
	if req.ID != "" {
		if byID, found, err := repo.GetCanvasMediaVersionByID(req.ID); err == nil && found {
			if byID.OwnerKey == ownerKey && byID.CanvasID == canvasID && byID.NodeID == req.NodeID && storedDigest(byID) == requestDigest {
				return canvasMediaVersionRecord(*byID), nil, true
			}
			return canvasservice.CanvasMediaVersionRecord{}, canvasVersionIdempotencyConflict("客户端版本 ID 已被其他版本使用"), true
		}
	}
	conflict := canvasVersionIdempotencyConflict("画布版本 ID 或版本号并发冲突，请重试")
	conflict.Retryable = true
	return canvasservice.CanvasMediaVersionRecord{}, conflict, true
}

func compactCanvasVersionJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return string(raw)
	}
	return compact.String()
}

func isCanvasVersionUniqueErr(err error) bool {
	return database.IsUniqueViolation(err)
}

// validateCanvasMediaVersionParentTx 通过单条 PostgreSQL WITH RECURSIVE SQL 校验父版本链存在、同节点、无环且不超深度上限；
// 父版本或其祖先缺失时直接返回 409 Conflict，绝不落库。
func (projects CanvasDocumentService) validateCanvasMediaVersionParentTx(tx *gorm.DB, repo *canvasrepo.Store, ownerKey, canvasID, nodeID, parentID, versionID string) error {
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		return nil
	}
	if parentID == versionID {
		return canvasservice.CanvasMediaVersionConflict("版本父版本形成环路，拒绝登记")
	}
	const maxParentChainDepth = 512
	chain, err := repo.GetCanvasMediaVersionAncestorChainTx(tx, ownerKey, canvasID, parentID, maxParentChainDepth)
	if err != nil {
		return err
	}
	if len(chain) == 0 {
		return canvasservice.CanvasMediaVersionConflict("父版本不存在，请先登记父版本")
	}
	if len(chain) > maxParentChainDepth {
		return canvasservice.CanvasMediaVersionConflict("版本父链过长，拒绝登记")
	}
	visited := make(map[string]bool, len(chain))
	for _, ancestor := range chain {
		id := strings.TrimSpace(ancestor.ID)
		if id == versionID {
			return canvasservice.CanvasMediaVersionConflict("版本父版本形成环路，拒绝登记")
		}
		if visited[id] {
			return canvasservice.CanvasMediaVersionConflict("版本父链存在环路，拒绝登记")
		}
		visited[id] = true
		if ancestor.NodeID != nodeID {
			return kernel.BadRequest("父版本不存在或不属于当前节点")
		}
	}
	lastParent := strings.TrimSpace(chain[len(chain)-1].ParentVersionID)
	if lastParent != "" {
		if lastParent == versionID || visited[lastParent] {
			return canvasservice.CanvasMediaVersionConflict("版本父链存在环路，拒绝登记")
		}
		return canvasservice.CanvasMediaVersionConflict("父版本链不完整，请先登记父版本")
	}
	return nil
}

// admitCanvasVersionSaveTx 校验写准入、节点版本数量上限与结构化数据容量（含全部版本记录）。
func (projects CanvasDocumentService) admitCanvasVersionSaveTx(tx *gorm.DB, ownerKey string, version *canvasmodel.CanvasMediaVersion) error {
	if version == nil {
		return errors.New("缺少画布版本")
	}
	recordBytes := int64(len(version.MediaJSON) + len(version.CandidatesJSON) + len(version.GenerationJSON) + len(version.InputSnapshotJSON) + len(version.ReceiptJSON))
	admit := func() error {
		if projects.RequireWritable != nil {
			if err := projects.RequireWritable(tx, ownerKey); err != nil {
				return err
			}
		}
		repo := canvasrepo.NewStore(tx)
		count, err := repo.CountCanvasMediaVersionsTx(tx, ownerKey, version.CanvasID, version.NodeID)
		if err != nil {
			return err
		}
		if count+1 > canvasservice.CanvasMediaVersionMaxPerNode {
			return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "节点版本数量已达上限")
		}
		if projects.Limits == nil {
			return errors.New("画布配额策略未配置")
		}
		_, byteLimit, err := projects.Limits(tx)
		if err != nil {
			return err
		}
		if byteLimit <= 0 {
			return nil
		}
		canvasBytes, err := repo.SumCanvasProjectDataBytesTx(tx, ownerKey)
		if err != nil {
			return err
		}
		var assetBytes int64
		if projects.AssetBytes != nil {
			assetBytes, err = projects.AssetBytes(tx, ownerKey)
			if err != nil {
				return err
			}
		}
		versionBytes, err := repo.SumCanvasMediaVersionBytesTx(tx, ownerKey)
		if err != nil {
			return err
		}
		if canvasBytes+assetBytes+versionBytes+recordBytes > byteLimit {
			return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "结构化数据容量不足")
		}
		return nil
	}
	return admit()
}

// validateCanvasMediaVersionPayloadTx 统一校验版本载荷：
//  1. 拒绝任意内嵌 data URL 媒体；
//  2. 使用与仓储层 CreateCanvasMediaVersionTx 100% 同源的 sharedassets.ExtractResourceIDsFromTexts
//     从全部 5 个 JSON 字段（media/candidates/generation/inputSnapshot/receipt）提取资源 ID，
//     批量校验所有资源归属当前账号且处于 ready 状态，封堵填他人 resource:<id> 阻断 GC 的越权漏洞；
//  3. 校验主媒体与候选媒体引用的素材 ID 归属当前账号活跃素材。
func (projects CanvasDocumentService) validateCanvasMediaVersionPayloadTx(
	tx *gorm.DB,
	ownerKey string,
	req canvasservice.CanvasMediaVersionCreateRequest,
	mediaJSON, candidatesJSON, generationJSON, inputSnapshotJSON, receiptJSON string,
) error {
	if projects.ContainsInlineMedia != nil {
		for _, raw := range []json.RawMessage{req.Media, req.Candidates, req.Generation, req.InputSnapshot, req.Receipt} {
			if len(raw) > 0 && projects.ContainsInlineMedia(raw) {
				return kernel.BadRequest("版本媒体包含内嵌媒体，请先上传到资源存储")
			}
		}
	}
	mediaPayloads := []json.RawMessage{req.Media}
	if len(req.Candidates) > 0 {
		candidateMedia, err := canvasservice.CanvasMediaVersionCandidateMedia(req.Candidates)
		if err != nil {
			return err
		}
		mediaPayloads = append(mediaPayloads, candidateMedia...)
	}
	resourceIDSet := make(map[string]struct{})
	resourceIDs := make([]string, 0)
	addResourceID := func(id string) {
		if id == "" {
			return
		}
		if _, exists := resourceIDSet[id]; !exists {
			resourceIDSet[id] = struct{}{}
			resourceIDs = append(resourceIDs, id)
		}
	}
	for _, id := range sharedassets.ExtractResourceIDsFromTexts(
		mediaJSON,
		candidatesJSON,
		generationJSON,
		inputSnapshotJSON,
		receiptJSON,
	) {
		addResourceID(id)
	}
	for _, media := range mediaPayloads {
		for _, id := range canvasservice.CanvasMediaVersionResourceIDs(media) {
			addResourceID(id)
		}
	}
	if len(resourceIDs) > 0 {
		ready, err := storageservice.ReadyResourceIDs(tx, ownerKey, resourceIDs)
		if err != nil {
			return err
		}
		missing := make([]string, 0)
		for _, resourceID := range resourceIDs {
			if _, exists := ready[resourceID]; !exists {
				missing = append(missing, resourceID)
			}
		}
		if len(missing) > 0 {
			return canvasservice.CanvasResourcesMissingError(missing)
		}
	}
	if projects.ActiveAssets != nil {
		seen := make(map[string]struct{})
		assetIDs := make([]string, 0)
		for _, media := range mediaPayloads {
			for _, assetID := range canvasservice.CanvasMediaVersionMediaAssetIDs(media) {
				if _, ok := seen[assetID]; !ok {
					seen[assetID] = struct{}{}
					assetIDs = append(assetIDs, assetID)
				}
			}
		}
		if len(assetIDs) > 0 {
			assets, err := projects.ActiveAssets(tx, ownerKey, assetIDs)
			if err != nil {
				return err
			}
			for _, assetID := range assetIDs {
				if _, exists := assets[assetID]; !exists {
					return canvasservice.CanvasMediaAssetsPendingError()
				}
			}
		}
	}
	return nil
}

// DeleteCanvasMediaVersion 删除历史版本：不能删除当前选中版本或仍有子分支（含待处理子版本）的版本；
// 不删除资源文件，资源是否回收由存储引用检查（含版本/候选/历史表）独立决定。
func (projects CanvasDocumentService) DeleteCanvasMediaVersion(ctx context.Context, canvasID, versionID string) error {
	ownerKey, err := projects.OwnerKey(ctx)
	if err != nil {
		return err
	}
	if projects.RequireWritable != nil {
		if err := projects.RequireWritable(projects.Store.WithContext(ctx), ownerKey); err != nil {
			return err
		}
	}
	canvasID = strings.TrimSpace(canvasID)
	versionID = strings.TrimSpace(versionID)
	if canvasID == "" || len(canvasID) > 80 {
		return kernel.BadRequest("画布项目参数无效")
	}
	if versionID == "" {
		return kernel.BadRequest("缺少版本 ID")
	}
	// 锁顺序与保存/版本登记一致：账号配额锁在开启数据库事务前获取，事务内只取 owner→画布锁。
	return projects.withQuota(ownerKey, func() error {
		return projects.Store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			if err := canvasrepo.LockCanvasMutation(tx, ownerKey, canvasID); err != nil {
				return err
			}
			if projects.RequireWritable != nil {
				if err := projects.RequireWritable(tx, ownerKey); err != nil {
					return err
				}
			}
			repo := canvasrepo.NewStore(tx)
			project, found, err := repo.FindUserCanvasProject(ownerKey, canvasID)
			if err != nil {
				return err
			}
			if !found {
				return kernel.NotFound("画布不存在或已删除")
			}
			version, versionFound, err := repo.GetCanvasMediaVersion(ownerKey, canvasID, versionID)
			if err != nil {
				return err
			}
			if !versionFound {
				return kernel.NotFound("画布版本不存在或已删除")
			}
			current := canvasservice.CanvasProjectCurrentMediaVersion(project.ProjectData, version.NodeID)
			if current != "" && current == version.ID {
				return canvasservice.CanvasMediaVersionConflict("当前选中的版本不能删除，请先切换到其他版本")
			}
			hasChildren, err := repo.CanvasMediaVersionHasChildrenTx(tx, ownerKey, canvasID, version.NodeID, version.ID)
			if err != nil {
				return err
			}
			if hasChildren {
				return canvasservice.CanvasMediaVersionConflict("该版本仍存在子分支版本，请先处理分支版本")
			}
			deleted, err := repo.DeleteCanvasMediaVersionTx(tx, ownerKey, canvasID, version.ID)
			if err != nil {
				return err
			}
			if !deleted {
				// 并发删除/行已变化统一映射为稳定业务 404，不向客户端暴露数据库错误。
				return kernel.NotFound("画布版本不存在或已删除")
			}
			return nil
		})
	})
}
