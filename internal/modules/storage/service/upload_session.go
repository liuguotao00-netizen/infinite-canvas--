package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	kernel "mfncanvas/internal/platform/kernel"

	"mfncanvas/internal/platform/config"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type uploadSessionMeta struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	DurationMs  int64  `json:"durationMs"`
}

const (
	UploadChunkSizeBytes    = int64(8) << 20 // 8MiB
	UploadReservationTTL    = 90 * time.Minute
	UploadMaxActiveSessions = 32
	// 合并锁超过该时长视为进程异常残留，可被后续完成请求回收；正常合并远小于该时长。
	uploadCompleteLockStale = 30 * time.Minute
	// 并发 complete 等待持锁者的最长时间。
	uploadCompleteLockWait = 5 * time.Second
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

func ValidUploadID(uploadID string) bool {
	uploadID = strings.TrimSpace(uploadID)
	return uploadID != "" && uploadID != "." && uploadID != ".." &&
		uploadID == path.Base(uploadID) && !strings.ContainsAny(uploadID, `/\`)
}

func ValidateUploadReservation(reservation *storagemodel.UploadReservation, userID string) error {
	if reservation == nil {
		return errors.New("上传会话不存在")
	}
	if reservation.UserID != userID {
		return errors.New("无权访问该上传会话")
	}
	if reservation.ConsumedAt != "" || reservation.Status == storagedto.UploadReservationStatusConsumed {
		return StorageCapacityError(kernel.ReasonUploadReservationExpired, "上传会话已完成")
	}
	if reservation.Status == storagedto.UploadReservationStatusReleased {
		return StorageCapacityError(kernel.ReasonUploadReservationExpired, "上传预留已释放")
	}
	exp, _ := time.Parse(time.RFC3339, reservation.ExpiresAt)
	if !exp.IsZero() && !time.Now().UTC().Before(exp) {
		return StorageCapacityError(kernel.ReasonUploadReservationExpired, "上传预留已过期")
	}
	return nil
}

type uploadReservationContextKey struct{}

// WithUploadReservationID 将已占用的上传预留 ID 传入资源持久化路径，在落库同事务消费预留。
func WithUploadReservationID(ctx context.Context, reservationID string) context.Context {
	return context.WithValue(ctx, uploadReservationContextKey{}, strings.TrimSpace(reservationID))
}

// UploadReservationIDFromContext 读取上传预留 ID（无则空串）。
func UploadReservationIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(uploadReservationContextKey{}).(string)
	return strings.TrimSpace(value)
}

func UploadChunkExpectedSize(totalSize int64, index, count int) int64 {
	if index < 0 || index >= count {
		return 0
	}
	if index == count-1 {
		return totalSize - int64(index)*UploadChunkSizeBytes
	}
	return UploadChunkSizeBytes
}

// acquireUploadCompleteLock 使用 O_EXCL 锁文件保证同一 uploadID 并发 complete 只有一个成功；
// 失败路径由 defer 删除锁，保证可重试；超时残留锁会被回收。
func AcquireUploadCompleteLock(dir string) (func(), error) {
	lockPath := filepath.Join(dir, ".complete.lock")
	deadline := time.Now().Add(uploadCompleteLockWait)
	for {
		if info, err := os.Stat(lockPath); err == nil && time.Since(info.ModTime()) > uploadCompleteLockStale {
			_ = os.Remove(lockPath)
		}
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(file, "%d\n%d\n", os.Getpid(), time.Now().UTC().Unix())
			_ = file.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		// 并发 complete 短暂等待持锁者完成，随后通过已消费预留读取同一资源（幂等返回）。
		if time.Now().After(deadline) {
			return nil, errors.New("上传会话正在合并，请稍后再试")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func VerifyUploadSessionChunks(dir string, reservation *storagemodel.UploadReservation) (int, error) {
	expectedCount := int((reservation.Size + UploadChunkSizeBytes - 1) / UploadChunkSizeBytes)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, errors.New("分片不完整，请重新上传")
	}
	found := 0
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), "chunk-") && strings.HasSuffix(entry.Name(), ".bin") {
			found++
		}
	}
	if found != expectedCount {
		return 0, errors.New("分片数量不匹配，请重新上传")
	}
	var total int64
	for index := 0; index < expectedCount; index++ {
		part := filepath.Join(dir, fmt.Sprintf("chunk-%06d.bin", index))
		info, err := os.Stat(part)
		if err != nil || info.IsDir() {
			return 0, errors.New("分片不完整，请重新上传")
		}
		expected := UploadChunkExpectedSize(reservation.Size, index, expectedCount)
		if info.Size() != expected {
			return 0, errors.New("分片大小不匹配，请重新上传")
		}
		total += info.Size()
	}
	if total != reservation.Size {
		return 0, errors.New("分片合并大小不匹配")
	}
	return expectedCount, nil
}

func AssembleUploadChunks(dir string, count int) (string, error) {
	assembled := filepath.Join(dir, "assembled.bin")
	tmp, err := os.CreateTemp(dir, "assembled-*.part")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	published := false
	defer func() {
		_ = tmp.Close()
		if !published {
			_ = os.Remove(tmpName)
		}
	}()
	var total int64
	for index := 0; index < count; index++ {
		part := filepath.Join(dir, fmt.Sprintf("chunk-%06d.bin", index))
		source, err := os.Open(part)
		if err != nil {
			return "", errors.New("分片不完整，请重新上传")
		}
		n, copyErr := io.Copy(tmp, source)
		_ = source.Close()
		if copyErr != nil {
			return "", copyErr
		}
		total += n
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, assembled); err != nil {
		return "", err
	}
	published = true
	return assembled, nil
}

func ReadUploadSessionMeta(dir string) (string, string, UploadMediaMeta) {
	filename, contentType := "upload.bin", "application/octet-stream"
	media := UploadMediaMeta{}
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return filename, contentType, media
	}
	var meta uploadSessionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return filename, contentType, media
	}
	if value := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(meta.Filename)); value != "" {
		filename = value
	}
	if value := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(meta.ContentType)); value != "" {
		contentType = value
	}
	if len(filename) > 255 {
		filename = filename[:255]
	}
	if len(contentType) > 128 {
		contentType = contentType[:128]
	}
	media.Width = meta.Width
	media.Height = meta.Height
	media.DurationMs = meta.DurationMs
	return filename, contentType, media
}

// SanitizeUploadMetaField 清理上传元数据中的换行并限制长度。
func SanitizeUploadMetaField(value string, max int) string {
	value = strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(value))
	runes := []rune(value)
	if len(runes) > max {
		value = string(runes[:max])
	}
	return value
}

func ChunkUploadDir(uploadID string) string {
	// 统一从 DATA_DIR 派生分片目录，禁止写死相对 data/upload-chunks。
	return config.DataPath("upload-chunks", path.Base(uploadID))
}
