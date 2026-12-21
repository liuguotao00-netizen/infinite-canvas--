package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"

	"mfncanvas/internal/platform/kernel"
)

type ObjectStream struct {
	Body          io.ReadCloser
	StatusCode    int
	ETag          string
	ContentLength int64
	ContentRange  string
	AcceptRanges  string
	MimeType      string
}

// PutObjectContext 允许调用方传入请求/worker ctx 并继承取消与超时。
func PutObjectContext(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	return putObjectContext(ctx, setting, objectKey, mimeType, size, body)
}

func putObjectContext(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return "", err
	}
	return driver.Put(ctx, objectKey, mimeType, size, body)
}

// GetObjectRangeContext 允许调用方传入请求 ctx。
func GetObjectRangeContext(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	return getObjectRangeContext(ctx, setting, objectKey, rangeHeader)
}

func getObjectRangeContext(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return nil, err
	}
	return driver.Get(ctx, objectKey, rangeHeader)
}

// DeleteObjectContext 沿请求/worker ctx 删除对象。
func DeleteObjectContext(ctx context.Context, setting Settings, objectKey string) error {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return err
	}
	return driver.Delete(ctx, objectKey)
}

// MeasureBucketContext 沿请求/worker ctx 统计 Bucket 容量。
func MeasureBucketContext(ctx context.Context, setting Settings) (int64, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return 0, err
	}
	return driver.Measure(ctx)
}

func SignedOriginObjectURL(setting Settings, objectKey string, expiresAt time.Time) (string, error) {
	return signedOriginObjectURL(setting, objectKey, objectURLSigning{ExpiresAt: expiresAt})
}

// SignedOriginObjectDisplayURL 签发浏览器展示用的源站直连地址，签名时间按固定时间窗对齐以复用浏览器缓存。
func SignedOriginObjectDisplayURL(setting Settings, objectKey string, signedAt time.Time, expiresAt time.Time) (string, error) {
	signing := objectURLSigning{SignedAt: signedAt, ExpiresAt: expiresAt}
	if seconds := int64(expiresAt.Sub(signingTime(signedAt)) / time.Second); seconds > 0 {
		signing.CacheControl = "private, max-age=" + strconv.FormatInt(seconds, 10) + ", immutable"
	}
	return signedOriginObjectURL(setting, objectKey, signing)
}

func SignedOriginObjectDownloadURL(setting Settings, objectKey string, expiresAt time.Time, fileName string) (string, error) {
	return signedOriginObjectURL(setting, objectKey, objectURLSigning{
		ExpiresAt:          expiresAt,
		ContentDisposition: objectDownloadContentDisposition(fileName, objectKey),
	})
}

type objectURLSigning struct {
	SignedAt           time.Time
	ExpiresAt          time.Time
	ContentDisposition string
	CacheControl       string
}

func signingTime(signedAt time.Time) time.Time {
	if signedAt.IsZero() {
		return time.Now().UTC()
	}
	return signedAt.UTC()
}

func signedOriginObjectURL(setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return "", err
	}
	ctx, cancel := kernel.BoundedContext(30 * time.Second)
	defer cancel()
	return driver.SignURL(ctx, objectKey, SignedURLOptions{
		SignedAt:           signing.SignedAt,
		ExpiresAt:          signing.ExpiresAt,
		ContentDisposition: signing.ContentDisposition,
		CacheControl:       signing.CacheControl,
	})
}

func objectDownloadContentDisposition(fileName string, objectKey string) string {
	name := strings.TrimSpace(fileName)
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.Map(func(char rune) rune {
		if char < 0x20 || char == 0x7f {
			return -1
		}
		return char
	}, name)
	if name == "" || name == "." {
		name = path.Base(strings.TrimSpace(objectKey))
	}
	if name == "" || name == "." || name == "/" {
		name = "download"
	}
	value := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	if value == "" {
		return `attachment; filename="download"`
	}
	return value
}

// ---- 阿里云 OSS（官方 aliyun-oss-go-sdk） ----

func newAliyunOSSBucket(setting Settings) (*oss.Bucket, error) {
	setting = NormalizeSettings(setting)
	if strings.TrimSpace(setting.AccessKeyID) == "" || strings.TrimSpace(setting.AccessKeySecret) == "" {
		return nil, errors.New("OSS 访问密钥不可用")
	}
	if strings.TrimSpace(setting.Endpoint) == "" {
		return nil, errors.New("OSS Endpoint 不能为空")
	}
	if strings.TrimSpace(setting.Bucket) == "" {
		return nil, errors.New("OSS Bucket 不能为空")
	}
	if setting.Runtime.Pool == nil {
		return nil, errors.New("OSS 出站连接池未配置")
	}
	httpClient := setting.Runtime.Pool.OutboundHTTPClient(setting.Runtime.TransferTimeout)
	if httpClient == nil {
		return nil, errors.New("OSS 出站客户端不可用")
	}
	options := []oss.ClientOption{oss.ForcePathStyle(setting.PathStyle), oss.HTTPClient(httpClient)}
	client, err := oss.New(setting.Endpoint, setting.AccessKeyID, setting.AccessKeySecret, options...)
	if err != nil {
		return nil, fmt.Errorf("创建阿里云 OSS 客户端失败：%w", err)
	}
	bucket, err := client.Bucket(setting.Bucket)
	if err != nil {
		return nil, fmt.Errorf("打开阿里云 OSS Bucket 失败：%w", err)
	}
	return bucket, nil
}

