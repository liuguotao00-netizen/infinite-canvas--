package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/secret"
	"mfncanvas/internal/platform/storage"
)

const (
	// ephemeralProviderMediaPrefix 是按需临时衍生媒体对象的统一逻辑目录前缀（不落 resources 表、不占用户配额）。
	ephemeralProviderMediaPrefix = "ephemeral/provider-media"
	// defaultEphemeralProviderMediaTTL 是供应商拉取临时衍生媒体链接的默认有效期。
	defaultEphemeralProviderMediaTTL = 30 * time.Minute
	// ephemeralProviderMediaRetention 是临时衍生媒体对象在存储层保留的最小安全窗口，超过后由 GC 回收。
	ephemeralProviderMediaRetention = 24 * time.Hour
	// ephemeralMediaSignScope 是临时衍生媒体公开代理链接的独立 HMAC 派生域，与普通资源签名域隔离。
	ephemeralMediaSignScope = "public-ephemeral-media-sign"
)

var (
	ephemeralMediaSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	ephemeralMediaDatePattern   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	ephemeralMediaFilePattern   = regexp.MustCompile(`^[a-f0-9]{64}\.(jpg|png|webp)$`)
)

// ephemeralMediaMimeInfo 将允许的衍生媒体 MIME 映射为规范扩展名与规范 Content-Type。
func ephemeralMediaMimeInfo(mimeType string) (ext string, canonicalMime string, err error) {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch mime {
	case "image/jpeg", "image/jpg":
		return ".jpg", "image/jpeg", nil
	case "image/png":
		return ".png", "image/png", nil
	case "image/webp":
		return ".webp", "image/webp", nil
	default:
		return "", "", kernel.BadRequest("临时衍生媒体仅支持 jpg/png/webp 图片类型")
	}
}

