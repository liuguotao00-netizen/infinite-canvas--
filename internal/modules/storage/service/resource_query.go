package service

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
	sharedassets "mfncanvas/internal/shared/assets"
)

// GetReadyResource 取就绪资源；必须显式传入归属用户，禁止空 userID 绕过校验。
func (svc Service) GetReadyResource(userID, id string) (storagedto.Resource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return storagedto.Resource{}, kernel.Forbidden("无权访问该资源")
	}
	resource, err := storagerepository.NewStore(svc.store).GetResource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return storagedto.Resource{}, kernel.NotFound("资源不存在")
		}
		return storagedto.Resource{}, err
	}
	if resource.Status != storagedto.ResourceStatusReady {
		return storagedto.Resource{}, kernel.Conflict("资源尚未就绪")
	}
	if resource.UserID != userID {
		return storagedto.Resource{}, kernel.Forbidden("无权访问该资源")
	}
	return resource, nil
}

// BatchGetReadyResources 按归属用户批量读取就绪资源（单次 IN 查询），供多产物结果登记/归一化消除 N+1。
// 仅返回归属当前用户且状态为 ready 的资源；调用方自行判定缺失项。
func (svc Service) BatchGetReadyResources(userID string, ids []string) (map[string]storagedto.Resource, error) {
	return BatchGetReadyResourcesContext(context.Background(), svc.store, userID, ids)
}

// BatchGetReadyResourcesContext 沿请求 ctx 按归属用户批量读取就绪资源（单次 IN 查询，零 N+1），
// 供上层业务与 Agent 适配器（如 AnchorCardAdapter.VerifyMediaResources）透传请求取消与超时。
func (svc Service) BatchGetReadyResourcesContext(ctx context.Context, userID string, ids []string) (map[string]storagedto.Resource, error) {
	return BatchGetReadyResourcesContext(ctx, svc.store, userID, ids)
}

// BatchGetReadyResourcesContext 按归属用户与上下文批量读取就绪资源（单次 IN 查询，零 N+1）。
func BatchGetReadyResourcesContext(ctx context.Context, db *gorm.DB, userID string, ids []string) (map[string]storagedto.Resource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, kernel.Forbidden("无权访问该资源")
	}
	if len(ids) == 0 {
		return map[string]storagedto.Resource{}, nil
	}
	scoped := db
	if ctx != nil {
		scoped = db.WithContext(ctx)
	}
	rows, err := storagerepository.NewStore(scoped).ResourcesForUserIDsTx(scoped, userID, ids)
	if err != nil {
		return nil, err
	}
	ready := make(map[string]storagedto.Resource, len(rows))
	for _, row := range rows {
		if row.UserID == userID && row.Status == storagedto.ResourceStatusReady {
			ready[row.ID] = row
		}
	}
	return ready, nil
}

// GetReadyResourceForAdmin 管理员跨用户读取资源；强制记录审计且审计失败则拒绝返回。
func (svc Service) GetReadyResourceForAdmin(actorID, id string) (storagedto.Resource, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return storagedto.Resource{}, kernel.Forbidden("权限不足")
	}
	var resource storagedto.Resource
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		found, err := storagerepository.NewStore(tx).GetResource(id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.NotFound("资源不存在")
			}
			return err
		}
		if found.Status != storagedto.ResourceStatusReady {
			return kernel.Conflict("资源尚未就绪")
		}
		if err := audit.AppendAdminAudit(tx, actorID, "resource.admin_read", "resource", found.ID, "管理员读取用户资源", map[string]any{
			"userId": found.UserID, "provider": found.Provider, "kind": found.Kind,
		}); err != nil {
			return err
		}
		resource = found
		return nil
	})
	return resource, err
}

// OpenResourceFileContext 沿请求 ctx 按 variant 打开资源；playback 未就绪时回退原件。
func (svc Service) OpenResourceFileContext(ctx context.Context, resource storagedto.Resource, variant, rangeHeader string) (storage.ObjectStream, error) {
	if strings.TrimSpace(variant) == "playback" {
		stream, err := OpenResourcePlaybackRange(resource, rangeHeader)
		if err == nil {
			if stream.MimeType == "" {
				stream.MimeType = "video/mp4"
			}
			return stream, nil
		}
		if !errors.Is(err, ErrPlaybackNotReady) {
			return storage.ObjectStream{}, err
		}
	}
	stream, err := svc.OpenResourceRangeContext(ctx, resource, rangeHeader)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if stream.MimeType == "" {
		stream.MimeType = resource.MimeType
	}
	return stream, nil
}

