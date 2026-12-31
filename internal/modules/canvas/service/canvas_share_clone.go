package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
	sharedassets "mfncanvas/internal/shared/assets"
)

const (
	sharedCanvasCloneCleanupTimeout = 30 * time.Second
	// defaultMaxSharedCloneFileBytes 是策略返回非正值时的单文件流式拷贝防御硬上限（64 MiB）。
	defaultMaxSharedCloneFileBytes int64 = 64 << 20
)

// CanvasShareCloneDeps 封装公开分享跨账号深克隆所需的存储隔离复制与清理依赖。
type CanvasShareCloneDeps struct {
	CanvasDuplicateDeps
	// CloneResource 将源分享账号的白名单 ready 资源流式复制到目标用户存储空间，返回新 resourceID。
	// 未设置时自动使用 StorageService 执行默认流式复制（含单文件上限与每日上传配额预检/原子记账）。
	CloneResource func(ctx context.Context, sourceOwnerKey, targetUserID, sourceResourceID string) (newResourceID string, err error)
	// CleanupClonedResources 在复制中途失败或落库失败时清理已为目标用户创建的孤儿资源（软删并入 resource_deletion_jobs）。
	// 未设置时自动使用 StorageService.ReleaseUnreferencedResourcesTx 执行事务清理并在提交后失效配额缓存。
	CleanupClonedResources func(ctx context.Context, targetUserID string, resourceIDs []string) error
	// StorageService 可选默认存储服务，提供流式资源复制、单文件/总体积/日配额预检、原子日配额记账、孤儿资源清理与缓存失效能力。
	StorageService *storagesvc.Service
}

