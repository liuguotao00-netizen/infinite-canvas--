package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	uploadChunkSizeBytes    = int64(8) << 20 // 8MiB
	uploadReservationTTL    = 90 * time.Minute
	uploadMaxActiveSessions = 32
)

type CreateUploadSessionRequest struct {
	Size        int64  `json:"size"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	DurationMs  int64  `json:"durationMs"`
}

type CreateUploadSessionResult struct {
	UploadID   string `json:"uploadId"`
	ChunkSize  int64  `json:"chunkSize"`
	ChunkCount int    `json:"chunkCount"`
	ExpiresAt  string `json:"expiresAt"`
}

func CreateUploadSession(ctx context.Context, req CreateUploadSessionRequest) (*CreateUploadSessionResult, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	if req.Size <= 0 {
		return nil, storageCapacityError{message: "上传大小无效", code: "upload_file_too_large"}
	}
	if err := RequireStorageWritable(user.ID); err != nil {
		return nil, err
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	policy := normalizeRuntimePolicy(normalizeSettings(settings).Private.Runtime)
	maxFile := megabytes(policy.Resource.ResourceUploadMB)
	if maxFile > 0 && req.Size >= maxFile {
		return nil, storageCapacityError{message: fmt.Sprintf("单个上传文件必须小于 %dMB", policy.Resource.ResourceUploadMB), code: "upload_file_too_large"}
	}
	active, err := repository.CountActiveUploadReservations(user.ID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if active >= uploadMaxActiveSessions {
		return nil, storageCapacityError{message: "分片上传会话过多，请稍后再试", code: "upload_session_limit"}
	}
	if err := AdmitFileUpload(ctx, req.Size, false); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	uploadID := "upl-" + uuid.NewString()
	expires := now.Add(uploadReservationTTL)
	reservation := &model.UploadReservation{
		ID: uploadID, UserID: user.ID, Size: req.Size, Day: now.Format("2006-01-02"),
		Kind: model.UploadReservationChunk, ExpiresAt: expires.Format(time.RFC3339),
		CreatedAt: now.Format(time.RFC3339),
	}
	if err := repository.CreateUploadReservation(reservation); err != nil {
		return nil, err
	}
	dir := chunkUploadDir(uploadID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// meta.txt：filename / contentType / size / width / height / durationMs（对齐影策会话落规格）
	meta := fmt.Sprintf("%s\n%s\n%d\n%d\n%d\n%d\n",
		strings.TrimSpace(req.Filename), strings.TrimSpace(req.ContentType), req.Size,
		req.Width, req.Height, req.DurationMs,
	)
	_ = os.WriteFile(filepath.Join(dir, "meta.txt"), []byte(meta), 0o644)
	chunkCount := int((req.Size + uploadChunkSizeBytes - 1) / uploadChunkSizeBytes)
	return &CreateUploadSessionResult{
		UploadID: uploadID, ChunkSize: uploadChunkSizeBytes, ChunkCount: chunkCount,
		ExpiresAt: reservation.ExpiresAt,
	}, nil
}

func PutUploadChunk(ctx context.Context, uploadID string, index int, body io.Reader, contentLength int64) error {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return errors.New(MsgLoginRequired)
	}
	reservation, err := repository.GetUploadReservation(uploadID)
	if err != nil {
		return err
	}
	if reservation.UserID != user.ID {
		return errors.New("无权访问该上传会话")
	}
	if reservation.ConsumedAt != "" {
		return storageCapacityError{message: "上传会话已完成", code: "upload_reservation_expired"}
	}
	exp, _ := time.Parse(time.RFC3339, reservation.ExpiresAt)
	if !exp.IsZero() && !time.Now().UTC().Before(exp) {
		return storageCapacityError{message: "上传预留已过期", code: "upload_reservation_expired"}
	}
	if index < 0 {
		return errors.New("分片序号无效")
	}
	expectedCount := int((reservation.Size + uploadChunkSizeBytes - 1) / uploadChunkSizeBytes)
	if index >= expectedCount {
		return errors.New("分片序号超出范围")
	}
	maxChunk := uploadChunkSizeBytes
	if int64(index) == int64(expectedCount-1) {
		rem := reservation.Size - int64(index)*uploadChunkSizeBytes
		if rem > 0 {
			maxChunk = rem
		}
	}
	if contentLength > maxChunk {
		return storageCapacityError{message: "分片过大", code: "upload_file_too_large"}
	}
	dir := chunkUploadDir(uploadID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf("chunk-%06d.part", index))
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	written, err := io.Copy(f, io.LimitReader(body, maxChunk+1))
	_ = f.Close()
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if written > maxChunk {
		_ = os.Remove(tmp)
		return storageCapacityError{message: "分片过大", code: "upload_file_too_large"}
	}
	final := filepath.Join(dir, fmt.Sprintf("chunk-%06d.bin", index))
	_ = os.Remove(final)
	return os.Rename(tmp, final)
}

func CompleteUploadSession(ctx context.Context, uploadID string) (UploadedStorageObject, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return UploadedStorageObject{}, errors.New(MsgLoginRequired)
	}
	reservation, err := repository.GetUploadReservation(uploadID)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	if reservation.UserID != user.ID {
		return UploadedStorageObject{}, errors.New("无权访问该上传会话")
	}
	if reservation.ConsumedAt != "" {
		return UploadedStorageObject{}, storageCapacityError{message: "上传会话已完成", code: "upload_reservation_expired"}
	}
	exp, _ := time.Parse(time.RFC3339, reservation.ExpiresAt)
	if !exp.IsZero() && !time.Now().UTC().Before(exp) {
		return UploadedStorageObject{}, storageCapacityError{message: "上传预留已过期", code: "upload_reservation_expired"}
	}
	dir := chunkUploadDir(uploadID)
	expectedCount := int((reservation.Size + uploadChunkSizeBytes - 1) / uploadChunkSizeBytes)
	assembled := filepath.Join(dir, "assembled.bin")
	out, err := os.Create(assembled)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	var total int64
	for i := 0; i < expectedCount; i++ {
		part := filepath.Join(dir, fmt.Sprintf("chunk-%06d.bin", i))
		f, err := os.Open(part)
		if err != nil {
			_ = out.Close()
			return UploadedStorageObject{}, errors.New("分片不完整，请重新上传")
		}
		n, copyErr := io.Copy(out, f)
		_ = f.Close()
		if copyErr != nil {
			_ = out.Close()
			return UploadedStorageObject{}, copyErr
		}
		total += n
	}
	_ = out.Close()
	if total != reservation.Size {
		return UploadedStorageObject{}, errors.New("分片合并大小不匹配")
	}
	data, err := os.ReadFile(assembled)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	filename, contentType := "upload.bin", "application/octet-stream"
	media := UploadMediaMeta{}
	if meta, err := os.ReadFile(filepath.Join(dir, "meta.txt")); err == nil {
		lines := strings.Split(string(meta), "\n")
		if len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
			filename = strings.TrimSpace(lines[0])
		}
		if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
			contentType = strings.TrimSpace(lines[1])
		}
		if len(lines) > 3 {
			fmt.Sscanf(strings.TrimSpace(lines[3]), "%d", &media.Width)
		}
		if len(lines) > 4 {
			fmt.Sscanf(strings.TrimSpace(lines[4]), "%d", &media.Height)
		}
		if len(lines) > 5 {
			fmt.Sscanf(strings.TrimSpace(lines[5]), "%d", &media.DurationMs)
		}
	}
	// 分片创建时已预留配额，合并时跳过二次 admit；幂等键仍从 ctx 读取。
	result, err := UploadStorageObjectWithProvider(WithAdmitSkipped(ctx), filename, contentType, data, media)
	if err != nil {
		return UploadedStorageObject{}, err
	}
	_ = repository.ConsumeUploadReservation(uploadID, time.Now().UTC())
	_ = os.RemoveAll(dir)
	return result, nil
}

func chunkUploadDir(uploadID string) string {
	return filepath.Join("data", "upload-chunks", path.Base(uploadID))
}

func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
