package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	cos "github.com/tencentyun/cos-go-sdk-v5"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
)

// CreateMultipartUploadContext 在目标云对象存储初始化无状态分片上传会话并返回云端 uploadID。
func CreateMultipartUploadContext(ctx context.Context, setting Settings, objectKey, mimeType string) (string, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return "", err
	}
	return driver.CreateMultipartUpload(ctx, objectKey, mimeType)
}

// UploadPartContext 向指定云端分片会话上传第 partNumber 片（1-based）并返回去除引号的 ETag。
func UploadPartContext(ctx context.Context, setting Settings, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return "", err
	}
	return driver.UploadPart(ctx, objectKey, uploadID, partNumber, size, body)
}

// CompleteMultipartUploadContext 按 partNumber 升序在云端合并已上传分片并返回最终对象 ETag。
func CompleteMultipartUploadContext(ctx context.Context, setting Settings, objectKey, uploadID string, parts []MultipartPart) (string, error) {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return "", err
	}
	return driver.CompleteMultipartUpload(ctx, objectKey, uploadID, parts)
}

// AbortMultipartUploadContext 中止未完成的云端分片上传并释放云端碎片（NoSuchUpload / 404 视为幂等成功）。
func AbortMultipartUploadContext(ctx context.Context, setting Settings, objectKey, uploadID string) error {
	setting = NormalizeSettings(setting)
	driver, err := driverFor(setting)
	if err != nil {
		return err
	}
	return driver.AbortMultipartUpload(ctx, objectKey, uploadID)
}

func normalizeMultipartKey(serviceName, objectKey string) (string, error) {
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", fmt.Errorf("%s 对象路径为空", serviceName)
	}
	return key, nil
}

func validateMultipartPartArgs(serviceName, uploadID string, partNumber int, size int64) (string, error) {
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return "", fmt.Errorf("%s 分片上传会话 ID 为空", serviceName)
	}
	if partNumber < 1 || partNumber > 10000 {
		return "", fmt.Errorf("%s 分片序号无效: %d", serviceName, partNumber)
	}
	if size <= 0 {
		return "", fmt.Errorf("%s 分片大小无效: %d", serviceName, size)
	}
	return uploadID, nil
}

func sortAndValidateMultipartParts(serviceName string, parts []MultipartPart) ([]MultipartPart, error) {
	if len(parts) == 0 {
		return nil, fmt.Errorf("%s 合并分片列表为空", serviceName)
	}
	sorted := make([]MultipartPart, len(parts))
	copy(sorted, parts)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].PartNumber < sorted[j].PartNumber
	})
	prev := 0
	for i := range sorted {
		sorted[i].ETag = strings.Trim(strings.TrimSpace(sorted[i].ETag), `"`)
		if sorted[i].PartNumber < 1 || sorted[i].PartNumber > 10000 {
			return nil, fmt.Errorf("%s 合并分片序号无效: %d", serviceName, sorted[i].PartNumber)
		}
		if sorted[i].PartNumber == prev {
			return nil, fmt.Errorf("%s 合并分片序号重复: %d", serviceName, sorted[i].PartNumber)
		}
		if sorted[i].ETag == "" {
			return nil, fmt.Errorf("%s 第 %d 分片缺少 ETag", serviceName, sorted[i].PartNumber)
		}
		prev = sorted[i].PartNumber
	}
	return sorted, nil
}

func quoteMultipartETag(etag string) string {
	clean := strings.Trim(strings.TrimSpace(etag), `"`)
	if clean == "" {
		return ""
	}
	return `"` + clean + `"`
}

func seekableUploadBody(setting Settings, body io.Reader) (io.ReadSeeker, error) {
	if body == nil {
		return bytes.NewReader(nil), nil
	}
	if reader, ok := body.(io.ReadSeeker); ok {
		return reader, nil
	}
	limit := setting.Runtime.NonSeekableBufferBytes
	if limit <= 0 {
		limit = 64 * 1024 * 1024
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s 上传流超出 %d MiB 非可寻址内存缓冲上限", setting.ServiceName(), limit/(1024*1024))
	}
	return bytes.NewReader(data), nil
}