// CloneSharedCanvasProject 按 D1 方案 A（严格跨账号隔离）将公开分享画布深克隆到目标账号：
//  1. 事务外：校验分享令牌有效/未过期/未撤销，直接以 PublicCanvasProject 白名单投影文档作为克隆起点
//     （彻底杜绝源用户 agentConfig/pendingAgentRequest/sidePanel/agentPanel/assetId/节点私有字段泄露），
//     批量读取源账号健康 ready 资源（已强删或非 ready 的断链资源宽容跳过而不中止整画布克隆）；
//     在零下载前按显式 targetUserID 一次性只读预检单文件上限（与落盘一致的 GeneratedFileMB）、总存储容量与 DailyUploadMB，
//     随后流式复制健康资源到目标用户空间生成 oldID -> newID 映射（任一硬错误立即清理孤儿资源并失效配额缓存，零白扣日额度）；
//  2. 文档重写与断链剥离：经 shared/assets.RewriteResourceIDsInAny 统一重写全部健康资源引用，
//     并将缺失源资源 ID 从克隆文档安全剥离（使坏节点优雅降级为 idle 占位，多 URL 文本精准保留健康 URL），
//     复位节点运行态并补齐媒体绑定，断言零残留源账号 ID 与无内嵌媒体；
//  3. 单一事务落库：WithQuota(targetUserID) → LockCanvasOwnerTx(targetOwnerKey) → AdmitSaveTx 复核结构化配额
//     → ChargeDailyUploadBytesTx 原子记账真实总克隆字节 → 插入目标画布与 resource_references；
//     落库失败事务整体回滚（零白扣日额度）并立即清理孤儿资源与失效配额缓存。
func CloneSharedCanvasProject(
	ctx context.Context,
	store *gorm.DB,
	deps CanvasShareCloneDeps,
	targetOwnerKey string,
	targetUserID string,
	shareToken string,
) (CanvasProjectCloneSummary, error) {
	ctx = kernel.EnsureContext(ctx)
	targetOwnerKey = strings.TrimSpace(targetOwnerKey)
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		targetUserID = targetOwnerKey
	}
	shareToken = strings.TrimSpace(shareToken)
	if store == nil {
		return CanvasProjectCloneSummary{}, kernel.NewAppError(http.StatusInternalServerError, "画布存储未初始化")
	}
	if targetOwnerKey == "" {
		return CanvasProjectCloneSummary{}, kernel.BadRequest("目标账号无效")
	}
	if shareToken == "" {
		return CanvasProjectCloneSummary{}, kernel.NotFound("分享链接不存在或已失效")
	}

	// 阶段 1（事务外）：校验分享有效并直接构建 PublicCanvasProject 白名单投影起点与资源白名单。
	share, sourceProject, err := SharedCanvasProject(store.WithContext(ctx), shareToken)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CanvasProjectCloneSummary{}, kernel.NotFound("分享链接不存在或已失效")
		}
		return CanvasProjectCloneSummary{}, err
	}
	publicView, allowedResources, err := PublicCanvasProject(sourceProject, shareToken)
	if err != nil {
		return CanvasProjectCloneSummary{}, kernel.BadRequest("分享画布数据格式无效")
	}
	publicRaw, err := json.Marshal(publicView)
	if err != nil {
		return CanvasProjectCloneSummary{}, kernel.BadRequest("分享画布数据格式无效")
	}

	// 事务外预校验目标用户存储可写与结构化配额，尽早失败避免无谓拷贝大对象。
	if err := admitCanvasDuplicateSaveTx(store.WithContext(ctx), deps.CanvasDuplicateDeps, targetUserID, "", int64(len(publicRaw))); err != nil {
		return CanvasProjectCloneSummary{}, err
	}

	// 事务外流式复制白名单健康资源到目标用户空间；已强删或非 ready 的单节点源资源记入 missingIDs 宽容剥离。
	allowedIDs := sortedAllowedResourceIDs(allowedResources)
	resourceMap := make(map[string]string, len(allowedIDs))
	missingIDs := make(map[string]struct{})
	createdIDs := make([]string, 0, len(allowedIDs))
	var totalClonedBytes int64
	cleanupCreated := func() {
		if len(createdIDs) == 0 {
			if deps.StorageService != nil {
				deps.StorageService.InvalidateAccountStorageUsage(targetUserID)
			}
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sharedCanvasCloneCleanupTimeout)
		defer cancel()
		if cleanupErr := cleanupSharedClonedResources(cleanupCtx, store, deps, targetOwnerKey, targetUserID, createdIDs); cleanupErr != nil {
			slog.Warn("清理分享克隆孤儿资源失败",
				"target_user_id", targetUserID,
				"resource_ids", createdIDs,
				"err", cleanupErr,
			)
		}
	}

	if len(allowedIDs) > 0 {
		if deps.CloneResource != nil {
			for _, oldID := range allowedIDs {
				newID, copyErr := deps.CloneResource(ctx, share.OwnerKey, targetUserID, oldID)
				if copyErr != nil {
					if isMissingSharedSourceResourceErr(copyErr) {
						missingIDs[oldID] = struct{}{}
						continue
					}
					cleanupCreated()
					return CanvasProjectCloneSummary{}, copyErr
				}
				newID = strings.TrimSpace(newID)
				if newID == "" {
					cleanupCreated()
					return CanvasProjectCloneSummary{}, kernel.NewAppError(http.StatusInternalServerError, "复制分享媒体资源失败")
				}
				resourceMap[oldID] = newID
				createdIDs = append(createdIDs, newID)
			}
		} else {
			if deps.StorageService == nil {
				return CanvasProjectCloneSummary{}, kernel.NewAppError(http.StatusInternalServerError, "缺少媒体克隆服务")
			}
			readyByID, batchErr := deps.StorageService.BatchGetReadyResources(share.OwnerKey, allowedIDs)
			if batchErr != nil {
				return CanvasProjectCloneSummary{}, batchErr
			}
			readySources := make([]storagedto.Resource, 0, len(readyByID))
			sourceSizes := make([]int64, 0, len(readyByID))
			for _, oldID := range allowedIDs {
				srcRes, ok := readyByID[oldID]
				if !ok {
					// 源资源已强删或非 ready：跳过拷贝并在文档重写阶段安全剥离，不中止整画布克隆。
					missingIDs[oldID] = struct{}{}
					continue
				}
				readySources = append(readySources, srcRes)
				sourceSizes = append(sourceSizes, srcRes.Size)
			}
			if len(readySources) > 0 {
				maxFileBytes, limitErr := deps.StorageService.MaxGeneratedFileBytes()
				if limitErr != nil {
					return CanvasProjectCloneSummary{}, limitErr
				}
				if maxFileBytes <= 0 {
					maxFileBytes = defaultMaxSharedCloneFileBytes
				}
				// 零下载前一次性按显式 targetUserID 只读预检单文件上限、总容量与每日上传限额，绝不提前扣减日额度。
				if err := deps.StorageService.PrecheckCloneQuota(targetUserID, sourceSizes); err != nil {
					return CanvasProjectCloneSummary{}, err
				}
				for _, srcRes := range readySources {
					stored, missing, copyErr := cloneReadySharedResourceForTarget(ctx, deps.StorageService, targetUserID, srcRes, maxFileBytes)
					if copyErr != nil {
						cleanupCreated()
						return CanvasProjectCloneSummary{}, copyErr
					}
					if missing {
						missingIDs[srcRes.ID] = struct{}{}
						continue
					}
					resourceMap[srcRes.ID] = stored.ID
					createdIDs = append(createdIDs, stored.ID)
					totalClonedBytes += stored.Bytes
				}
			}
		}
	}

	// 阶段 2：基于白名单投影重写健康资源 ID、安全剥离缺失源资源 ID、复位运行态并执行内嵌媒体与源账号 ID 零残留校验。
	now := time.Now().UTC().Format(time.RFC3339Nano)
	newCanvasID := uuid.NewString()
	resolvedTitle := resolveSharedCloneTitle(sourceProject.Title, publicRaw)
	clonedPayload, err := buildSharedClonedCanvasPayload(publicRaw, shareToken, newCanvasID, resolvedTitle, now, resourceMap, missingIDs, allowedIDs)
	if err != nil {
		cleanupCreated()
		return CanvasProjectCloneSummary{}, err
	}
	if deps.ContainsInlineMedia != nil && deps.ContainsInlineMedia(clonedPayload) {
		cleanupCreated()
		return CanvasProjectCloneSummary{}, kernel.BadRequest("画布数据包含内嵌媒体，请先上传到资源存储")
	}
	clonedProject, err := CanvasProjectFromRaw(targetOwnerKey, clonedPayload)
	if err != nil {
		cleanupCreated()
		return CanvasProjectCloneSummary{}, kernel.BadRequest("分享画布数据格式无效")
	}
	clonedProject.ID = newCanvasID
	clonedProject.Revision = 1
	clonedProject.CreatedAt = now
	clonedProject.UpdatedAt = now

	// 阶段 3（单一事务落库）：WithQuota → LockCanvasOwnerTx → AdmitSaveTx 复核配额 → 原子扣减日上传额度 → 插入画布与 resource_references。
	quotaFn := resolveSharedCloneQuotaLock(deps)
	var saved canvasmodel.CanvasProject
	err = withCanvasDuplicateQuota(quotaFn, targetUserID, func() error {
		return store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, targetOwnerKey); err != nil {
				return err
			}
			if err := admitCanvasDuplicateSaveTx(tx, deps.CanvasDuplicateDeps, targetUserID, newCanvasID, int64(len(clonedProject.ProjectData))); err != nil {
				return err
			}
			if deps.StorageService != nil && totalClonedBytes > 0 {
				if err := deps.StorageService.ChargeDailyUploadBytesTx(tx, targetUserID, totalClonedBytes); err != nil {
					return err
				}
			}
			var saveErr error
			saved, saveErr = canvasrepo.SaveUserCanvasProjectTx(tx, clonedProject, 0)
			return saveErr
		})
	})
	if err != nil {
		cleanupCreated()
		return CanvasProjectCloneSummary{}, err
	}
	if deps.StorageService != nil {
		deps.StorageService.InvalidateAccountStorageUsage(targetUserID)
	}
	if deps.OnChanged != nil {
		deps.OnChanged(targetOwnerKey, saved.ID)
	}
	return buildCanvasProjectCloneSummary(saved), nil
}

