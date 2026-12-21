package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
)

// StoreGeneratedResourceContext 沿生成 worker ctx 将结果字节落入 Resource（无云存储时默认本机落盘）。
func (svc Service) StoreGeneratedResourceContext(ctx context.Context, userID, mimeType string, data []byte, width, height int, durationMs int64) (StoredResource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return StoredResource{}, errors.New("生成结果无法保存为存储引用")
	}
	if len(data) == 0 {
		return StoredResource{}, errors.New("上游返回空作品")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	mimeType, err := validateStoredMediaType(mimeType, data)
	if err != nil {
		return StoredResource{}, err
	}
	kind := NormalizeResourceKind("", mimeType)
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := ImageDimensions(data); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	reservation, err := svc.reserveFileUpload(userID, int64(len(data)), true, UploadReservationGenerated, "", UploadReservationTempTTL, 0)
	if err != nil {
		return StoredResource{}, err
	}
	defer func() { _ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(reservation.ID) }()
	ctx = WithUploadReservationID(ctx, reservation.ID)
	resource, err := svc.storeResourceBytesContext(ctx, userID, kind, "generated"+ExtensionForContentType(mimeType), mimeType, data, width, height, durationMs, nil)
	if err != nil {
		return StoredResource{}, err
	}
	return ToStoredResource(resource), nil
}

// UploadUserResourceContext 沿上传请求 ctx 将用户上传字节落 Resource；idempotencyKey 非空时按 UploadKey 幂等。
func (svc Service) UploadUserResourceContext(ctx context.Context, userID, fileName, mimeType string, data []byte, idempotencyKey string, width, height int, durationMs int64) (StoredResource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return StoredResource{}, errors.New(kernel.MsgLoginRequired)
	}
	if len(data) == 0 {
		return StoredResource{}, errors.New("请选择要上传的文件")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	mimeType, err := validateStoredMediaType(mimeType, data)
	if err != nil {
		return StoredResource{}, err
	}
	kind := NormalizeResourceKind("", mimeType)
	if strings.TrimSpace(fileName) == "" {
		fileName = "upload" + ExtensionForContentType(mimeType)
	}
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := ImageDimensions(data); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	uploadKey := NormalizedResourceUploadKey(idempotencyKey)
	if uploadKey != nil {
		existing, err := storagerepository.NewStore(svc.store).GetResourceByUploadKey(userID, *uploadKey)
		if err == nil {
			if existing.Status == storagedto.ResourceStatusPending {
				return StoredResource{}, errors.New("相同文件正在上传，请稍后重试")
			}
			if existing.Status == storagedto.ResourceStatusReady {
				return ToStoredResource(&existing), nil
			}
			_ = storagerepository.NewStore(svc.store).DeleteResourceRow(existing.ID)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return StoredResource{}, err
		}
	}
	reservationID := UploadReservationIDFromContext(ctx)
	if reservationID == "" {
		reserved, reserveErr := svc.reserveFileUpload(userID, int64(len(data)), false, storagedto.UploadReservationWhole, "", UploadReservationTempTTL, 0)
		if reserveErr != nil {
			return StoredResource{}, reserveErr
		}
		reservationID = reserved.ID
		defer func() { _ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(reservationID) }()
	}
	ctx = WithUploadReservationID(ctx, reservationID)
	resource, err := svc.storeResourceBytesContext(ctx, userID, kind, fileName, mimeType, data, width, height, durationMs, uploadKey)
	if err != nil {
		return StoredResource{}, err
	}
	return ToStoredResource(resource), nil
}