// ---- AWS S3 / R2 / 七牛 Kodo / S3 兼容协议 ----

func (d s3Driver) CreateMultipartUpload(ctx context.Context, objectKey, mimeType string) (string, error) {
	key, err := normalizeMultipartKey(d.setting.ServiceName(), objectKey)
	if err != nil {
		return "", err
	}
	client, _, err := newS3Client(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	input := &awss3.CreateMultipartUploadInput{
		Bucket: aws.String(d.setting.Bucket),
		Key:    aws.String(key),
	}
	if mimeType = strings.TrimSpace(mimeType); mimeType != "" {
		input.ContentType = aws.String(mimeType)
	}
	output, err := client.CreateMultipartUpload(ctx, input)
	if err != nil {
		return "", fmt.Errorf("%s 初始化分片上传失败：%w", d.setting.ServiceName(), err)
	}
	uploadID := strings.TrimSpace(aws.ToString(output.UploadId))
	if uploadID == "" {
		return "", fmt.Errorf("%s 初始化分片上传返回空 UploadId", d.setting.ServiceName())
	}
	return uploadID, nil
}

func (d s3Driver) UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error) {
	key, err := normalizeMultipartKey(d.setting.ServiceName(), objectKey)
	if err != nil {
		return "", err
	}
	uploadID, err = validateMultipartPartArgs(d.setting.ServiceName(), uploadID, partNumber, size)
	if err != nil {
		return "", err
	}
	client, _, err := newS3Client(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	seekable, err := seekableUploadBody(d.setting, body)
	if err != nil {
		return "", err
	}
	output, err := client.UploadPart(ctx, &awss3.UploadPartInput{
		Bucket:        aws.String(d.setting.Bucket),
		Key:           aws.String(key),
		UploadId:      aws.String(uploadID),
		PartNumber:    aws.Int32(int32(partNumber)),
		ContentLength: aws.Int64(size),
		Body:          seekable,
	})
	if err != nil {
		return "", fmt.Errorf("%s 上传分片 %d 失败：%w", d.setting.ServiceName(), partNumber, err)
	}
	etag := strings.Trim(strings.TrimSpace(aws.ToString(output.ETag)), `"`)
	if etag == "" {
		return "", fmt.Errorf("%s 上传分片 %d 未返回 ETag", d.setting.ServiceName(), partNumber)
	}
	return etag, nil
}

func (d s3Driver) CompleteMultipartUpload(ctx context.Context, objectKey, uploadID string, parts []MultipartPart) (string, error) {
	key, err := normalizeMultipartKey(d.setting.ServiceName(), objectKey)
	if err != nil {
		return "", err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return "", fmt.Errorf("%s 分片上传会话 ID 为空", d.setting.ServiceName())
	}
	sorted, err := sortAndValidateMultipartParts(d.setting.ServiceName(), parts)
	if err != nil {
		return "", err
	}
	client, _, err := newS3Client(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	completed := make([]s3types.CompletedPart, len(sorted))
	for i, part := range sorted {
		completed[i] = s3types.CompletedPart{
			PartNumber: aws.Int32(int32(part.PartNumber)),
			ETag:       aws.String(quoteMultipartETag(part.ETag)),
		}
	}
	output, err := client.CompleteMultipartUpload(ctx, &awss3.CompleteMultipartUploadInput{
		Bucket:          aws.String(d.setting.Bucket),
		Key:             aws.String(key),
		UploadId:        aws.String(uploadID),
		MultipartUpload: &s3types.CompletedMultipartUpload{Parts: completed},
	})
	if err != nil {
		return "", fmt.Errorf("%s 合并分片失败：%w", d.setting.ServiceName(), err)
	}
	return strings.Trim(strings.TrimSpace(aws.ToString(output.ETag)), `"`), nil
}

func (d s3Driver) AbortMultipartUpload(ctx context.Context, objectKey, uploadID string) error {
	key, err := normalizeMultipartKey(d.setting.ServiceName(), objectKey)
	if err != nil {
		return err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return nil
	}
	client, _, err := newS3Client(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return err
	}
	_, err = client.AbortMultipartUpload(ctx, &awss3.AbortMultipartUploadInput{
		Bucket:   aws.String(d.setting.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(uploadID),
	})
	var responseErr *smithyhttp.ResponseError
	if errors.As(err, &responseErr) && responseErr.HTTPStatusCode() == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s 中止分片上传失败：%w", d.setting.ServiceName(), err)
	}
	return nil
}

// ---- 阿里云 OSS ----

func (d ossDriver) CreateMultipartUpload(ctx context.Context, objectKey, mimeType string) (string, error) {
	key, err := normalizeMultipartKey("阿里云 OSS", objectKey)
	if err != nil {
		return "", err
	}
	bucket, err := newAliyunOSSBucket(d.setting)
	if err != nil {
		return "", err
	}
	options := []oss.Option{oss.WithContext(ctx)}
	if mimeType = strings.TrimSpace(mimeType); mimeType != "" {
		options = append(options, oss.ContentType(mimeType))
	}
	imur, err := bucket.InitiateMultipartUpload(key, options...)
	if err != nil {
		return "", fmt.Errorf("阿里云 OSS 初始化分片上传失败：%w", err)
	}
	uploadID := strings.TrimSpace(imur.UploadID)
	if uploadID == "" {
		return "", errors.New("阿里云 OSS 初始化分片上传返回空 UploadId")
	}
	return uploadID, nil
}

func (d ossDriver) UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error) {
	key, err := normalizeMultipartKey("阿里云 OSS", objectKey)
	if err != nil {
		return "", err
	}
	uploadID, err = validateMultipartPartArgs("阿里云 OSS", uploadID, partNumber, size)
	if err != nil {
		return "", err
	}
	bucket, err := newAliyunOSSBucket(d.setting)
	if err != nil {
		return "", err
	}
	imur := oss.InitiateMultipartUploadResult{
		Bucket:   d.setting.Bucket,
		Key:      key,
		UploadID: uploadID,
	}
	part, err := bucket.UploadPart(imur, body, size, partNumber, oss.WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("阿里云 OSS 上传分片 %d 失败：%w", partNumber, err)
	}
	etag := strings.Trim(strings.TrimSpace(part.ETag), `"`)
	if etag == "" {
		return "", fmt.Errorf("阿里云 OSS 上传分片 %d 未返回 ETag", partNumber)
	}
	return etag, nil
}

func (d ossDriver) CompleteMultipartUpload(ctx context.Context, objectKey, uploadID string, parts []MultipartPart) (string, error) {
	key, err := normalizeMultipartKey("阿里云 OSS", objectKey)
	if err != nil {
		return "", err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return "", errors.New("阿里云 OSS 分片上传会话 ID 为空")
	}
	sorted, err := sortAndValidateMultipartParts("阿里云 OSS", parts)
	if err != nil {
		return "", err
	}
	bucket, err := newAliyunOSSBucket(d.setting)
	if err != nil {
		return "", err
	}
	ossParts := make([]oss.UploadPart, len(sorted))
	for i, part := range sorted {
		ossParts[i] = oss.UploadPart{
			PartNumber: part.PartNumber,
			ETag:       quoteMultipartETag(part.ETag),
		}
	}
	imur := oss.InitiateMultipartUploadResult{
		Bucket:   d.setting.Bucket,
		Key:      key,
		UploadID: uploadID,
	}
	result, err := bucket.CompleteMultipartUpload(imur, ossParts, oss.WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("阿里云 OSS 合并分片失败：%w", err)
	}
	return strings.Trim(strings.TrimSpace(result.ETag), `"`), nil
}

func (d ossDriver) AbortMultipartUpload(ctx context.Context, objectKey, uploadID string) error {
	key, err := normalizeMultipartKey("阿里云 OSS", objectKey)
	if err != nil {
		return err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return nil
	}
	bucket, err := newAliyunOSSBucket(d.setting)
	if err != nil {
		return err
	}
	imur := oss.InitiateMultipartUploadResult{
		Bucket:   d.setting.Bucket,
		Key:      key,
		UploadID: uploadID,
	}
	if err := bucket.AbortMultipartUpload(imur, oss.WithContext(ctx)); err != nil {
		status, code := aliyunOSSServiceStatus(err)
		if status == http.StatusNotFound || strings.EqualFold(code, "NoSuchUpload") {
			return nil
		}
		return fmt.Errorf("阿里云 OSS 中止分片上传失败：%w", err)
	}
	return nil
}

// ---- 腾讯云 COS ----

func (d cosDriver) CreateMultipartUpload(ctx context.Context, objectKey, mimeType string) (string, error) {
	key, err := normalizeMultipartKey("腾讯云 COS", objectKey)
	if err != nil {
		return "", err
	}
	client, err := newCOSClient(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	var opt *cos.InitiateMultipartUploadOptions
	if mimeType = strings.TrimSpace(mimeType); mimeType != "" {
		opt = &cos.InitiateMultipartUploadOptions{
			ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: mimeType},
		}
	}
	result, resp, err := client.Object.InitiateMultipartUpload(ctx, key, opt)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return "", fmt.Errorf("腾讯云 COS 初始化分片上传失败：%w", err)
	}
	uploadID := ""
	if result != nil {
		uploadID = strings.TrimSpace(result.UploadID)
	}
	if uploadID == "" {
		return "", errors.New("腾讯云 COS 初始化分片上传返回空 UploadId")
	}
	return uploadID, nil
}

