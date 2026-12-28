package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
)

func (svc Service) actorFromContext(ctx context.Context) (Actor, error) {
	if svc.deps.Users == nil {
		return Actor{}, errors.New(kernel.MsgLoginRequired)
	}
	actor, ok := svc.deps.Users.UserFromContext(ctx)
	if !ok || strings.TrimSpace(actor.ID) == "" {
		return Actor{}, errors.New(kernel.MsgLoginRequired)
	}
	return actor, nil
}

func (svc Service) canUseGlobalStorage(ctx context.Context) bool {
	if svc.deps.Users == nil {
		return false
	}
	actor, ok := svc.deps.Users.UserFromContext(ctx)
	if !ok || strings.TrimSpace(actor.ID) == "" || actor.Role == storageRoleGuest {
		return false
	}
	return true
}

func storageMegabytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return n << 20
}

func storageGigabytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return n << 30
}

// CreateUploadSession 创建分片上传会话：校验配额/限额并落 upload_reservations 与临时目录。
func (svc Service) CreateUploadSession(ctx context.Context, req CreateUploadSessionRequest) (*CreateUploadSessionResult, error) {
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if req.Size <= 0 {
		return nil, StorageCapacityError(kernel.ReasonUploadFileTooLarge, "上传大小无效")
	}
	if err := svc.requireStorageWritable(actor.ID); err != nil {
		return nil, err
	}
	if _, err := validateStoredMediaType(req.ContentType, nil); err != nil {
		return nil, StorageCapacityError(kernel.ReasonUploadFileTypeNotAllowed, err.Error())
	}
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return nil, err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	policy, err := svc.runtimePolicy()
	if err != nil {
		return nil, err
	}
	maxFile := storageMegabytes(policy.Resource.ResourceUploadMB)
	if maxFile > 0 && req.Size >= maxFile {
		return nil, StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个上传文件必须小于 %dMB", policy.Resource.ResourceUploadMB))
	}
	// 云对象存储启用时走 S3/OSS/COS/TOS Multipart 无状态分片上传，任意实例均可接收分片并完成合并。
	if HasAdminStorageProvider(storageSetting) {
		return svc.createCloudUploadSession(ctx, actor, req, storageSetting)
	}
	uploadID := "upl-" + uuid.NewString()
	reservation, err := svc.reserveFileUpload(actor.ID, req.Size, false, storagedto.UploadReservationChunk, uploadID, UploadReservationTTL, UploadMaxActiveSessions)
	if err != nil {
		return nil, err
	}
	cleanup := func() {
		_ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(uploadID)
		_ = os.RemoveAll(ChunkUploadDir(uploadID))
	}
	dir := ChunkUploadDir(uploadID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		cleanup()
		return nil, err
	}
	metaPayload, err := json.Marshal(uploadSessionMeta{
		Filename:    SanitizeUploadMetaField(req.Filename, 255),
		ContentType: SanitizeUploadMetaField(req.ContentType, 128),
		Size:        req.Size, Width: req.Width, Height: req.Height, DurationMs: req.DurationMs,
	})
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), metaPayload, 0o600); err != nil {
		cleanup()
		return nil, err
	}
	chunkCount := int((req.Size + UploadChunkSizeBytes - 1) / UploadChunkSizeBytes)
	return &CreateUploadSessionResult{
		UploadID: uploadID, ChunkSize: UploadChunkSizeBytes, ChunkCount: chunkCount,
		ExpiresAt: reservation.ExpiresAt,
	}, nil
}