func (svc Service) uploadUserResourceFromFile(ctx context.Context, userID, fileName, mimeType, filePath string, size int64, idempotencyKey string, width, height int, durationMs int64) (StoredResource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return StoredResource{}, errors.New(kernel.MsgLoginRequired)
	}
	if size <= 0 {
		return StoredResource{}, errors.New("请选择要上传的文件")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	probe := make([]byte, 512)
	file, err := os.Open(filePath)
	if err != nil {
		return StoredResource{}, err
	}
	n, readErr := file.Read(probe)
	_ = file.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return StoredResource{}, readErr
	}
	mimeType, err = validateStoredMediaType(mimeType, probe[:n])
	if err != nil {
		return StoredResource{}, err
	}
	kind := NormalizeResourceKind("", mimeType)
	if strings.TrimSpace(fileName) == "" {
		fileName = "upload" + ExtensionForContentType(mimeType)
	}
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := ImageDimensionsFromFile(filePath); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	uploadKey := NormalizedResourceUploadKey(idempotencyKey)
	if uploadKey != nil {
		existing, err := storagerepository.NewStore(svc.store).GetResourceByUploadKey(userID, *uploadKey)
		if err == nil {
			if existing.Status == storagedto.ResourceStatusPending {
				return StoredResource{}, errors.New("相同文件正在上传，请稍后重试")
			}
			if existing.Status == storagedto.ResourceStatusReady {
				return ToStoredResource(&existing), nil
			}
			_ = storagerepository.NewStore(svc.store).DeleteResourceRow(existing.ID)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return StoredResource{}, err
		}
	}
	file, err = os.Open(filePath)
	if err != nil {
		return StoredResource{}, err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(hasher, file)
	closeErr := file.Close()
	if copyErr != nil {
		return StoredResource{}, copyErr
	}
	if closeErr != nil {
		return StoredResource{}, closeErr
	}
	if written != size {
		return StoredResource{}, errors.New("上传文件大小不匹配")
	}
	resource, err := svc.storeResourceContentContext(ctx, userID, kind, fileName, mimeType, ResourceContentSource{
		Size: written, PayloadHash: hex.EncodeToString(hasher.Sum(nil)), Path: filePath,
	}, width, height, durationMs, uploadKey)
	if err != nil {
		return StoredResource{}, err
	}
	return ToStoredResource(resource), nil
}

func (svc Service) storeResourceBytesContext(ctx context.Context, userID, kind, fileName, mimeType string, data []byte, width, height int, durationMs int64, uploadKey *string) (*storagedto.Resource, error) {
	sum := sha256.Sum256(data)
	return svc.storeResourceContentContext(ctx, userID, kind, fileName, mimeType, ResourceContentSource{
		Size: int64(len(data)), PayloadHash: hex.EncodeToString(sum[:]), Data: data,
	}, width, height, durationMs, uploadKey)
}