func (d cosDriver) UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error) {
	key, err := normalizeMultipartKey("腾讯云 COS", objectKey)
	if err != nil {
		return "", err
	}
	uploadID, err = validateMultipartPartArgs("腾讯云 COS", uploadID, partNumber, size)
	if err != nil {
		return "", err
	}
	client, err := newCOSClient(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	resp, err := client.Object.UploadPart(ctx, key, uploadID, partNumber, body, &cos.ObjectUploadPartOptions{
		ContentLength: size,
	})
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return "", fmt.Errorf("腾讯云 COS 上传分片 %d 失败：%w", partNumber, err)
	}
	etag := ""
	if resp != nil {
		etag = strings.Trim(strings.TrimSpace(resp.Header.Get("ETag")), `"`)
	}
	if etag == "" {
		return "", fmt.Errorf("腾讯云 COS 上传分片 %d 未返回 ETag", partNumber)
	}
	return etag, nil
}

func (d cosDriver) CompleteMultipartUpload(ctx context.Context, objectKey, uploadID string, parts []MultipartPart) (string, error) {
	key, err := normalizeMultipartKey("腾讯云 COS", objectKey)
	if err != nil {
		return "", err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return "", errors.New("腾讯云 COS 分片上传会话 ID 为空")
	}
	sorted, err := sortAndValidateMultipartParts("腾讯云 COS", parts)
	if err != nil {
		return "", err
	}
	client, err := newCOSClient(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	cosParts := make([]cos.Object, len(sorted))
	for i, part := range sorted {
		cosParts[i] = cos.Object{
			PartNumber: part.PartNumber,
			ETag:       quoteMultipartETag(part.ETag),
		}
	}
	result, resp, err := client.Object.CompleteMultipartUpload(ctx, key, uploadID, &cos.CompleteMultipartUploadOptions{
		Parts: cosParts,
	})
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return "", fmt.Errorf("腾讯云 COS 合并分片失败：%w", err)
	}
	etag := ""
	if result != nil {
		etag = strings.Trim(strings.TrimSpace(result.ETag), `"`)
	}
	return etag, nil
}

