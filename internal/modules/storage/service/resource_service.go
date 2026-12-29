package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

// StoreGeneratedResourceContext 沿生成 worker ctx 将结果字节落入 Resource（无云存储时默认本机落盘）。
// 大视频/大音频请显式调用 StoreGeneratedResourceFromFileContext 走零整包流式上传。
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

// StoreGeneratedResourceFromFileContext 基于本地文件流式落库生成结果，避免大视频/音频整包进入堆内存：
// 仅读取前 512 字节校验 MIME 魔数、以 io.Copy 流式计算 SHA-256，并通过 ResourceContentSource.Path
// 流式写入对象存储或本机磁盘；媒体元数据探测同样直接复用文件路径。
func (svc Service) StoreGeneratedResourceFromFileContext(ctx context.Context, userID, mimeType, filePath string, size int64, width, height int, durationMs int64) (StoredResource, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return StoredResource{}, errors.New("生成结果无法保存为存储引用")
	}
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return StoredResource{}, errors.New("上游返回空作品")
	}
	info, statErr := os.Stat(filePath)
	if statErr != nil {
		return StoredResource{}, statErr
	}
	if info.IsDir() || info.Size() <= 0 {
		return StoredResource{}, errors.New("上游返回空作品")
	}
	if size <= 0 {
		size = info.Size()
	}
	if info.Size() != size {
		return StoredResource{}, errors.New("生成结果文件大小不匹配")
	}
	probe := make([]byte, mediaStreamHeadProbeBytes)
	file, err := os.Open(filePath)
	if err != nil {
		return StoredResource{}, err
	}
	n, readErr := file.Read(probe)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		_ = file.Close()
		return StoredResource{}, readErr
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	mimeType, err = validateStoredMediaType(mimeType, probe[:n])
	if err != nil {
		_ = file.Close()
		return StoredResource{}, err
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		_ = file.Close()
		return StoredResource{}, seekErr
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
		return StoredResource{}, errors.New("生成结果文件大小不匹配")
	}
	kind := NormalizeResourceKind("", mimeType)
	if kind == "image" && (width <= 0 || height <= 0) {
		if decodedWidth, decodedHeight := ImageDimensionsFromFile(filePath); decodedWidth > 0 && decodedHeight > 0 {
			width, height = decodedWidth, decodedHeight
		}
	}
	reservation, err := svc.reserveFileUpload(userID, written, true, UploadReservationGenerated, "", UploadReservationTempTTL, 0)
	if err != nil {
		return StoredResource{}, err
	}
	defer func() { _ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(reservation.ID) }()
	ctx = WithUploadReservationID(ctx, reservation.ID)
	resource, err := svc.storeResourceContentContext(ctx, userID, kind, "generated"+ExtensionForContentType(mimeType), mimeType, ResourceContentSource{
		Size:        written,
		PayloadHash: hex.EncodeToString(hasher.Sum(nil)),
		Path:        filePath,
	}, width, height, durationMs, nil)
	if err != nil {
		return StoredResource{}, err
	}
	return ToStoredResource(resource), nil
}

// GetUserResourceContext 按当前账号与 ctx 读取未删除的持久化资源元数据，供 Agent 准备类工具等内部用例核验归属与大小。
func (svc Service) GetUserResourceContext(ctx context.Context, userID, resourceID string) (storagedto.Resource, error) {
	userID = strings.TrimSpace(userID)
	resourceID = strings.TrimSpace(resourceID)
	if userID == "" || resourceID == "" {
		return storagedto.Resource{}, kernel.BadRequest("资源参数无效")
	}
	return storagerepository.NewStore(svc.store.WithContext(ctx)).GetResourceForUser(userID, resourceID)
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
				if conflictErr := validateResourceUploadIdentity(existing, int64(len(data)), kind, mimeType); conflictErr != nil {
					return StoredResource{}, conflictErr
				}
				return StoredResource{}, kernel.Conflict("相同文件正在上传，请稍后重试")
			}
			if existing.Status == storagedto.ResourceStatusReady {
				if conflictErr := validateResourceUploadIdentity(existing, int64(len(data)), kind, mimeType); conflictErr != nil {
					return StoredResource{}, conflictErr
				}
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
				if conflictErr := validateResourceUploadIdentity(existing, size, kind, mimeType); conflictErr != nil {
					return StoredResource{}, conflictErr
				}
				return StoredResource{}, kernel.Conflict("相同文件正在上传，请稍后重试")
			}
			if existing.Status == storagedto.ResourceStatusReady {
				if conflictErr := validateResourceUploadIdentity(existing, size, kind, mimeType); conflictErr != nil {
					return StoredResource{}, conflictErr
				}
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

// storeResourceContentContext 先写对象/临时文件，再在 DB 事务内创建 ready 资源行：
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
		location, locErr := svc.upsertPlatformStorageLocationTx(svc.store.WithContext(ctx), provider)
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
				if storageMod.IsCircuitOpen(writeErr) {
					return nil, fmt.Errorf("%w：%w", ErrStorageCircuitOpen, writeErr)
				}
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

// persistReadyResource 在账号配额锁与 owner 事务锁内落 ready 资源行与补传 outbox；失败清理已写对象。
// 插入使用 OnConflict DoNothing 避免 PostgreSQL 事务内约束错误后不能再查询；冲突时查询已有资源并同事务结算预留。
func (svc Service) persistReadyResource(resource *storagedto.Resource, userID string, uploadKey *string, reservationID string, cleanup func(), offloadJob *storagedto.ResourceOffloadJob, offloadAssign map[string]any) (*storagedto.Resource, error) {
	var duplicate *storagedto.Resource
	err := svc.runtime().WithQuota(userID, func() error {
		return svc.store.Transaction(func(tx *gorm.DB) error {
			if err := storagerepository.LockResourceOwnerTx(tx, userID); err != nil {
				return err
			}
			storeTx := storagerepository.NewStore(tx)
			created, createErr := storeTx.CreateResourceOnConflictDoNothingTx(tx, resource)
			if createErr != nil {
				return createErr
			}
			if !created {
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
	})
	if duplicate != nil {
		cleanup()
		if conflictErr := validateResourceUploadIdentity(*duplicate, resource.Size, resource.Kind, resource.MimeType); conflictErr != nil {
			return nil, conflictErr
		}
		if duplicate.Status == storagedto.ResourceStatusReady {
			return duplicate, nil
		}
		return nil, kernel.Conflict("相同文件正在上传，请稍后重试")
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	svc.runtime().Invalidate(userID)
	return resource, nil
}

func selectCloudStorageProvider(storageSetting storagedto.PrivateStorageSetting) (storagedto.StorageProvider, error) {
	for _, provider := range storageSetting.Providers {
		if !provider.Enabled || !StorageProviderConfigured(provider) || provider.Type == storageProviderTypeLocal {
			continue
		}
		// 容量超限仅作为观测告警指标与前端提示，绝不阻断线上上传或生成入库。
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

// validateResourceUploadIdentity 校验复用同一幂等键的请求与已就绪资源是否属于同一文件，防止不同文件静默串用。
func validateResourceUploadIdentity(existing storagedto.Resource, size int64, kind, mimeType string) error {
	if existing.Size != size ||
		!strings.EqualFold(strings.TrimSpace(existing.Kind), strings.TrimSpace(kind)) ||
		!strings.EqualFold(strings.TrimSpace(existing.MimeType), strings.TrimSpace(mimeType)) {
		return kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, "相同幂等键不能用于上传不同文件")
	}
	return nil
}