func resolveSharedCloneQuotaLock(deps CanvasShareCloneDeps) func(userID string, fn func() error) error {
	if deps.WithQuota != nil {
		return deps.WithQuota
	}
	if deps.StorageService != nil {
		return deps.StorageService.WithAccountQuota
	}
	return nil
}

func isMissingSharedSourceResourceErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, os.ErrNotExist) {
		return true
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && (appErr.Status == http.StatusNotFound || appErr.Reason == kernel.ReasonNotFound) {
		return true
	}
	return false
}

func cloneReadySharedResourceForTarget(
	ctx context.Context,
	storageService *storagesvc.Service,
	targetUserID string,
	srcRes storagedto.Resource,
	maxFileBytes int64,
) (storagesvc.StoredResource, bool, error) {
	if srcRes.Size > maxFileBytes {
		return storagesvc.StoredResource{}, false, storagesvc.StorageCapacityError(kernel.ReasonUploadFileTooLarge, "分享画布中的媒体文件超过单文件大小上限")
	}
	stream, err := storageService.OpenResourceFileContext(ctx, srcRes, "", "")
	if err != nil {
		if isMissingSharedSourceResourceErr(err) {
			return storagesvc.StoredResource{}, true, nil
		}
		return storagesvc.StoredResource{}, false, err
	}
	defer func() {
		if stream.Body != nil {
			_ = stream.Body.Close()
		}
	}()
	tempFile, err := storagesvc.StreamToTempFile(stream.Body, maxFileBytes, "canvas-share-clone")
	if err != nil {
		if errors.Is(err, storagesvc.ErrMediaStreamLimitExceeded) {
			return storagesvc.StoredResource{}, false, storagesvc.StorageCapacityError(kernel.ReasonUploadFileTooLarge, "分享画布中的媒体文件超过单文件大小上限")
		}
		return storagesvc.StoredResource{}, false, err
	}
	defer tempFile.CloseAndRemove()

	mimeType := strings.TrimSpace(srcRes.MimeType)
	if mimeType == "" {
		mimeType = strings.TrimSpace(stream.MimeType)
	}
	stored, err := storageService.StoreGeneratedResourceFromFileContext(
		ctx,
		targetUserID,
		mimeType,
		tempFile.Path,
		tempFile.Size,
		srcRes.Width,
		srcRes.Height,
		srcRes.DurationMs,
	)
	if err != nil {
		return storagesvc.StoredResource{}, false, err
	}
	return stored, false, nil
}