func aliyunOSSServiceStatus(err error) (int, string) {
	var serviceErr oss.ServiceError
	if errors.As(err, &serviceErr) {
		return serviceErr.StatusCode, strings.TrimSpace(serviceErr.Code)
	}
	var pointerErr *oss.ServiceError
	if errors.As(err, &pointerErr) && pointerErr != nil {
		return pointerErr.StatusCode, strings.TrimSpace(pointerErr.Code)
	}
	return 0, ""
}

func putAliyunOSSObject(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	bucket, err := newAliyunOSSBucket(setting)
	if err != nil {
		return "", err
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", errors.New("OSS 对象路径为空")
	}
	options := []oss.Option{oss.ContentType(mimeType), oss.WithContext(ctx)}
	if size > 0 {
		options = append(options, oss.ContentLength(size))
	}
	response, err := bucket.DoPutObject(&oss.PutObjectRequest{ObjectKey: key, Reader: body}, options)
	if err != nil {
		return "", fmt.Errorf("阿里云 OSS 写入失败：%w", err)
	}
	if response == nil {
		return "", errors.New("阿里云 OSS 写入失败：空响应")
	}
	return strings.Trim(response.Headers.Get("ETag"), `"`), nil
}

func getAliyunOSSObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	bucket, err := newAliyunOSSBucket(setting)
	if err != nil {
		return nil, err
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return nil, errors.New("OSS 对象路径为空")
	}
	options := []oss.Option{oss.WithContext(ctx)}
	if rangeHeader = strings.TrimSpace(rangeHeader); rangeHeader != "" {
		options = append(options, oss.NormalizedRange(strings.TrimPrefix(strings.ToLower(rangeHeader), "bytes=")))
	}
	result, err := bucket.DoGetObject(&oss.GetObjectRequest{ObjectKey: key}, options)
	if err != nil {
		status, code := aliyunOSSServiceStatus(err)
		if status == http.StatusRequestedRangeNotSatisfiable {
			return &ObjectStream{Body: http.NoBody, StatusCode: http.StatusRequestedRangeNotSatisfiable}, nil
		}
		return nil, fmt.Errorf("OSS 读取失败：%w（%d %s）", err, status, code)
	}
	response := result.Response
	headers := response.Headers
	contentLength, _ := strconv.ParseInt(strings.TrimSpace(headers.Get("Content-Length")), 10, 64)
	return &ObjectStream{
		Body:          response.Body,
		ETag:          strings.Trim(headers.Get("ETag"), `"`),
		StatusCode:    response.StatusCode,
		ContentLength: contentLength,
		ContentRange:  headers.Get("Content-Range"),
		AcceptRanges:  kernel.FirstNonEmpty(headers.Get("Accept-Ranges"), "bytes"),
		MimeType:      headers.Get("Content-Type"),
	}, nil
}

func signedAliyunOSSObjectURL(ctx context.Context, setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	now := time.Now().UTC()
	if !signing.ExpiresAt.After(now) {
		return "", errors.New("OSS 签名有效期必须晚于当前时间")
	}
	bucket, err := newAliyunOSSBucket(setting)
	if err != nil {
		return "", err
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", errors.New("OSS 对象路径为空")
	}
	ttl := int64(signing.ExpiresAt.Sub(now).Seconds())
	if ttl <= 0 {
		ttl = 1
	}
	options := []oss.Option{oss.WithContext(ctx)}
	if signing.CacheControl != "" {
		options = append(options, oss.ResponseCacheControl(signing.CacheControl))
	}
	if signing.ContentDisposition != "" {
		options = append(options, oss.ResponseContentDisposition(signing.ContentDisposition))
	}
	signed, err := bucket.SignURL(key, oss.HTTPGet, ttl, options...)
	if err != nil {
		return "", fmt.Errorf("OSS 下载地址签名失败：%w", err)
	}
	// 官方 SDK 在 V1 签名 URL 中会把对象路径的 "/" 编码为 "%2F"；浏览器访问与现有契约要求保留路径分隔符，
	// 仅还原 path 部分的编码，查询参数（含 Signature）保持官方 SDK 生成结果不变。
	if idx := strings.Index(signed, "?"); idx >= 0 {
		signed = strings.ReplaceAll(signed[:idx], "%2F", "/") + signed[idx:]
	} else {
		signed = strings.ReplaceAll(signed, "%2F", "/")
	}
	return signed, nil
}

func deleteAliyunOSSObject(ctx context.Context, setting Settings, objectKey string) error {
	bucket, err := newAliyunOSSBucket(setting)
	if err != nil {
		return err
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return errors.New("OSS 对象路径为空")
	}
	if err := bucket.DeleteObject(key, oss.WithContext(ctx)); err != nil {
		if status, _ := aliyunOSSServiceStatus(err); status == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("删除阿里云 OSS 对象失败：%w", err)
	}
	return nil
}

func measureAliyunBucket(ctx context.Context, setting Settings) (int64, error) {
	bucket, err := newAliyunOSSBucket(setting)
	if err != nil {
		return 0, err
	}
	var token string
	var total int64
	for {
		options := []oss.Option{oss.WithContext(ctx), oss.MaxKeys(1000)}
		if token != "" {
			options = append(options, oss.ContinuationToken(token))
		}
		result, err := bucket.ListObjectsV2(options...)
		if err != nil {
			return 0, fmt.Errorf("阿里云 OSS 容量统计失败：%w", err)
		}
		for _, item := range result.Objects {
			total += item.Size
		}
		if !result.IsTruncated || strings.TrimSpace(result.NextContinuationToken) == "" {
			return total, nil
		}
		token = result.NextContinuationToken
	}
}