// PutUploadChunk 写入单个分片：使用独立临时文件 + 原子 rename，避免半写分片。
func (svc Service) PutUploadChunk(ctx context.Context, uploadID string, index int, body io.Reader, contentLength int64) error {
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return err
	}
	if !ValidUploadID(uploadID) {
		return errors.New("上传会话不存在")
	}
	reservation, err := storagerepository.NewStore(svc.store).GetUploadReservation(uploadID)
	if err != nil {
		return err
	}
	if err := ValidateUploadReservation(reservation, actor.ID); err != nil {
		return err
	}
	if index < 0 {
		return errors.New("分片序号无效")
	}
	expectedCount := int((reservation.Size + UploadChunkSizeBytes - 1) / UploadChunkSizeBytes)
	if index >= expectedCount {
		return errors.New("分片序号超出范围")
	}
	expectedChunk := UploadChunkExpectedSize(reservation.Size, index, expectedCount)
	if expectedChunk <= 0 {
		return errors.New("分片大小无效")
	}
	if contentLength > expectedChunk {
		return StorageCapacityError(kernel.ReasonUploadFileTooLarge, "分片过大")
	}
	if strings.TrimSpace(reservation.MultipartUploadID) != "" {
		return svc.putCloudUploadChunk(ctx, actor, reservation, index, expectedChunk, body)
	}
	dir := ChunkUploadDir(uploadID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, fmt.Sprintf("chunk-%06d-*.part", index))
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	tmpPublished := false
	defer func() {
		_ = tmp.Close()
		if !tmpPublished {
			_ = os.Remove(tmpName)
		}
	}()
	written, err := io.Copy(tmp, io.LimitReader(body, expectedChunk+1))
	if err != nil {
		return err
	}
	if written > expectedChunk {
		return StorageCapacityError(kernel.ReasonUploadFileTooLarge, "分片过大")
	}
	if written != expectedChunk {
		return errors.New("分片大小不匹配，请重新上传")
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	final := filepath.Join(dir, fmt.Sprintf("chunk-%06d.bin", index))
	_ = os.Remove(final)
	if err := os.Rename(tmpName, final); err != nil {
		return err
	}
	tmpPublished = true
	return nil
}

// CompleteUploadSession 合并分片并写入 Resource：
// 同一 uploadID 的重复/并发 completion 幂等返回同一资源（CAS + 唯一 uploadKey + ResourceID）。
// 失败保留分片与预留以支持重试，仅在成功消费、显式释放或过期清理时删除临时分片目录。
func (svc Service) CompleteUploadSession(ctx context.Context, uploadID string) (UploadedStorageObject, error) {
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	if !ValidUploadID(uploadID) {
		return UploadedStorageObject{}, errors.New("上传会话不存在")
	}
	store := storagerepository.NewStore(svc.store)
	initial, err := store.GetUploadReservation(uploadID)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	if initial.UserID != actor.ID {
		return UploadedStorageObject{}, errors.New("无权访问该上传会话")
	}
	if initial.ConsumedAt != "" {
		// 已完成的上传会话直接幂等返回同一资源。
		return svc.completedUploadResult(actor.ID, uploadID, initial)
	}
	if err := ValidateUploadReservation(initial, actor.ID); err != nil {
		return UploadedStorageObject{}, err
	}
	if strings.TrimSpace(initial.MultipartUploadID) != "" {
		return svc.completeCloudUploadSession(ctx, actor, initial)
	}
	dir := ChunkUploadDir(uploadID)
	if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
		return UploadedStorageObject{}, errors.New("分片不完整，请重新上传")
	}
	releaseLock, err := AcquireUploadCompleteLock(dir)
	if err != nil {
		// 竞态：持锁者已完成并删除临时目录/消费预留，此时直接幂等返回同一资源。
		if latest, latestErr := store.GetUploadReservation(uploadID); latestErr == nil && latest != nil && latest.ConsumedAt != "" {
			return svc.completedUploadResult(actor.ID, uploadID, latest)
		}
		return UploadedStorageObject{}, err
	}
	defer releaseLock()

	reservation, err := store.GetUploadReservation(uploadID)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	if reservation.ConsumedAt != "" {
		return svc.completedUploadResult(actor.ID, uploadID, reservation)
	}
	if err := ValidateUploadReservation(reservation, actor.ID); err != nil {
		return UploadedStorageObject{}, err
	}
	chunkCount, err := VerifyUploadSessionChunks(dir, reservation)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	assembled, err := AssembleUploadChunks(dir, chunkCount)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	filename, contentType, media := ReadUploadSessionMeta(dir)
	// 以 uploadID 作为稳定幂等键，跨实例并发完成也只会对应唯一资源；
	// 资源入库同一事务内消费预留并按实际字节结算，失败回滚且保留分片供重试。
	uploadCtx := WithIdempotencyKey(WithAdmitSkipped(WithUploadReservationID(ctx, uploadID)), "chunk-upload:"+uploadID)
	result, err := svc.uploadStorageObjectFromFile(uploadCtx, filename, contentType, assembled, reservation.Size, media)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	_ = os.RemoveAll(dir)
	return result, nil
}