// OpenResourceRangeContext 沿请求 ctx 打开资源字节流（本机或对象存储）。
func (svc Service) OpenResourceRangeContext(ctx context.Context, resource storagedto.Resource, rangeHeader string) (storage.ObjectStream, error) {
	provider, err := svc.providerForResource(resource)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if provider.Type == storageProviderTypeLocal {
		return GetLocalObjectStream(resource.ObjectKey, rangeHeader)
	}
	stream, err := svc.getStorageObjectStreamContext(ctx, provider, resource.ObjectKey, rangeHeader)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if stream.MimeType == "" {
		stream.MimeType = resource.MimeType
	}
	return stream, nil
}

// HeadResourceFileContext 沿请求 ctx 执行轻量 HEAD 元信息探测；playback 未就绪时回退原件，不拉取对象正文。
func (svc Service) HeadResourceFileContext(ctx context.Context, resource storagedto.Resource, variant, rangeHeader string) (storage.ObjectStream, error) {
	if strings.TrimSpace(variant) == "playback" {
		stream, err := HeadResourcePlaybackRange(resource, rangeHeader)
		if err == nil {
			if stream.MimeType == "" {
				stream.MimeType = "video/mp4"
			}
			return stream, nil
		}
		if !errors.Is(err, ErrPlaybackNotReady) {
			return storage.ObjectStream{}, err
		}
	}
	stream, err := svc.HeadResourceRangeContext(ctx, resource, rangeHeader)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if stream.MimeType == "" {
		stream.MimeType = resource.MimeType
	}
	return stream, nil
}

// HeadResourceRangeContext 沿请求 ctx 探测资源元信息与 Range 头语义（本机 stat / 对象存储 HeadObject）。
func (svc Service) HeadResourceRangeContext(ctx context.Context, resource storagedto.Resource, rangeHeader string) (storage.ObjectStream, error) {
	provider, err := svc.providerForResource(resource)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if provider.Type == storageProviderTypeLocal {
		return HeadLocalObject(resource.ObjectKey, rangeHeader)
	}
	stream, err := svc.headStorageObjectContext(ctx, provider, resource.ObjectKey, rangeHeader)
	if err != nil {
		return storage.ObjectStream{}, err
	}
	if stream.MimeType == "" {
		stream.MimeType = resource.MimeType
	}
	return stream, nil
}

func (svc Service) schedulePlaybackTranscode(resourceID string) {
	svc.runAsync(func(ctx context.Context) {
		if ctx.Err() != nil {
			return
		}
		svc.maybeStartPlaybackTranscode(resourceID)
	})
}

func (svc Service) maybeStartPlaybackTranscode(resourceID string) {
	resource, err := storagerepository.NewStore(svc.store).GetResource(resourceID)
	if err != nil || resource.Kind != "video" || resource.Status != storagedto.ResourceStatusReady {
		return
	}
	if !ResourceStoredLocally(resource.Provider) {
		MarkPlaybackNone(svc.store, &resource)
		return
	}
	if resource.PlaybackStatus != "" && resource.PlaybackStatus != storagedto.PlaybackStatusNone {
		return
	}
	src, err := LocalObjectPath(resource.ObjectKey)
	if err != nil {
		MarkPlaybackNone(svc.store, &resource)
		return
	}
	switch ProbeVideoCodec(src) {
	case VideoCodecH265, VideoCodecMPEG4:
		probeCtx, cancelProbe := kernel.BoundedContext(30 * time.Second)
		ffmpegPath, ffmpegErr := svc.resolvePlaybackFFmpeg(probeCtx)
		cancelProbe()
		if ffmpegErr != nil {
			MarkPlaybackNone(svc.store, &resource)
			return
		}
		if !ClaimPlaybackTranscode(svc.store, resource.ID) {
			return
		}
		RunPlaybackTranscode(svc.store, resource.ID, src, ffmpegPath)
	default:
		MarkPlaybackNone(svc.store, &resource)
	}
}

func (svc Service) resolvePlaybackFFmpeg(ctx context.Context) (string, error) {
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path, nil
	}
	if svc.deps.PrepareFFmpeg != nil {
		return svc.deps.PrepareFFmpeg(ctx)
	}
	return "", errors.New("服务端缺少 ffmpeg")
}