func (d cosDriver) AbortMultipartUpload(ctx context.Context, objectKey, uploadID string) error {
	key, err := normalizeMultipartKey("腾讯云 COS", objectKey)
	if err != nil {
		return err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return nil
	}
	client, err := newCOSClient(d.setting, d.setting.Runtime.TransferTimeout)
	if err != nil {
		return err
	}
	resp, err := client.Object.AbortMultipartUpload(ctx, key, uploadID)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("腾讯云 COS 中止分片上传失败：%w", err)
	}
	return nil
}

// ---- 火山引擎 TOS ----

func (d tosDriver) CreateMultipartUpload(ctx context.Context, objectKey, mimeType string) (string, error) {
	key, err := normalizeMultipartKey("火山引擎 TOS", objectKey)
	if err != nil {
		return "", err
	}
	client, err := newVolcengineTOSClient(d.setting)
	if err != nil {
		return "", err
	}
	setting := NormalizeSettings(d.setting)
	input := &tos.CreateMultipartUploadV2Input{
		Bucket:      setting.Bucket,
		Key:         key,
		ContentType: strings.TrimSpace(mimeType),
	}
	output, err := client.CreateMultipartUploadV2(ctx, input)
	if err != nil {
		return "", fmt.Errorf("火山引擎 TOS 初始化分片上传失败：%w", err)
	}
	uploadID := strings.TrimSpace(output.UploadID)
	if uploadID == "" {
		return "", errors.New("火山引擎 TOS 初始化分片上传返回空 UploadId")
	}
	return uploadID, nil
}

