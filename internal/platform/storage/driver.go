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

// Driver 是对象存储多实现的统一读写契约。
// 每个厂商只实现对象读写、删除、容量统计与源站签名；上层不感知具体 SDK。
type Driver interface {
	Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error)
	Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error)
	Delete(ctx context.Context, objectKey string) error
	Measure(ctx context.Context) (int64, error)
	SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error)
}

// driverFor 是厂商实现选择入口；不做 provider 名称回退，未知值在 NormalizeSettings 已归一为 S3。
func driverFor(setting Settings) (Driver, error) {
	switch setting.Provider {
	case ProviderTencent:
		return cosDriver{setting: setting}, nil
	case ProviderQiniu:
		return qiniuDriver{setting: setting}, nil
	case ProviderAliyun:
		return ossDriver{setting: setting}, nil
	case ProviderVolcengine:
		return tosDriver{setting: setting}, nil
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
func (d cosDriver) Delete(ctx context.Context, objectKey string) error {
	return deleteTencentCOSObject(ctx, d.setting, objectKey)
}
func (d cosDriver) Measure(ctx context.Context) (int64, error) {
	return measureCOSBucket(ctx, d.setting)
}
func (d cosDriver) SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error) {
	return signedCOSObjectURL(ctx, d.setting, objectKey, options.signing())
}

type qiniuDriver struct{ setting Settings }

func (d qiniuDriver) Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error) {
	return putQiniuObject(ctx, d.setting, objectKey, mimeType, size, body)
}
func (d qiniuDriver) Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return getQiniuObjectRange(ctx, d.setting, objectKey, rangeHeader)
}
func (d qiniuDriver) Delete(ctx context.Context, objectKey string) error {
	return deleteQiniuObject(ctx, d.setting, objectKey)
}
func (d qiniuDriver) Measure(ctx context.Context) (int64, error) {
	return measureQiniuBucket(ctx, d.setting)
}
func (d qiniuDriver) SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error) {
	return signedQiniuS3ObjectURL(ctx, d.setting, objectKey, options.signing())
}

func (o SignedURLOptions) signing() objectURLSigning {
	return objectURLSigning{
		SignedAt:           o.SignedAt,
		ExpiresAt:          o.ExpiresAt,
		ContentDisposition: o.ContentDisposition,
		CacheControl:       o.CacheControl,
	}
}