// BlockedResourceIDsTx 使用单一 SQL EXISTS 判定给定资源集合中哪些仍存在阻断性业务引用，
// 不受每资源条数截断限制，供强删素材、孤儿回收、对象删除与官方素材保护统一复用。
func BlockedResourceIDsTx(
	ctx context.Context,
	tx *gorm.DB,
	resourceIDs []string,
	ownerTypes []string,
	ignoreUserID string,
	ignoreOwnerTypes []string,
) (map[string]bool, error) {
	if tx == nil {
		return nil, errors.New("查询结构化资源引用缺少数据库连接")
	}
	if len(ownerTypes) == 0 {
		ownerTypes = storagedto.StorageBlockingReferenceOwnerTypes()
	}
	return storagerepository.NewStore(tx).BlockedResourceIDs(ctx, tx, resourceIDs, ownerTypes, ignoreUserID, ignoreOwnerTypes)
}

// ListStructuredStorageReferencesBatch 通过结构化索引表 resource_references 批量查询
// 一组资源的阻断性业务引用明细（供管理端删除受阻时向管理员展示引用来源）。
func ListStructuredStorageReferencesBatch(db *gorm.DB, resourceIDs []string) (map[string][]storagedto.StorageObjectRef, error) {
	if db == nil {
		return nil, errors.New("查询结构化资源引用缺少数据库连接")
	}
	cleaned := normalizeResourceIDs(resourceIDs)
	out := make(map[string][]storagedto.StorageObjectRef, len(cleaned))
	if len(cleaned) == 0 {
		return out, nil
	}
	blockingTypes := make(map[string]struct{}, len(storagedto.StorageBlockingReferenceOwnerTypes()))
	for _, t := range storagedto.StorageBlockingReferenceOwnerTypes() {
		blockingTypes[t] = struct{}{}
	}
	rows, err := storagerepository.NewStore(db).ListResourceReferencesByResources(
		context.Background(),
		"",
		"",
		cleaned,
		500,
	)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, ok := blockingTypes[row.OwnerType]; !ok {
			continue
		}
		out[row.ResourceID] = append(out[row.ResourceID], formatStructuredStorageObjectRef(row))
	}
	return out, nil
}

func formatStructuredStorageObjectRef(row storagedto.ResourceReference) storagedto.StorageObjectRef {
	kind := "业务引用"
	refID := row.OwnerID
	title := row.UserID
	switch row.OwnerType {
	case storagedto.ResourceReferenceOwnerCanvasProject:
		kind = "画布项目"
		if ownerKey, canvasID, ok := sharedassets.ParseCanvasProjectReferenceOwnerID(row.OwnerID); ok {
			refID = canvasID
			title = ownerKey
		}
	case storagedto.ResourceReferenceOwnerCanvasMediaVersion:
		kind = "画布版本"
	case storagedto.ResourceReferenceOwnerTask:
		kind = "生成任务"
	case storagedto.ResourceReferenceOwnerAsset:
		kind = "素材"
	case storagedto.ResourceReferenceOwnerCharacterCard:
		kind = "角色卡"
	case storagedto.ResourceReferenceOwnerProductCard:
		kind = "商品卡"
	case storagedto.ResourceReferenceOwnerUserVoice:
		kind = "个人音色库"
	case storagedto.ResourceReferenceOwnerOfficialAsset:
		kind = "官方素材"
	case storagedto.ResourceReferenceOwnerAgentSkill:
		kind = "技能封面"
	case storagedto.ResourceReferenceOwnerUserConfig:
		kind = "生图历史"
	case storagedto.ResourceReferenceOwnerWorkflow:
		kind = "创作工作流"
	case storagedto.ResourceReferenceOwnerAPICallLog:
		kind = "请求日志"
		title = "生成请求快照引用"
	case storagedto.ResourceReferenceOwnerBridgeArtifact:
		kind = "跨机产物"
	}
	return storagedto.StorageObjectRef{Kind: kind, ID: refID, Title: title}
}

