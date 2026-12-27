package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
)

// cloudUploadPartRecord 持久化单个已上传云端分片的序号、ETag 与字节数。
type cloudUploadPartRecord struct {
	PartNumber int    `json:"partNumber"`
	ETag       string `json:"etag"`
	Size       int64  `json:"size"`
}

// cloudUploadSessionState 序列化存储在 upload_reservations.parts_json 中，
// 使任意 Go 实例无需本机文件即可接管分片上传与最终合并。
type cloudUploadSessionState struct {
	Filename    string                  `json:"filename"`
	ContentType string                  `json:"contentType"`
	Width       int                     `json:"width,omitempty"`
	Height      int                     `json:"height,omitempty"`
	DurationMs  int64                   `json:"durationMs,omitempty"`
	Parts       []cloudUploadPartRecord `json:"parts"`
}

func parseCloudUploadSessionState(raw string) (cloudUploadSessionState, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return cloudUploadSessionState{
			Filename:    "upload.bin",
			ContentType: "application/octet-stream",
			Parts:       []cloudUploadPartRecord{},
		}, nil
	}
	var state cloudUploadSessionState
	if err := json.Unmarshal([]byte(trimmed), &state); err != nil {
		return cloudUploadSessionState{}, fmt.Errorf("解析分片会话状态失败：%w", err)
	}
	if state.Parts == nil {
		state.Parts = []cloudUploadPartRecord{}
	}
	if strings.TrimSpace(state.Filename) == "" {
		state.Filename = "upload.bin"
	}
	if strings.TrimSpace(state.ContentType) == "" {
		state.ContentType = "application/octet-stream"
	}
	return state, nil
}

func upsertCloudUploadPart(parts []cloudUploadPartRecord, next cloudUploadPartRecord) []cloudUploadPartRecord {
	updated := false
	for i := range parts {
		if parts[i].PartNumber == next.PartNumber {
			parts[i] = next
			updated = true
			break
		}
	}
	if !updated {
		parts = append(parts, next)
	}
	sort.Slice(parts, func(i, j int) bool {
		return parts[i].PartNumber < parts[j].PartNumber
	})
	return parts
}

func (svc Service) createCloudUploadSession(
	ctx context.Context,
	actor Actor,
	req CreateUploadSessionRequest,
	storageSetting storagedto.PrivateStorageSetting,
) (*CreateUploadSessionResult, error) {
	provider, err := selectCloudStorageProvider(storageSetting)
	if err != nil {
		return nil, err
	}
	location, err := svc.upsertPlatformStorageLocationTx(svc.store.WithContext(ctx), provider)
	if err != nil {
		return nil, fmt.Errorf("同步对象存储位置失败：%w", err)
	}
	if location == nil {
		return nil, errors.New("对象存储位置同步失败")
	}
	contentType := SanitizeUploadMetaField(strings.Split(req.ContentType, ";")[0], 128)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	filename := SanitizeUploadMetaField(req.Filename, 255)
	if filename == "" {
		filename = "upload" + ExtensionForContentType(contentType)
	}
	kind := NormalizeResourceKind("", contentType)
	now := time.Now().UTC()
	objectKey := strings.Trim(
		strings.Trim(provider.PathPrefix, "/")+"/"+actor.ID+"/"+kind+"/"+now.Format("2006/01/02")+"/"+uuid.NewString()+ExtensionForContentType(contentType),
		"/",
	)

	uploadID := "upl-" + uuid.NewString()
	reservation, err := svc.reserveFileUpload(actor.ID, req.Size, false, storagedto.UploadReservationChunk, uploadID, UploadReservationTTL, UploadMaxActiveSessions)
	if err != nil {
		return nil, err
	}
	releaseReservation := func() {
		_ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(uploadID)
	}

	multipartUploadID, err := svc.createMultipartUploadContext(ctx, provider, objectKey, contentType)
	if err != nil {
		releaseReservation()
		if storageMod.IsCircuitOpen(err) {
			return nil, fmt.Errorf("%w：%w", ErrStorageCircuitOpen, err)
		}
		return nil, err
	}
	initialState := cloudUploadSessionState{
		Filename:    filename,
		ContentType: contentType,
		Width:       req.Width,
		Height:      req.Height,
		DurationMs:  req.DurationMs,
		Parts:       []cloudUploadPartRecord{},
	}
	abortCloud := func() {
		abortCtx, cancel := kernel.BoundedContext(30 * time.Second)
		defer cancel()
		_ = svc.abortMultipartUploadContext(abortCtx, provider, objectKey, multipartUploadID)
	}
	encodedState, err := json.Marshal(initialState)
	if err != nil {
		abortCloud()
		releaseReservation()
		return nil, err
	}
	if err := storagerepository.NewStore(svc.store).SetUploadReservationCloudMultipart(
		uploadID, actor.ID, location.ID, objectKey, multipartUploadID, string(encodedState),
	); err != nil {
		abortCloud()
		releaseReservation()
		return nil, err
	}
	chunkCount := int((req.Size + UploadChunkSizeBytes - 1) / UploadChunkSizeBytes)
	return &CreateUploadSessionResult{
		UploadID:   uploadID,
		ChunkSize:  UploadChunkSizeBytes,
		ChunkCount: chunkCount,
		ExpiresAt:  reservation.ExpiresAt,
	}, nil
}