func cleanupSharedClonedResources(
	ctx context.Context,
	store *gorm.DB,
	deps CanvasShareCloneDeps,
	targetOwnerKey string,
	targetUserID string,
	resourceIDs []string,
) error {
	if len(resourceIDs) == 0 {
		if deps.StorageService != nil {
			deps.StorageService.InvalidateAccountStorageUsage(targetUserID)
		}
		return nil
	}
	if deps.CleanupClonedResources != nil {
		if err := deps.CleanupClonedResources(ctx, targetUserID, resourceIDs); err != nil {
			return err
		}
		if deps.StorageService != nil {
			deps.StorageService.InvalidateAccountStorageUsage(targetUserID)
		}
		return nil
	}
	if deps.StorageService == nil || store == nil {
		return nil
	}
	released := false
	err := withCanvasDuplicateQuota(resolveSharedCloneQuotaLock(deps), targetUserID, func() error {
		return store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := canvasrepo.LockCanvasOwnerTx(tx, targetOwnerKey); err != nil {
				return err
			}
			result, releaseErr := deps.StorageService.ReleaseUnreferencedResourcesTx(tx, targetUserID, resourceIDs)
			if releaseErr != nil {
				return releaseErr
			}
			released = len(result.Deleted) > 0
			return nil
		})
	})
	if err != nil {
		return err
	}
	// 清理孤儿资源事务提交后立即失效目标账号存储配额缓存，避免短时误报配额不足。
	deps.StorageService.InvalidateAccountStorageUsage(targetUserID)
	if released {
		deps.StorageService.RefreshStorageJobBacklog()
	}
	return nil
}