// completedUploadResult 读取已完成上传会话对应的唯一资源（优先预留记录的 ResourceID）。
func (svc Service) completedUploadResult(userID, uploadID string, reservation *storagemodel.UploadReservation) (UploadedStorageObject, error) {
	store := storagerepository.NewStore(svc.store)
	var resource storagedto.Resource
	var err error
	if id := strings.TrimSpace(reservation.ResourceID); id != "" {
		resource, err = store.GetResource(id)
	} else {
		key := NormalizedResourceUploadKey("chunk-upload:" + uploadID)
		if key == nil {
			return UploadedStorageObject{}, StorageCapacityError(kernel.ReasonUploadReservationExpired, "上传会话已完成")
		}
		resource, err = store.GetResourceByUploadKey(userID, *key)
	}
	if err != nil {
		return UploadedStorageObject{}, StorageCapacityError(kernel.ReasonUploadReservationExpired, "上传会话已完成")
	}
	if resource.UserID != userID || resource.Status == storagedto.ResourceStatusDeleted {
		return UploadedStorageObject{}, errors.New("无权访问该上传会话")
	}
	return ToStoredResource(&resource).toUploadedObject(), nil
}

// MaxUploadFileBytes 返回当前运行时策略允许的单个普通上传文件上限（字节）；策略读取失败显式返回错误。
func (svc Service) MaxUploadFileBytes() (int64, error) {
	policy, err := svc.runtimePolicy()
	if err != nil {
		return 0, err
	}
	return storageMegabytes(policy.Resource.ResourceUploadMB), nil
}

// MaxGeneratedFileBytes 返回当前运行时策略允许的单个生成/克隆媒体文件上限（字节），
// 与 StoreGeneratedResourceFromFileContext 落盘口径保持严格一致；策略读取失败显式返回错误。
func (svc Service) MaxGeneratedFileBytes() (int64, error) {
	policy, err := svc.runtimePolicy()
	if err != nil {
		return 0, err
	}
	return storageMegabytes(policy.Resource.GeneratedFileMB), nil
}