func (svc Service) putCloudUploadChunk(
	ctx context.Context,
	actor Actor,
	reservation *storagemodel.UploadReservation,
	index int,
	expectedChunk int64,
	body io.Reader,
) error {
	provider, ok := svc.providerFromLocationID(reservation.StorageLocationID)
	if !ok {
		return errors.New("上传会话关联的对象存储位置不可用")
	}
	state, err := parseCloudUploadSessionState(reservation.PartsJSON)
	if err != nil {
		return err
	}
	// 单分片最大 8MiB，按 expectedChunk+1 受控读入以校验精确长度、执行首片魔数嗅探并满足 S3 ReadSeeker。
	data, err := io.ReadAll(io.LimitReader(body, expectedChunk+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > expectedChunk {
		return StorageCapacityError(kernel.ReasonUploadFileTooLarge, "分片过大")
	}
	if int64(len(data)) != expectedChunk {
		return errors.New("分片大小不匹配，请重新上传")
	}
	detectedMime := ""
	if index == 0 {
		probeLen := minInt(len(data), 512)
		validatedMime, mimeErr := validateStoredMediaType(state.ContentType, data[:probeLen])
		if mimeErr != nil {
			return StorageCapacityError(kernel.ReasonUploadFileTypeNotAllowed, mimeErr.Error())
		}
		detectedMime = validatedMime
	}
	partNumber := index + 1
	etag, err := svc.uploadMultipartPartContext(
		ctx, provider, reservation.ObjectKey, reservation.MultipartUploadID,
		partNumber, int64(len(data)), bytes.NewReader(data),
	)
	if err != nil {
		if storageMod.IsCircuitOpen(err) {
			return fmt.Errorf("%w：%w", ErrStorageCircuitOpen, err)
		}
		return err
	}
	return storagerepository.NewStore(svc.store).UpdateUploadReservationPartsTx(
		reservation.ID, actor.ID,
		func(current *storagemodel.UploadReservation) (string, error) {
			if err := ValidateUploadReservation(current, actor.ID); err != nil {
				return "", err
			}
			curState, parseErr := parseCloudUploadSessionState(current.PartsJSON)
			if parseErr != nil {
				return "", parseErr
			}
			if detectedMime != "" {
				curState.ContentType = detectedMime
			}
			curState.Parts = upsertCloudUploadPart(curState.Parts, cloudUploadPartRecord{
				PartNumber: partNumber,
				ETag:       etag,
				Size:       int64(len(data)),
			})
			encoded, marshalErr := json.Marshal(curState)
			if marshalErr != nil {
				return "", marshalErr
			}
			return string(encoded), nil
		},
	)
}

func (svc Service) completeCloudUploadSession(
	ctx context.Context,
	actor Actor,
	initial *storagemodel.UploadReservation,
) (UploadedStorageObject, error) {
	if !svc.canUseGlobalStorage(ctx) {
		return UploadedStorageObject{}, errors.New("服务端对象存储未启用")
	}
	store := storagerepository.NewStore(svc.store)
	reservation, err := store.GetUploadReservation(initial.ID)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	if reservation.UserID != actor.ID {
		return UploadedStorageObject{}, errors.New("无权访问该上传会话")
	}
	if reservation.ConsumedAt != "" {
		return svc.completedUploadResult(actor.ID, reservation.ID, reservation)
	}
	if err := ValidateUploadReservation(reservation, actor.ID); err != nil {
		return UploadedStorageObject{}, err
	}
	state, err := parseCloudUploadSessionState(reservation.PartsJSON)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	expectedCount := int((reservation.Size + UploadChunkSizeBytes - 1) / UploadChunkSizeBytes)
	if len(state.Parts) != expectedCount {
		return UploadedStorageObject{}, errors.New("分片不完整，请重新上传")
	}
	byNumber := make(map[int]cloudUploadPartRecord, len(state.Parts))
	for _, part := range state.Parts {
		byNumber[part.PartNumber] = part
	}
	var total int64
	multipartParts := make([]storage.MultipartPart, 0, expectedCount)
	for idx := 0; idx < expectedCount; idx++ {
		partNumber := idx + 1
		rec, ok := byNumber[partNumber]
		if !ok || strings.TrimSpace(rec.ETag) == "" {
			return UploadedStorageObject{}, errors.New("分片不完整，请重新上传")
		}
		expected := UploadChunkExpectedSize(reservation.Size, idx, expectedCount)
		if rec.Size != expected {
			return UploadedStorageObject{}, errors.New("分片大小不匹配，请重新上传")
		}
		total += rec.Size
		multipartParts = append(multipartParts, storage.MultipartPart{
			PartNumber: partNumber,
			ETag:       rec.ETag,
		})
	}
	if total != reservation.Size {
		return UploadedStorageObject{}, errors.New("分片合并大小不匹配")
	}

	provider, ok := svc.providerFromLocationID(reservation.StorageLocationID)
	if !ok {
		return UploadedStorageObject{}, errors.New("上传会话关联的对象存储位置不可用")
	}
	etag, err := svc.completeMultipartUploadContext(ctx, provider, reservation.ObjectKey, reservation.MultipartUploadID, multipartParts)
	if err != nil {
		// 并发竞态或崩溃恢复：
		// 1) 若另一实例已完成并消费预留，直接幂等返回同一资源；
		// 2) 若另一实例刚刚在云端完成合并但尚未提交 DB（或合并后崩溃），通过轻量 HeadObject 核对完整对象，
		//    核对通过后继续进入带唯一 uploadKey + owner 锁的 persistReadyResource，天然等待并发提交并幂等复用或接管自愈。
		if latest, latestErr := store.GetUploadReservation(reservation.ID); latestErr == nil && latest != nil && latest.ConsumedAt != "" {
			return svc.completedUploadResult(actor.ID, reservation.ID, latest)
		}
		if !storageMod.IsCircuitOpen(err) {
			if head, headErr := svc.headStorageObjectContext(ctx, provider, reservation.ObjectKey, ""); headErr == nil && head.ContentLength == reservation.Size {
				etag = strings.Trim(strings.TrimSpace(head.ETag), `"`)
				err = nil
			}
		}
	}
	if err != nil {
		if latest, latestErr := store.GetUploadReservation(reservation.ID); latestErr == nil && latest != nil && latest.ConsumedAt != "" {
			return svc.completedUploadResult(actor.ID, reservation.ID, latest)
		}
		if storageMod.IsCircuitOpen(err) {
			return UploadedStorageObject{}, fmt.Errorf("%w：%w", ErrStorageCircuitOpen, err)
		}
		return UploadedStorageObject{}, err
	}

	mimeType := strings.TrimSpace(strings.Split(state.ContentType, ";")[0])
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	kind := NormalizeResourceKind("", mimeType)
	uploadKey := NormalizedResourceUploadKey("chunk-upload:" + reservation.ID)
	now := time.Now()
	resource := &storagedto.Resource{
		ID:               uuid.NewString(),
		UserID:           actor.ID,
		Kind:             kind,
		Status:           storagedto.ResourceStatusReady,
		Provider:         kernel.FirstNonBlankRaw(provider.Vendor, provider.Type, provider.ID),
		Endpoint:         provider.Endpoint,
		Bucket:           provider.Bucket,
		StorageSettingID: reservation.StorageLocationID,
		ObjectKey:        reservation.ObjectKey,
		MimeType:         mimeType,
		Size:             reservation.Size,
		Width:            state.Width,
		Height:           state.Height,
		DurationMs:       state.DurationMs,
		ETag:             kernel.FirstNonEmpty(etag, reservation.MultipartUploadID),
		UploadKey:        uploadKey,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	svc.probeCloudUploadedMediaContext(ctx, provider, resource)
	// 云端 Multipart 合并共享同一 objectKey，并发 duplicate 时绝不能删除该已合并对象，故 cleanup 留空。
	persisted, err := svc.persistReadyResource(resource, actor.ID, uploadKey, reservation.ID, func() {}, nil, nil)
	if err != nil {
		if latest, latestErr := store.GetUploadReservation(reservation.ID); latestErr == nil && latest != nil && latest.ConsumedAt != "" {
			return svc.completedUploadResult(actor.ID, reservation.ID, latest)
		}
		// 非并发 duplicate 失败：云端对象已合并但 DB 未落库，登记异步物理删除任务防止云端永久孤儿对象。
		svc.enqueueOrphanCloudObjectDeletion(*resource)
		return UploadedStorageObject{}, err
	}
	if persisted.ID == resource.ID && resource.Kind == "video" {
		svc.schedulePlaybackTranscode(resource.ID)
	}
	return ToStoredResource(persisted).toUploadedObject(), nil
}

// enqueueOrphanCloudObjectDeletion 将已完成云端合并但未能持久化到 resources 表的孤儿对象登记到
// resource_deletion_jobs，交由后台删除 worker 异步回收，避免云存储产生永久孤儿文件。
func (svc Service) enqueueOrphanCloudObjectDeletion(resource storagedto.Resource) {
	if svc.store == nil || strings.TrimSpace(resource.ObjectKey) == "" {
		return
	}
	shared, err := storagerepository.NewStore(svc.store).ResourceStorageReferenceCount(resource, nil)
	if err != nil {
		slog.Warn("检查云分片孤儿对象引用计数失败，跳过自动登记删除任务",
			"resource_id", resource.ID, "object_key", resource.ObjectKey, "err", err)
		return
	}
	if shared > 0 {
		return
	}
	job := resourceObjectDeletionJob(resource, resource.ObjectKey, time.Now().UTC(), false)
	if err := storagerepository.NewStore(svc.store).CreateResourceDeletionJob(&job); err != nil {
		slog.Warn("登记云分片孤儿对象删除任务失败",
			"resource_id", resource.ID, "object_key", resource.ObjectKey, "err", err)
		return
	}
	svc.RefreshStorageJobBacklog()
}

// cloudUploadMediaProbeMaxBytes 是云分片合并后 Range 轻量探测媒体头的读取上限（1 MiB）。
const cloudUploadMediaProbeMaxBytes = 1 << 20

// probeCloudUploadedMediaContext 在云分片合并完成后通过受控 Range 读取对象头部字节，
// 调用 ProbeStoredMedia 补齐缺失的 width/height/durationMs；探测失败静默降级不阻断入库。
func (svc Service) probeCloudUploadedMediaContext(ctx context.Context, provider storagedto.StorageProvider, resource *storagedto.Resource) {
	if svc.deps.ProbeStoredMedia == nil || resource == nil {
		return
	}
	if resource.Kind != "video" && resource.Kind != "audio" {
		return
	}
	needsSize := resource.Kind == "video" && (resource.Width <= 0 || resource.Height <= 0)
	needsDuration := resource.DurationMs <= 0
	if !needsSize && !needsDuration {
		return
	}
	rangeEnd := int64(cloudUploadMediaProbeMaxBytes - 1)
	if resource.Size > 0 && resource.Size-1 < rangeEnd {
		rangeEnd = resource.Size - 1
	}
	if rangeEnd < 0 {
		return
	}
	probeCtx, cancel := context.WithTimeout(kernel.EnsureContext(ctx), 15*time.Second)
	defer cancel()
	stream, err := svc.getStorageObjectStreamContext(probeCtx, provider, resource.ObjectKey, fmt.Sprintf("bytes=0-%d", rangeEnd))
	if err != nil || stream.Body == nil {
		return
	}
	defer stream.Body.Close()
	sample, err := io.ReadAll(io.LimitReader(stream.Body, cloudUploadMediaProbeMaxBytes))
	if err != nil || len(sample) == 0 {
		return
	}
	svc.deps.ProbeStoredMedia(resource, sample, "")
}

// abortExpiredCloudUploadReservation 对未消费的过期云端 Multipart 会话调用 AbortMultipartUpload 释放碎片。
// 返回 true 表示可以安全删除数据库行（无需 Abort、Abort 成功、或对应存储位置已移除）。
// 调用方必须注入带受控出站连接池的 Service，严禁在此处构造临时 outbound.NewPool()。
func abortExpiredCloudUploadReservation(ctx context.Context, svc *Service, row storagemodel.UploadReservation) bool {
	multipartID := strings.TrimSpace(row.MultipartUploadID)
	objectKey := strings.TrimSpace(row.ObjectKey)
	if multipartID == "" || objectKey == "" {
		return true
	}
	// 已消费会话已合并为正式对象，绝不能再调用 Abort。
	if row.Status == storagedto.UploadReservationStatusConsumed || strings.TrimSpace(row.ConsumedAt) != "" {
		return true
	}
	if svc == nil {
		return false
	}
	provider, ok := svc.providerFromLocationID(row.StorageLocationID)
	if !ok {
		return true
	}
	return svc.abortMultipartUploadContext(ctx, provider, objectKey, multipartID) == nil
}