func sortedAllowedResourceIDs(allowed map[string]bool) []string {
	out := make([]string, 0, len(allowed))
	for id, ok := range allowed {
		if ok && strings.TrimSpace(id) != "" {
			out = append(out, strings.TrimSpace(id))
		}
	}
	sort.Strings(out)
	return out
}

func resolveSharedCloneTitle(sourceTitle string, publicPayload json.RawMessage) string {
	title := strings.TrimSpace(sourceTitle)
	if title == "" {
		extracted, _, _ := ExtractCanvasProjectSummaryFields(string(publicPayload))
		title = strings.TrimSpace(extracted)
	}
	if title == "" {
		title = canvasDefaultUntitledTitle
	}
	return truncateCanvasRunes(title, canvasDuplicateTitleMaxRunes)
}

func buildSharedClonedCanvasPayload(
	publicPayload json.RawMessage,
	shareToken string,
	newCanvasID string,
	title string,
	now string,
	resourceMap map[string]string,
	missingIDs map[string]struct{},
	allowedIDs []string,
) (json.RawMessage, error) {
	var doc map[string]any
	if err := json.Unmarshal(publicPayload, &doc); err != nil || doc == nil {
		return nil, kernel.BadRequest("分享画布数据格式无效")
	}
	doc["id"] = newCanvasID
	doc["title"] = title
	doc["createdAt"] = now
	doc["updatedAt"] = now
	doc["revision"] = int64(1)
	delete(doc, "activeChatId")
	doc["chatSessions"] = []any{}

	// 先把 PublicCanvasProject 投影出的本分享令牌公开资源 URL 还原为标准 /api/resources/<id> 形态，
	// 再统一交由权威 sharedassets.RewriteResourceIDsInAny 一次性重写全部健康资源引用。
	publicPrefix := "/api/public/canvas-shares/" + shareToken + "/resources/"
	normalized := restorePublicShareResourceURLsInAny(doc, publicPrefix)
	rewritten, ok := sharedassets.RewriteResourceIDsInAny(normalized, resourceMap).(map[string]any)
	if !ok || rewritten == nil {
		return nil, kernel.BadRequest("分享画布数据格式无效")
	}
	// 对已强删或非 ready 的缺失源资源 ID 执行宽容剥离，使坏节点优雅降级为「素材已清理」占位且零源 ID 残留。
	if len(missingIDs) > 0 {
		if stripped, ok := stripMissingSharedResourcesInAny(rewritten, "", missingIDs).(map[string]any); ok && stripped != nil {
			rewritten = stripped
		}
	}

	if nodes, ok := rewritten["nodes"].([]any); ok {
		for _, rawNode := range nodes {
			node, _ := rawNode.(map[string]any)
			if node == nil {
				continue
			}
			meta, _ := node["metadata"].(map[string]any)
			if meta == nil {
				continue
			}
			document.ResetClonedNodeRuntimeState(meta)
			sanitizeClonedSharedNodeGenerationMetadata(meta)
			normalizeClonedMissingMediaNode(node, meta, missingIDs)
			syncClonedMediaNodeBindings(node, meta)
		}
	}

	// 后置零残留断言：确认克隆结果不再残留任何源账号 allowedIDs（含已映射与已剥离缺失 ID），也不含未映射的外来资源引用。
	createdSet := make(map[string]struct{}, len(resourceMap))
	sourceSet := make(map[string]struct{}, len(allowedIDs))
	for _, oldID := range allowedIDs {
		newID := resourceMap[oldID]
		if newID != "" {
			createdSet[newID] = struct{}{}
		}
		if oldID != "" && oldID != newID {
			sourceSet[oldID] = struct{}{}
		}
	}
	for _, remainingID := range sharedassets.ExtractResourceIDsFromAny(rewritten) {
		if _, leaked := sourceSet[remainingID]; leaked {
			return nil, kernel.NewAppError(http.StatusInternalServerError, "分享画布资源重写校验失败")
		}
		if _, owned := createdSet[remainingID]; !owned {
			return nil, kernel.NewAppError(http.StatusInternalServerError, "分享画布包含未授权的资源引用")
		}
	}

	encoded, err := json.Marshal(rewritten)
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(encoded), publicPrefix) {
		return nil, kernel.NewAppError(http.StatusInternalServerError, "分享画布公开链接重写校验失败")
	}
	return json.RawMessage(encoded), nil
}