func ephemeralMediaMimeFromFileName(fileName string) string {
	switch strings.ToLower(filepath.Ext(fileName)) {
	case ".jpg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func validateEphemeralMediaPathSegments(dateStr, fileName string) (string, string, error) {
	dateStr = strings.TrimSpace(dateStr)
	fileName = strings.TrimSpace(fileName)
	if !ephemeralMediaDatePattern.MatchString(dateStr) {
		return "", "", kernel.Forbidden("临时媒体访问链接无效")
	}
	if _, err := time.Parse("2006-01-02", dateStr); err != nil {
		return "", "", kernel.Forbidden("临时媒体访问链接无效")
	}
	if !ephemeralMediaFilePattern.MatchString(fileName) {
		return "", "", kernel.Forbidden("临时媒体访问链接无效")
	}
	return dateStr, fileName, nil
}

// SignPublicEphemeralMedia 签发按需临时衍生媒体代理访问的 HMAC 签名（覆盖 date\nfileName\nexpires）。
func SignPublicEphemeralMedia(dateStr, fileName, expires string) string {
	key, err := secret.SignKey(ephemeralMediaSignScope)
	if err != nil || len(key) == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(dateStr + "\n" + fileName + "\n" + expires))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyPublicEphemeralMediaSignature 以常量时间校验临时衍生媒体公开代理链接的签名与有效期。
func VerifyPublicEphemeralMediaSignature(dateStr, fileName, expiresRaw, signature string) error {
	dateStr, fileName, err := validateEphemeralMediaPathSegments(dateStr, fileName)
	if err != nil {
		return err
	}
	signature = strings.TrimSpace(signature)
	expiresRaw = strings.TrimSpace(expiresRaw)
	if signature == "" || expiresRaw == "" {
		return kernel.Forbidden("临时媒体访问链接无效")
	}
	for _, ch := range expiresRaw {
		if ch < '0' || ch > '9' {
			return kernel.Forbidden("临时媒体访问链接无效")
		}
	}
	expiresAt, err := strconv.ParseInt(expiresRaw, 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt {
		return kernel.Forbidden("临时媒体访问链接已过期")
	}
	expected := SignPublicEphemeralMedia(dateStr, fileName, expiresRaw)
	if expected == "" || !hmac.Equal([]byte(expected), []byte(signature)) {
		return kernel.Forbidden("临时媒体访问链接无效")
	}
	return nil
}

func ephemeralDeletionJobID(dateStr, contentSHA256, ext string) string {
	compactDate := strings.ReplaceAll(dateStr, "-", "")
	cleanExt := strings.TrimPrefix(strings.ToLower(ext), ".")
	return "ephem_" + compactDate + "_" + contentSHA256[:32] + "_" + cleanExt
}

// PublishEphemeralProviderMedia 幂等发布平台级按需衍生媒体并返回可供上游供应商拉取的临时访问 URL：
//   - 仅写入对象存储（逻辑键 ephemeral/provider-media/<yyyy-mm-dd>/<sha256>.<ext>），不写 resources 表、不占用户配额；
//   - 云存储且未开启私网代理（!allowPrivateProxy）时直接签发 Presigned GET URL；
//   - 本地存储或开启私网代理时签发带独立域 HMAC 签名的受控绝对代理 URL；
//   - 写入后顺带幂等登记 24 小时延迟物理删除任务，保证云/本地临时对象均可闭环回收。
func (svc Service) PublishEphemeralProviderMedia(
	ctx context.Context,
	contentSHA256 string,
	mimeType string,
	data []byte,
	ttl time.Duration,
) (string, error) {
	sha := strings.TrimSpace(contentSHA256)
	if !ephemeralMediaSHA256Pattern.MatchString(sha) {
		return "", kernel.BadRequest("临时衍生媒体内容摘要无效，必须为 64 位小写 SHA-256")
	}
	if len(data) == 0 {
		return "", kernel.BadRequest("临时衍生媒体内容不能为空")
	}
	ext, canonicalMime, err := ephemeralMediaMimeInfo(mimeType)
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = defaultEphemeralProviderMediaTTL
	}

	now := time.Now().UTC()
	dateStr := now.Format("2006-01-02")
	fileName := sha + ext
	logicalKey := ephemeralProviderMediaPrefix + "/" + dateStr + "/" + fileName

	cleanKey, err := svc.PutSystemObject(ctx, logicalKey, canonicalMime, data)
	if err != nil {
		return "", err
	}

	var storageSetting storagedto.PrivateStorageSetting
	if svc.store != nil {
		loaded, loadErr := svc.loadStorageSettings()
		if loadErr != nil {
			return "", loadErr
		}
		storageSetting = NormalizePrivateStorageSetting(loaded)
	} else {
		storageSetting = NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{})
	}

	isCloud := HasAdminStorageProvider(storageSetting)
	var provider storagedto.StorageProvider
	if isCloud {
		selected, selectErr := selectCloudStorageProvider(storageSetting)
		if selectErr != nil {
			return "", selectErr
		}
		provider = selected
	} else {
		provider = localDiskProvider()
	}
	storedKey := resolveSystemObjectStoredKey(provider, isCloud, cleanKey)

	// 安排 24 小时后的幂等延迟物理删除任务（二次复用同哈希时顺延保留期并同步最新存储桶快照），
	// 确保云/本地临时衍生媒体既按期回收又不会因复用而被提前误删。
	if svc.store != nil {
		svc.scheduleEphemeralMediaDeletionJob(provider, isCloud, dateStr, sha, ext, storedKey, now)
	}

	expiresAt := now.Add(ttl)
	if isCloud && !allowPrivateProxyEnabled(storageSetting) {
		settings, setErr := svc.settingsForProvider(provider, false)
		if setErr != nil {
			return "", setErr
		}
		return storage.SignedOriginObjectURL(settings, storedKey, expiresAt)
	}
	return svc.signedEphemeralMediaURL(dateStr, fileName, expiresAt)
}

