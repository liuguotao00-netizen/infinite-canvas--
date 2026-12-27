package storage

import (
	"context"
	"io"
	"time"
)

// SignedURLOptions 是源站直链签名的统一参数。
type SignedURLOptions struct {
	SignedAt           time.Time
	ExpiresAt          time.Time
	ContentDisposition string
	CacheControl       string
}

// MultipartPart 表示已上传到对象存储的单个分片序号与 ETag，用于 CompleteMultipartUpload 合并。
type MultipartPart struct {
	PartNumber int    `json:"partNumber"`
	ETag       string `json:"etag"`
}

// Driver 是对象存储多实现的统一读写契约。
// 每个厂商只实现对象读写、元信息探测、删除、容量统计、源站签名与无状态分片上传；上层不感知具体 SDK。
type Driver interface {
	Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error)
	Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error)
	Head(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error)
	Delete(ctx context.Context, objectKey string) error
	Measure(ctx context.Context) (int64, error)
	SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error)
	CreateMultipartUpload(ctx context.Context, objectKey, mimeType string) (string, error)
	UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error)
	CompleteMultipartUpload(ctx context.Context, objectKey, uploadID string, parts []MultipartPart) (string, error)
	AbortMultipartUpload(ctx context.Context, objectKey, uploadID string) error
}

// driverFor 是厂商实现选择入口；不做 provider 名称回退，未知值在 NormalizeSettings 已归一为 S3。
// 七牛云 Kodo 全链路统一走 AWS SDK v2 S3 兼容驱动。
func driverFor(setting Settings) (Driver, error) {
	switch setting.Provider {
	case ProviderTencent:
		return cosDriver{setting: setting}, nil
	case ProviderAliyun:
		return ossDriver{setting: setting}, nil
	case ProviderVolcengine:
		return tosDriver{setting: setting}, nil
	case ProviderQiniu:
		return s3Driver{setting: setting}, nil
	default:
		return s3Driver{setting: setting}, nil
	}
}

type s3Driver struct{ setting Settings }

func (d s3Driver) Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error) {
	return putS3Object(ctx, d.setting, objectKey, mimeType, size, body)
}
func (d s3Driver) Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return getS3ObjectRange(ctx, d.setting, objectKey, rangeHeader)
}
func (d s3Driver) Head(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return headS3Object(ctx, d.setting, objectKey, rangeHeader)
}
func (d s3Driver) Delete(ctx context.Context, objectKey string) error {
	return deleteS3Object(ctx, d.setting, objectKey)
}
func (d s3Driver) Measure(ctx context.Context) (int64, error) {
	return measureS3Bucket(ctx, d.setting)
}
func (d s3Driver) SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error) {
	return signedS3ObjectURL(ctx, d.setting, objectKey, options.signing())
}

type ossDriver struct{ setting Settings }

func (d ossDriver) Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error) {
	return putAliyunOSSObject(ctx, d.setting, objectKey, mimeType, size, body)
}
func (d ossDriver) Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return getAliyunOSSObjectRange(ctx, d.setting, objectKey, rangeHeader)
}
func (d ossDriver) Head(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return headAliyunOSSObject(ctx, d.setting, objectKey, rangeHeader)
}
func (d ossDriver) Delete(ctx context.Context, objectKey string) error {
	return deleteAliyunOSSObject(ctx, d.setting, objectKey)
}
func (d ossDriver) Measure(ctx context.Context) (int64, error) {
	return measureAliyunBucket(ctx, d.setting)
}
func (d ossDriver) SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error) {
	return signedAliyunOSSObjectURL(ctx, d.setting, objectKey, options.signing())
}

type cosDriver struct{ setting Settings }

func (d cosDriver) Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error) {
	return putCOSObject(ctx, d.setting, objectKey, mimeType, size, body)
}
func (d cosDriver) Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return getCOSObjectRange(ctx, d.setting, objectKey, rangeHeader)
}
func (d cosDriver) Head(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return headCOSObject(ctx, d.setting, objectKey, rangeHeader)
}
func (d cosDriver) Delete(ctx context.Context, objectKey string) error {
	return deleteTencentCOSObject(ctx, d.setting, objectKey)
}
func (d cosDriver) Measure(ctx context.Context) (int64, error) {
	return measureCOSBucket(ctx, d.setting)
}
func (d cosDriver) SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error) {
	return signedCOSObjectURL(ctx, d.setting, objectKey, options.signing())
}

func (o SignedURLOptions) signing() objectURLSigning {
	return objectURLSigning{
		SignedAt:           o.SignedAt,
		ExpiresAt:          o.ExpiresAt,
		ContentDisposition: o.ContentDisposition,
		CacheControl:       o.CacheControl,
	}
}