func stripMissingSharedResourcesInAny(value any, parentKey string, missingIDs map[string]struct{}) any {
	if value == nil || len(missingIDs) == 0 {
		return value
	}
	switch item := value.(type) {
	case string:
		cleaned, _ := sharedassets.StripResourceRefsInText(item, missingIDs)
		return cleaned
	case map[string]any:
		out := make(map[string]any, len(item))
		for key, child := range item {
			if (key == "videoPreview" || key == "imageRotation") && anyValueHasMissingResource(child, missingIDs) {
				continue
			}
			if text, ok := child.(string); ok {
				if isCanvasBareResourceIDField(key) {
					if _, miss := missingIDs[strings.TrimSpace(text)]; miss {
						continue
					}
				}
				cleaned, changed := sharedassets.StripResourceRefsInText(text, missingIDs)
				if changed {
					if strings.TrimSpace(cleaned) == "" {
						continue
					}
					out[key] = cleaned
					continue
				}
				out[key] = text
				continue
			}
			out[key] = stripMissingSharedResourcesInAny(child, key, missingIDs)
		}
		return out
	case []any:
		out := make([]any, 0, len(item))
		for _, child := range item {
			if text, ok := child.(string); ok {
				if isCanvasBareResourceIDField(parentKey) {
					if _, miss := missingIDs[strings.TrimSpace(text)]; miss {
						continue
					}
				}
				cleaned, changed := sharedassets.StripResourceRefsInText(text, missingIDs)
				if changed {
					if strings.TrimSpace(cleaned) == "" {
						continue
					}
					out = append(out, cleaned)
					continue
				}
				out = append(out, text)
				continue
			}
			out = append(out, stripMissingSharedResourcesInAny(child, parentKey, missingIDs))
		}
		return out
	default:
		return value
	}
}

func anyValueHasMissingResource(value any, missingIDs map[string]struct{}) bool {
	for _, id := range sharedassets.ExtractResourceIDsFromAny(value) {
		if _, miss := missingIDs[id]; miss {
			return true
		}
	}
	return false
}

// normalizeClonedMissingMediaNode 当媒体节点主资源因源资源已强删被剥离后，将其状态降级为 idle 并清理陈旧预览/素材绑定。
func normalizeClonedMissingMediaNode(node, meta map[string]any, missingIDs map[string]struct{}) {
	if len(missingIDs) == 0 || !isCanvasMediaKind(canvasStringValue(node["type"])) {
		return
	}
	if firstCanvasResourceID(canvasStringValue(meta["storageKey"]), canvasStringValue(meta["content"])) != "" {
		return
	}
	if strings.TrimSpace(canvasStringValue(meta["content"])) != "" {
		return
	}
	delete(meta, "storageKey")
	delete(meta, "previewContent")
	delete(meta, "assetId")
	meta["status"] = "idle"
}

func restorePublicShareResourceURLsInAny(value any, publicPrefix string) any {
	if publicPrefix == "" || value == nil {
		return value
	}
	switch item := value.(type) {
	case string:
		if strings.Contains(item, publicPrefix) {
			return strings.ReplaceAll(item, publicPrefix, "/api/resources/")
		}
		return item
	case []any:
		out := make([]any, len(item))
		for i, child := range item {
			out[i] = restorePublicShareResourceURLsInAny(child, publicPrefix)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(item))
		for key, child := range item {
			out[key] = restorePublicShareResourceURLsInAny(child, publicPrefix)
		}
		return out
	default:
		return value
	}
}