func (d tosDriver) UploadPart(ctx context.Context, objectKey, uploadID string, partNumber int, size int64, body io.Reader) (string, error) {
	key, err := normalizeMultipartKey("火山引擎 TOS", objectKey)
	if err != nil {
		return "", err
	}
	uploadID, err = validateMultipartPartArgs("火山引擎 TOS", uploadID, partNumber, size)
	if err != nil {
		return "", err
	}
	client, err := newVolcengineTOSClient(d.setting)
	if err != nil {
		return "", err
	}
	setting := NormalizeSettings(d.setting)
	output, err := client.UploadPartV2(ctx, &tos.UploadPartV2Input{
		UploadPartBasicInput: tos.UploadPartBasicInput{
			Bucket:     setting.Bucket,
			Key:        key,
			UploadID:   uploadID,
			PartNumber: partNumber,
		},
		Content:       body,
		ContentLength: size,
	})
	if err != nil {
		return "", fmt.Errorf("火山引擎 TOS 上传分片 %d 失败：%w", partNumber, err)
	}
	etag := strings.Trim(strings.TrimSpace(output.ETag), `"`)
	if etag == "" {
		return "", fmt.Errorf("火山引擎 TOS 上传分片 %d 未返回 ETag", partNumber)
	}
	return etag, nil
}

func (d tosDriver) CompleteMultipartUpload(ctx context.Context, objectKey, uploadID string, parts []MultipartPart) (string, error) {
	key, err := normalizeMultipartKey("火山引擎 TOS", objectKey)
	if err != nil {
		return "", err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return "", errors.New("火山引擎 TOS 分片上传会话 ID 为空")
	}
	sorted, err := sortAndValidateMultipartParts("火山引擎 TOS", parts)
	if err != nil {
		return "", err
	}
	client, err := newVolcengineTOSClient(d.setting)
	if err != nil {
		return "", err
	}
	setting := NormalizeSettings(d.setting)
	tosParts := make([]tos.UploadedPartV2, len(sorted))
	for i, part := range sorted {
		tosParts[i] = tos.UploadedPartV2{
			PartNumber: part.PartNumber,
			ETag:       quoteMultipartETag(part.ETag),
		}
	}
	output, err := client.CompleteMultipartUploadV2(ctx, &tos.CompleteMultipartUploadV2Input{
		Bucket:   setting.Bucket,
		Key:      key,
		UploadID: uploadID,
		Parts:    tosParts,
	})
	if err != nil {
		return "", fmt.Errorf("火山引擎 TOS 合并分片失败：%w", err)
	}
	return strings.Trim(strings.TrimSpace(output.ETag), `"`), nil
}

func (d tosDriver) AbortMultipartUpload(ctx context.Context, objectKey, uploadID string) error {
	key, err := normalizeMultipartKey("火山引擎 TOS", objectKey)
	if err != nil {
		return err
	}
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return nil
	}
	client, err := newVolcengineTOSClient(d.setting)
	if err != nil {
		return err
	}
	setting := NormalizeSettings(d.setting)
	if _, err := client.AbortMultipartUpload(ctx, &tos.AbortMultipartUploadInput{
		Bucket:   setting.Bucket,
		Key:      key,
		UploadID: uploadID,
	}); err != nil {
		if tos.StatusCode(err) == http.StatusNotFound || strings.EqualFold(tos.Code(err), "NoSuchUpload") {
			return nil
		}
		return fmt.Errorf("火山引擎 TOS 中止分片上传失败：%w", err)
	}
	return nil
}