// storeResourceContent 先写对象/临时文件，再在 DB 事务内创建 ready 资源行：
// 对象写入失败直接返回；DB 失败会清理已写对象；同 uploadKey 并发创建时返回已就绪资源并清理重复对象。
func (svc Service) storeResourceContentContext(ctx context.Context, userID, kind, fileName, mimeType string, source ResourceContentSource, width, height int, durationMs int64, uploadKey *string) (*storagedto.Resource, error) {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return nil, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	now := time.Now()
	resource := &storagedto.Resource{
		ID: uuid.NewString(), UserID: userID, Kind: kind, Status: storagedto.ResourceStatusPending,
		Provider: "local", MimeType: mimeType, Size: source.Size, Width: width, Height: height,
		DurationMs: durationMs, UploadKey: uploadKey, CreatedAt: now, UpdatedAt: now,
	}
	resource.ObjectKey = LocalResourceObjectKey(userID, kind, fileName, mimeType, now)

	var cloudProvider storagedto.StorageProvider
	var cloudLocationID string
	useOSS := false
	if HasAdminStorageProvider(storageSetting) {
		provider, selectErr := selectCloudStorageProvider(storageSetting)
		if selectErr != nil {
			return nil, selectErr
		}
		location, locErr := svc.upsertPlatformStorageLocationTx(nil, provider)
		if locErr != nil {
			return nil, fmt.Errorf("同步对象存储位置失败：%w", locErr)
		}
		if location == nil {
			return nil, errors.New("对象存储位置同步失败")
		}
		cloudProvider = provider
		cloudLocationID = location.ID
		useOSS = true
		resource.Provider = kernel.FirstNonBlankRaw(provider.Vendor, provider.Type, provider.ID)
		resource.Endpoint = provider.Endpoint
		resource.Bucket = provider.Bucket
		resource.StorageSettingID = location.ID
		resource.ObjectKey = strings.Trim(strings.Trim(provider.PathPrefix, "/")+"/"+userID+"/"+kind+"/"+now.Format("2006/01/02")+"/"+resource.ID+ExtensionForContentType(mimeType), "/")
	}

	payloadHash := source.PayloadHash
	cleanupObject := func() {}
	offloadTargetKey := ""
	offloadAfter := false
	offloadEnabled := storageSetting.OffloadEnabled == nil || *storageSetting.OffloadEnabled
	var writeErr error
	if useOSS {
		targetKey := resource.ObjectKey
		offloadTargetKey = targetKey
		writeErr = svc.putStorageObjectStreamContext(ctx, cloudProvider, targetKey, mimeType, source.Size, source.Open)
		if writeErr != nil {
			if !offloadEnabled {
				return nil, fmt.Errorf("对象存储写入失败且本地补传已关闭：%w", writeErr)
			}
			// 对象存储失败时兜底本机，不静默丢失作品，并在同一事务登记补传任务。
			if budgetErr := ensureLocalOffloadBudget(storageSetting, source.Size); budgetErr == nil {
				localKey := LocalResourceObjectKey(userID, kind, fileName, mimeType, now)
				localErr := PutLocalObjectStream(localKey, source.Open)
				svc.observeStorageOperation(localDiskProvider(), "put", localErr)
				if localErr == nil {
					resource.Provider = "local"
					resource.Endpoint = ""
					resource.Bucket = ""
					resource.StorageSettingID = ""
					resource.ObjectKey = localKey
					resource.ETag = payloadHash
					offloadAfter = true
					localObjectKey := localKey
					cleanupObject = func() { _ = DeleteLocalObject(localObjectKey) }
					writeErr = nil
				} else {
					writeErr = localErr
				}
			} else {
				writeErr = budgetErr
			}
		} else {
			resource.ETag = payloadHash
			cleanupObject = func() { _ = svc.deleteStorageObjectDataContext(ctx, cloudProvider, targetKey) }
		}
	} else {
		localKey := resource.ObjectKey
		localErr := PutLocalObjectStream(localKey, source.Open)
		svc.observeStorageOperation(localDiskProvider(), "put", localErr)
		if localErr != nil {
			writeErr = localErr
		} else {
			resource.ETag = payloadHash
			cleanupObject = func() { _ = DeleteLocalObject(localKey) }
		}
	}
	if writeErr != nil {
		return nil, fmt.Errorf("生成内容写入资源存储失败：%w", writeErr)
	}
	resource.Status = storagedto.ResourceStatusReady
	resource.Error = ""
	resource.UpdatedAt = time.Now()
	if svc.deps.ProbeStoredMedia != nil {
		svc.deps.ProbeStoredMedia(resource, source.Data, source.Path)
	}
	var offloadJob *storagedto.ResourceOffloadJob
	var offloadAssign map[string]any
	if offloadAfter {
		offloadJob, offloadAssign = newResourceOffloadJob(resource.ID, userID, resource.ObjectKey,
			cloudProvider.ID, cloudLocationID, cloudProvider.Endpoint, cloudProvider.Bucket, offloadTargetKey, source.Size)
	}
	persisted, err := svc.persistReadyResource(resource, userID, uploadKey, UploadReservationIDFromContext(ctx), cleanupObject, offloadJob, offloadAssign)
	if err != nil {
		return nil, err
	}
	if persisted.ID != resource.ID {
		// 并发同 uploadKey 上传：复用已就绪资源，当前重复对象已清理。
		return persisted, nil
	}
	if resource.Kind == "video" {
		svc.schedulePlaybackTranscode(resource.ID)
	}
	return resource, nil
}

// persistReadyResource 在事务内落 ready 资源行与补传 outbox；失败清理已写对象。
// 插入使用 OnConflict DoNothing 避免 PostgreSQL 事务内约束错误后不能再查询；冲突时查询已有资源并同事务结算预留。
func (svc Service) persistReadyResource(resource *storagedto.Resource, userID string, uploadKey *string, reservationID string, cleanup func(), offloadJob *storagedto.ResourceOffloadJob, offloadAssign map[string]any) (*storagedto.Resource, error) {
	var duplicate *storagedto.Resource
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		storeTx := storagerepository.NewStore(tx)
		createResult := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(resource)
		if createResult.Error != nil {
			return createResult.Error
		}
		if createResult.RowsAffected == 0 {
			if uploadKey == nil {
				return errors.New("资源写入冲突")
			}
			found, findErr := storeTx.GetResourceByUploadKey(userID, *uploadKey)
			if findErr != nil {
				return findErr
			}
			duplicate = &found
		} else if offloadJob != nil {
			if err := storeTx.EnqueueResourceOffloadJob(offloadJob, offloadAssign); err != nil {
				return fmt.Errorf("登记资源补传任务失败：%w", err)
			}
		}
		if reservationID != "" {
			targetID := resource.ID
			actualBytes := resource.Size
			if duplicate != nil {
				targetID = duplicate.ID
				actualBytes = duplicate.Size
			}
			consumed, err := storeTx.ConsumeUploadReservationWithResourceTx(tx, reservationID, targetID, actualBytes, time.Now().UTC())
			if err != nil {
				return err
			}
			if !consumed {
				return StorageCapacityError(kernel.ReasonUploadReservationExpired, "上传预留已失效，请重新上传")
			}
		}
		return nil
	})
	if duplicate != nil {
		cleanup()
		if duplicate.Status == storagedto.ResourceStatusReady {
			return duplicate, nil
		}
		return nil, errors.New("相同文件正在上传，请稍后重试")
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	return resource, nil
}