// sanitizeClonedSharedNodeGenerationMetadata 清理跨账号克隆副本中失去上游支撑的生成字段：
// 公开分享白名单已剥离 references 与 mask，若残留 generationType="edit" 会导致克隆用户点击重试必报「参考图片已丢失」；
// 同时样片运行态与绑定键（videoDraft* / taskBackend）已由 document.ResetClonedNodeRuntimeState 统一清除，此处不再重复定义清单。
func sanitizeClonedSharedNodeGenerationMetadata(meta map[string]any) {
	if meta == nil {
		return
	}
	if strings.EqualFold(strings.TrimSpace(canvasStringValue(meta["generationType"])), "edit") && !hasNonEmptyMetadataRefs(meta["references"]) {
		delete(meta, "generationType")
	}
}

func hasNonEmptyMetadataRefs(raw any) bool {
	switch items := raw.(type) {
	case []string:
		for _, item := range items {
			if strings.TrimSpace(item) != "" {
				return true
			}
		}
	case []any:
		for _, item := range items {
			if strings.TrimSpace(canvasStringValue(item)) != "" {
				return true
			}
		}
	}
	return false
}

// syncClonedMediaNodeBindings 保证克隆后媒体节点与锚点卡节点的内部 storageKey/voiceSampleResourceKey 与重写后的 URL 保持一致：
// - image/video/audio：对齐 storageKey 与 /api/resources/<newId>/file；
// - character：经 anchorcard.NormalizeInternalResourceKey 回填 outfits[].storageKey 与 voiceSampleResourceKey 并标准化；
// - product：回填 images[].storageKey、清理断链空槽位的 activeImageIds 并标准化。
func syncClonedMediaNodeBindings(node, meta map[string]any) {
	nodeType := strings.ToLower(strings.TrimSpace(canvasStringValue(node["type"])))
	switch nodeType {
	case "character":
		rawCard, ok := meta["characterCard"].(map[string]any)
		if !ok || rawCard == nil {
			return
		}
		card := anchorcard.ParseCharacterCardFromMap(rawCard)
		if key := anchorcard.NormalizeInternalResourceKey(card.VoiceSampleResourceKey, card.VoiceSampleURL); key != "" {
			card.VoiceSampleResourceKey = key
		}
		for i := range card.Outfits {
			if key := anchorcard.NormalizeInternalResourceKey(card.Outfits[i].StorageKey, card.Outfits[i].PreviewURL); key != "" {
				card.Outfits[i].StorageKey = key
			}
		}
		meta["characterCard"] = anchorcard.CharacterToMap(anchorcard.NormalizeCharacterCard(card))
	case "product":
		rawCard, ok := meta["productCard"].(map[string]any)
		if !ok || rawCard == nil {
			return
		}
		card := anchorcard.ParseProductCardFromMap(rawCard)
		validPayloadIDs := make(map[string]struct{}, len(card.Images))
		for i := range card.Images {
			if key := anchorcard.NormalizeInternalResourceKey(card.Images[i].StorageKey, card.Images[i].PreviewURL); key != "" {
				card.Images[i].StorageKey = key
			}
			if strings.TrimSpace(card.Images[i].StorageKey) != "" || strings.TrimSpace(card.Images[i].PreviewURL) != "" {
				validPayloadIDs[card.Images[i].ID] = struct{}{}
			}
		}
		// 清理因源资源缺失被剥离后失去有效图片载荷的断链 activeImageIds。
		filteredActive := make([]string, 0, len(card.ActiveImageIds))
		for _, id := range card.ActiveImageIds {
			if _, ok := validPayloadIDs[id]; ok {
				filteredActive = append(filteredActive, id)
			}
		}
		card.ActiveImageIds = filteredActive
		meta["productCard"] = anchorcard.ProductToMap(anchorcard.NormalizeProductCard(card, true))
	default:
		if !isCanvasMediaKind(nodeType) {
			return
		}
		resourceID := firstCanvasResourceID(canvasStringValue(meta["storageKey"]), canvasStringValue(meta["content"]))
		if resourceID == "" {
			return
		}
		meta["storageKey"] = storagesvc.ResourceStorageKey(resourceID)
		meta["content"] = storagesvc.ResourceFileURL(resourceID)
	}
}