func (svc Service) scheduleEphemeralMediaDeletionJob(
	provider storagedto.StorageProvider,
	isCloud bool,
	dateStr, contentSHA256, ext, storedKey string,
	now time.Time,
) {
	if svc.store == nil {
		return
	}
	job := &storagemodel.ResourceDeletionJob{
		ID:            ephemeralDeletionJobID(dateStr, contentSHA256, ext),
		UserID:        "",
		ResourceID:    "",
		Provider:      "local",
		ObjectKey:     storedKey,
		Status:        storagedto.ResourceDeletionStatusPending,
		NextAttemptAt: now.Add(ephemeralProviderMediaRetention),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if isCloud {
		loc, err := svc.upsertPlatformStorageLocationTx(svc.store, provider)
		if err != nil {
			slog.Warn("登记临时衍生媒体云端存储位置快照失败", "object_key", storedKey, "err", err)
			return
		}
		job.Provider = storageLocationVendor(provider)
		job.Endpoint = provider.Endpoint
		job.Bucket = provider.Bucket
		if loc != nil {
			job.StorageSettingID = loc.ID
		}
	}
	if err := storagerepository.NewStore(svc.store).CreateResourceDeletionJobIdempotent(job); err != nil {
		slog.Warn("登记临时衍生媒体延迟清理任务失败", "object_key", storedKey, "err", err)
	}
}

func (svc Service) signedEphemeralMediaURL(dateStr, fileName string, expiresAt time.Time) (string, error) {
	expiry := strconv.FormatInt(expiresAt.UTC().Unix(), 10)
	signature := SignPublicEphemeralMedia(dateStr, fileName, expiry)
	if signature == "" {
		return "", kernel.NewAppError(503, "临时媒体访问地址签发失败")
	}
	u := &url.URL{Path: "/api/public/ephemeral-media/" + dateStr + "/" + fileName}
	q := u.Query()
	q.Set("expires", expiry)
	q.Set("signature", signature)
	u.RawQuery = q.Encode()

	base, err := svc.publicResourceBaseURL()
	if err != nil {
		return "", err
	}
	relative := u.String()
	if base.Path == "" || base.Path == "/" {
		return base.ResolveReference(u).String(), nil
	}
	return strings.TrimRight(base.String(), "/") + relative, nil
}

// OpenPublicEphemeralMedia 校验公开临时衍生媒体路径与 HMAC 签名后以流式句柄打开对象内容。
func (svc Service) OpenPublicEphemeralMedia(
	ctx context.Context,
	dateStr, fileName, expiresRaw, signature string,
) (SystemObjectStream, error) {
	if err := VerifyPublicEphemeralMediaSignature(dateStr, fileName, expiresRaw, signature); err != nil {
		return SystemObjectStream{}, err
	}
	cleanDate, cleanFile, err := validateEphemeralMediaPathSegments(dateStr, fileName)
	if err != nil {
		return SystemObjectStream{}, err
	}
	objectKey := ephemeralProviderMediaPrefix + "/" + cleanDate + "/" + cleanFile
	stream, err := svc.OpenSystemObjectStream(ctx, objectKey)
	if err != nil {
		return SystemObjectStream{}, err
	}
	if strings.TrimSpace(stream.MimeType) == "" {
		stream.MimeType = ephemeralMediaMimeFromFileName(cleanFile)
	}
	return stream, nil
}

// cleanupExpiredEphemeralProviderMediaLocal 清理本机对象存储目录中早于 24 小时的临时衍生媒体目录与文件。
// 早于 cutoff 整日的历史日期目录整体删除；处于昨日边界的目录仅精准移除修改时间早于 cutoff 的文件并在空目录时回收。
func cleanupExpiredEphemeralProviderMediaLocal(ctx context.Context, now time.Time) (int, error) {
	root, err := LocalObjectPath(ephemeralProviderMediaPrefix)
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	cutoff := now.UTC().Add(-ephemeralProviderMediaRetention)
	removed := 0
	for _, entry := range entries {
		if ctx != nil && ctx.Err() != nil {
			return removed, ctx.Err()
		}
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !ephemeralMediaDatePattern.MatchString(name) {
			continue
		}
		dirDate, parseErr := time.Parse("2006-01-02", name)
		if parseErr != nil {
			continue
		}
		dirPath := filepath.Join(root, name)
		// 整日均早于 24 小时阈值（如今日为 T，则 T-2 及更早目录全部文件均已超 24h），直接整目录清理。
		if dirDate.Add(24 * time.Hour).Before(cutoff) {
			if rmErr := os.RemoveAll(dirPath); rmErr != nil && !os.IsNotExist(rmErr) {
				slog.Warn("清理过期临时衍生媒体目录失败", "dir", dirPath, "err", rmErr)
				continue
			}
			removed++
			continue
		}
		// 处于 T-1 日期目录内的对象按文件 ModTime 精准判定是否满 24h，避免误删跨零点刚写入的对象。
		if dirDate.Before(cutoff) {
			files, readErr := os.ReadDir(dirPath)
			if readErr != nil {
				continue
			}
			remaining := 0
			for _, f := range files {
				if ctx != nil && ctx.Err() != nil {
					return removed, ctx.Err()
				}
				info, infoErr := f.Info()
				if infoErr != nil {
					remaining++
					continue
				}
				if info.ModTime().UTC().Before(cutoff) {
					if rmErr := os.Remove(filepath.Join(dirPath, f.Name())); rmErr == nil {
						removed++
						continue
					}
				}
				remaining++
			}
			if remaining == 0 {
				_ = os.Remove(dirPath)
			}
		}
	}
	return removed, nil
}