func selectCloudStorageProvider(storageSetting storagedto.PrivateStorageSetting) (storagedto.StorageProvider, error) {
	for _, provider := range storageSetting.Providers {
		if !provider.Enabled || !StorageProviderConfigured(provider) || provider.Type == storageProviderTypeLocal {
			continue
		}
		if provider.CapacityExceeded {
			return storagedto.StorageProvider{}, StorageCapacityError(kernel.ReasonStorageCapacityExceeded, "对象存储已达到容量上限")
		}
		return provider, nil
	}
	return storagedto.StorageProvider{}, ErrNoCloudStorageProvider
}

func ensureLocalOffloadBudget(storageSetting storagedto.PrivateStorageSetting, incoming int64) error {
	used, err := MeasureLocalStorage()
	if err != nil {
		return err
	}
	budget := storageSetting.LocalOffloadBudgetBytes
	if budget <= 0 {
		budget = 10 << 30
	}
	if used+incoming > budget {
		return StorageCapacityError(kernel.ReasonStorageOffloadBudget, "本地补传预算不足")
	}
	return nil
}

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

// DeleteStorageObject 删除当前用户自己的 Resource（硬删行 + 物理 outbox；有业务引用则阻断）。
func (svc Service) DeleteStorageObject(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	resource, err := storagerepository.NewStore(svc.store).GetResource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if svc.deps.Users != nil {
		if actor, ok := svc.deps.Users.UserFromContext(ctx); ok && resource.UserID != "" && resource.UserID != actor.ID {
			return errors.New("无权删除该对象")
		}
	}
	refs, refErr := svc.listStorageReferences(id)
	if refErr != nil {
		return refErr
	}
	if len(refs) > 0 {
		return errors.New("资源仍被引用，无法删除")
	}
	jobs, jobErr := svc.buildResourceDeletionJobs([]storagedto.Resource{resource})
	if jobErr != nil {
		return jobErr
	}
	if err := storagerepository.NewStore(svc.store).SoftDeleteResourcesWithJobs([]storagedto.Resource{resource}, jobs); err != nil {
		return err
	}
	svc.RefreshStorageJobBacklog()
	if len(jobs) > 0 {
		svc.runAsync(func(parent context.Context) {
			// 后台物理删除由回调异步执行：使用 2 分钟有界上下文，并继承关停取消信号。
			ctx, cancel := context.WithTimeout(kernel.EnsureContext(parent), 2*time.Minute)
			defer cancel()
			svc.drainResourceDeletionJobsContext(ctx, len(jobs))
		})
	}
	return nil
}

func (svc Service) listStorageReferences(id string) ([]storagedto.StorageObjectRef, error) {
	if svc.deps.References == nil {
		return nil, errors.New("资源引用查询端口未配置")
	}
	return svc.deps.References.ListReferences(id)
}

// RunResourceDeletionWorker 后台排空资源物理删除 outbox，ctx 取消即退出。
func (svc Service) RunResourceDeletionWorker(ctx context.Context) error {
	svc.drainResourceDeletionJobsContext(ctx, 32)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			svc.drainResourceDeletionJobsContext(ctx, 32)
		}
	}
}

func (svc Service) drainResourceDeletionJobsContext(ctx context.Context, limit int) {
	defer svc.RefreshStorageJobBacklog()
	owner := kernel.PrefixedID("delw")
	for index := 0; index < limit; index++ {
		if ctx.Err() != nil {
			return
		}
		job, err := storagerepository.NewStore(svc.store).ClaimNextResourceDeletionJob(owner, ResourceDeletionLease)
		if err != nil {
			slog.Warn(fmt.Sprintf("resource deletion claim: %v", err))
			return
		}
		if job == nil {
			return
		}
		// 每条物理删除使用独立有界 context，避免上游连接悬挂或请求断开影响清理与重试。
		jobCtx, cancelJob := context.WithTimeout(ctx, ResourceDeletionLease)
		err = svc.executeResourceDeletionJobContext(jobCtx, job)
		cancelJob()
		if err != nil {
			delay := ResourceDeletionRetryDelay(job.Attempts)
			if retryErr := storagerepository.NewStore(svc.store).RetryResourceDeletionJob(job.ID, owner, err.Error(), time.Now().UTC().Add(delay)); retryErr != nil {
				slog.Warn(fmt.Sprintf("resource deletion retry %s: %v", job.ID, retryErr))
			}
			continue
		}
		if err := storagerepository.NewStore(svc.store).CompleteResourceDeletionJob(job.ID, owner); err != nil {
			slog.Warn(fmt.Sprintf("resource deletion complete %s: %v", job.ID, err))
		}
	}
}