// UploadStorageObjectFromReader 将上传流式写入临时文件后再入库，避免整包进内存。
// 开始上传前会占用配额预留，失败释放、成功落库时按实际字节结算。
func (svc Service) UploadStorageObjectFromReader(ctx context.Context, filename, contentType string, size int64, src io.Reader, meta UploadMediaMeta) (UploadedStorageObject, error) {
	if size <= 0 {
		return UploadedStorageObject{}, StorageCapacityError(kernel.ReasonUploadFileTooLarge, "上传大小无效")
	}
	if _, err := svc.loadStorageSettings(); err != nil {
		return UploadedStorageObject{}, err
	}
	if !svc.canUseGlobalStorage(ctx) {
		return UploadedStorageObject{}, errors.New("服务端对象存储未启用")
	}
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	policy, err := svc.runtimePolicy()
	if err != nil {
		return UploadedStorageObject{}, err
	}
	maxFile := storageMegabytes(policy.Resource.ResourceUploadMB)
	if maxFile > 0 && size >= maxFile {
		return UploadedStorageObject{}, StorageCapacityError(kernel.ReasonUploadFileTooLarge, fmt.Sprintf("单个上传文件必须小于 %dMB", policy.Resource.ResourceUploadMB))
	}
	reservation, err := svc.reserveFileUpload(actor.ID, size, false, storagedto.UploadReservationWhole, "", UploadReservationTempTTL, 0)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	defer func() { _ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(reservation.ID) }()
	ctx = WithUploadReservationID(ctx, reservation.ID)
	dir := config.DataPath("upload-tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return UploadedStorageObject{}, err
	}
	temp, err := os.CreateTemp(dir, "direct-*.part")
	if err != nil {
		return UploadedStorageObject{}, err
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	written, copyErr := io.Copy(temp, io.LimitReader(src, size+1))
	if copyErr != nil {
		_ = temp.Close()
		return UploadedStorageObject{}, copyErr
	}
	if written != size {
		_ = temp.Close()
		return UploadedStorageObject{}, errors.New("上传文件大小不匹配")
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return UploadedStorageObject{}, err
	}
	if err := temp.Close(); err != nil {
		return UploadedStorageObject{}, err
	}
	return svc.uploadStorageObjectFromFile(ctx, filename, contentType, tempPath, size, meta)
}

// UploadStorageObject 上传对象到系统存储（整包入口）。
func (svc Service) UploadStorageObject(ctx context.Context, filename, contentType string, data []byte, meta ...UploadMediaMeta) (UploadedStorageObject, error) {
	return svc.UploadStorageObjectWithProvider(ctx, filename, contentType, data, meta...)
}

// UploadStorageObjectWithProvider 登录用户上传字节到 Resource。
func (svc Service) UploadStorageObjectWithProvider(ctx context.Context, filename, contentType string, data []byte, meta ...UploadMediaMeta) (UploadedStorageObject, error) {
	if _, err := svc.loadStorageSettings(); err != nil {
		return UploadedStorageObject{}, err
	}
	if !svc.canUseGlobalStorage(ctx) {
		return UploadedStorageObject{}, errors.New("服务端对象存储未启用")
	}
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	idempotencyKey := strings.TrimSpace(HeaderIdempotencyKey(ctx))
	media := UploadMediaMeta{}
	if len(meta) > 0 {
		media = meta[0]
	}
	stored, err := svc.UploadUserResourceContext(ctx, actor.ID, filename, contentType, data, idempotencyKey, media.Width, media.Height, media.DurationMs)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	return stored.toUploadedObject(), nil
}

func (svc Service) uploadStorageObjectFromFile(ctx context.Context, filename, contentType, filePath string, size int64, meta UploadMediaMeta) (UploadedStorageObject, error) {
	if _, err := svc.loadStorageSettings(); err != nil {
		return UploadedStorageObject{}, err
	}
	if !svc.canUseGlobalStorage(ctx) {
		return UploadedStorageObject{}, errors.New("服务端对象存储未启用")
	}
	actor, err := svc.actorFromContext(ctx)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	idempotencyKey := strings.TrimSpace(HeaderIdempotencyKey(ctx))
	reservationID := UploadReservationIDFromContext(ctx)
	createdReservationID := ""
	if reservationID == "" {
		reserved, reserveErr := svc.reserveFileUpload(actor.ID, size, false, storagedto.UploadReservationWhole, "", UploadReservationTempTTL, 0)
		if reserveErr != nil {
			return UploadedStorageObject{}, reserveErr
		}
		reservationID = reserved.ID
		createdReservationID = reserved.ID
	}
	releaseUnused := func() {
		if createdReservationID != "" {
			// 仅删除仍未消费的预留；落库同事务已结算的预留不会受影响。
			_ = storagerepository.NewStore(svc.store).ReleaseUploadReservation(createdReservationID)
		}
	}
	defer releaseUnused()
	ctx = WithUploadReservationID(ctx, reservationID)
	stored, err := svc.uploadUserResourceFromFile(ctx, actor.ID, filename, contentType, filePath, size, idempotencyKey, meta.Width, meta.Height, meta.DurationMs)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	return stored.toUploadedObject(), nil
}

func (stored StoredResource) toUploadedObject() UploadedStorageObject {
	return UploadedStorageObject{
		ID: stored.ID, URL: stored.URL, StorageKey: stored.StorageKey,
		Bytes: stored.Bytes, MimeType: stored.MimeType,
		Width: stored.Width, Height: stored.Height, DurationMs: stored.DurationMs,
	}
}