// blockedStorageResources 使用单一 SQL EXISTS 判定资源集合是否仍被阻断性业务引用。
// 生产装配实现 BlockedReferenceLookup 时直走 BlockedResourceIDs SQL EXISTS（零截断）；
// 仅当单测注入简易 fake ReferenceLookup 时回退列表查询。
func (svc Service) blockedStorageResources(db *gorm.DB, ids []string) (map[string]bool, error) {
	if svc.deps.References == nil {
		return nil, errors.New("资源引用查询端口未配置")
	}
	if db == nil {
		db = svc.store
	}
	cleaned := normalizeResourceIDs(ids)
	if len(cleaned) == 0 {
		return map[string]bool{}, nil
	}
	if blockedLookup, ok := svc.deps.References.(BlockedReferenceLookup); ok {
		return blockedLookup.BlockedResourceIDs(db, cleaned)
	}
	refsByID, err := svc.listStorageReferencesBatch(db, cleaned)
	if err != nil {
		return nil, err
	}
	blocked := make(map[string]bool, len(refsByID))
	for id, refs := range refsByID {
		if len(refs) > 0 {
			blocked[id] = true
		}
	}
	return blocked, nil
}

func (svc Service) listStorageReferencesBatch(db *gorm.DB, ids []string) (map[string][]storagedto.StorageObjectRef, error) {
	if svc.deps.References == nil {
		return nil, errors.New("资源引用查询端口未配置")
	}
	if db == nil {
		db = svc.store
	}
	cleaned := normalizeResourceIDs(ids)
	if len(cleaned) == 0 {
		return map[string][]storagedto.StorageObjectRef{}, nil
	}
	if batchLookup, ok := svc.deps.References.(BatchReferenceLookup); ok {
		return batchLookup.ListReferencesBatch(db, cleaned)
	}
	out := make(map[string][]storagedto.StorageObjectRef, len(cleaned))
	for _, id := range cleaned {
		refs, err := svc.deps.References.ListReferences(db, id)
		if err != nil {
			return nil, err
		}
		if len(refs) > 0 {
			out[id] = refs
		}
	}
	return out, nil
}

// InvalidateAccountStorageUsage 失效账号存储用量缓存（画布到期回收提交后由装配层调用，确保配额立即可见释放）。
func (svc Service) InvalidateAccountStorageUsage(userID string) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return
	}
	svc.runtime().Invalidate(userID)
}

// UserAssetBlockingRef 描述单个资源被用户自身角色卡、商品卡或个人音色库引用的占用明细，
// 供 users 模块 AssetUseGuard 在删除素材前向用户返回清晰的引用阻断提示。
type UserAssetBlockingRef struct {
	ResourceID string `json:"resourceId"`
	OwnerType  string `json:"ownerType"`
	OwnerID    string `json:"ownerId"`
}

// FindBlockingUserAssetReferences 在调用方事务 tx 内查询指定用户的候选资源是否仍被
// 角色卡（character_card）、商品卡（product_card）或个人音色（user_voice）引用。
func FindBlockingUserAssetReferences(tx *gorm.DB, userID string, resourceIDs []string) ([]UserAssetBlockingRef, error) {
	if tx == nil {
		return nil, errors.New("查询素材引用占用缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	cleaned := normalizeResourceIDs(resourceIDs)
	if userID == "" || len(cleaned) == 0 {
		return []UserAssetBlockingRef{}, nil
	}
	txCtx := context.Background()
	if tx.Statement != nil && tx.Statement.Context != nil {
		txCtx = tx.Statement.Context
	}
	ownerTypes := []string{
		storagedto.ResourceReferenceOwnerCharacterCard,
		storagedto.ResourceReferenceOwnerProductCard,
		storagedto.ResourceReferenceOwnerUserVoice,
	}
	refs, err := storagerepository.NewStore(tx).ListResourceReferencesByResourcesAndOwnerTypesTx(
		txCtx, tx, userID, cleaned, ownerTypes, 500,
	)
	if err != nil {
		return nil, err
	}
	out := make([]UserAssetBlockingRef, 0, len(refs))
	for _, ref := range refs {
		out = append(out, UserAssetBlockingRef{
			ResourceID: ref.ResourceID,
			OwnerType:  ref.OwnerType,
			OwnerID:    ref.OwnerID,
		})
	}
	return out, nil
}

// DeleteResourceReferencesByUserAndOwnerTypesTx 在调用方事务内按用户与引用类型批量删除结构化资源引用，
// 供删号/注销级联清理角色卡、商品卡与个人音色库索引使用。
func DeleteResourceReferencesByUserAndOwnerTypesTx(
	ctx context.Context,
	tx *gorm.DB,
	userID string,
	ownerTypes []string,
) error {
	if tx == nil {
		return errors.New("删除用户结构化资源引用缺少事务连接")
	}
	return storagerepository.NewStore(tx).DeleteResourceReferencesByUserAndOwnerTypesTx(ctx, tx, userID, ownerTypes)
}