func (svc Service) executeResourceDeletionJobContext(ctx context.Context, job *storagedto.ResourceDeletionJob) error {
	if job == nil {
		return errors.New("删除任务为空")
	}
	objectKey := strings.TrimSpace(job.ObjectKey)
	if objectKey == "" {
		return errors.New("删除任务缺少 objectKey")
	}
	if job.Endpoint == storagerepository.LocalPlaybackEndpointSentinel() {
		return DeleteLocalPlaybackObject(objectKey)
	}
	resource := storagedto.Resource{
		ID: job.ResourceID, UserID: job.UserID, Provider: job.Provider, Endpoint: job.Endpoint,
		Bucket: job.Bucket, StorageSettingID: job.StorageSettingID, ObjectKey: objectKey,
	}
	if strings.TrimSpace(job.ResourceID) != "" {
		refs, refErr := svc.listStorageReferences(job.ResourceID)
		if refErr != nil {
			return refErr
		}
		if len(refs) > 0 {
			return errors.New("资源仍被引用，无法删除")
		}
	}
	return svc.deleteResourceBytesContext(ctx, resource)
}

func (svc Service) buildResourceDeletionJobs(resources []storagedto.Resource) ([]storagedto.ResourceDeletionJob, error) {
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ID)
	}
	physical := map[string]storagedto.Resource{}
	for _, resource := range resources {
		if strings.TrimSpace(resource.ObjectKey) == "" {
			continue
		}
		shared, err := storagerepository.NewStore(svc.store).ResourceStorageReferenceCount(resource, ids)
		if err != nil {
			return nil, err
		}
		if shared > 0 {
			continue
		}
		physical[ResourceStorageIdentity(resource)] = resource
	}
	keys := make([]string, 0, len(physical))
	for key := range physical {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	now := time.Now().UTC()
	jobs := make([]storagedto.ResourceDeletionJob, 0, len(keys)*2)
	for _, key := range keys {
		resource := physical[key]
		jobs = append(jobs, resourceObjectDeletionJob(resource, resource.ObjectKey, now, false))
		if resource.PlaybackStatus == storagedto.PlaybackStatusReady &&
			strings.TrimSpace(resource.PlaybackObjectKey) != "" &&
			resource.PlaybackObjectKey != resource.ObjectKey {
			localPlayback := strings.EqualFold(strings.TrimSpace(resource.Provider), "local") ||
				resource.Provider == "" || resource.Provider == LocalStorageProviderID || resource.Provider == storageProviderTypeLocal
			jobs = append(jobs, resourceObjectDeletionJob(resource, resource.PlaybackObjectKey, now, localPlayback))
		}
	}
	return jobs, nil
}

func resourceObjectDeletionJob(resource storagedto.Resource, objectKey string, now time.Time, localPlayback bool) storagedto.ResourceDeletionJob {
	endpoint := resource.Endpoint
	if localPlayback {
		endpoint = storagerepository.LocalPlaybackEndpointSentinel()
	}
	return storagedto.ResourceDeletionJob{
		ID: kernel.PrefixedID("rdel"), UserID: resource.UserID, ResourceID: resource.ID,
		Provider: resource.Provider, Endpoint: endpoint, Bucket: resource.Bucket,
		StorageSettingID: resource.StorageSettingID, ObjectKey: objectKey,
		Status: storagedto.ResourceDeletionStatusPending, NextAttemptAt: now,
		CreatedAt: now, UpdatedAt: now,
	}
}

func (svc Service) deleteResourceBytesContext(ctx context.Context, resource storagedto.Resource) error {
	if resource.PlaybackObjectKey != "" {
		if err := DeleteLocalPlaybackObject(resource.PlaybackObjectKey); err != nil {
			return err
		}
	}
	provider, err := svc.providerForResource(resource)
	if err != nil {
		return err
	}
	if provider.Type == storageProviderTypeLocal {
		return DeleteLocalObject(resource.ObjectKey)
	}
	return svc.deleteStorageObjectDataContext(ctx, provider, resource.ObjectKey)
}
