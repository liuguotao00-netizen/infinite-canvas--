package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsv4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// ValidateStorageEndpoint 校验对象存储 Endpoint：必须是服务根 URL；HTTP 仅允许私网白名单主机（支持 host:port 精确匹配）。
func ValidateStorageEndpoint(raw string) (*url.URL, error) {
	parsed, err := outbound.ValidateOutboundURL(raw)
	if err != nil {
		return nil, err
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") != "" {
		return nil, kernel.BadRequest("对象存储 Endpoint 必须是服务根 URL，不能包含认证信息、路径、查询参数或片段")
	}
	if parsed.Scheme == "http" && !outbound.AllowedPrivateUpstreamHost(outbound.URLHostPort(parsed)) {
		return nil, kernel.BadRequest("对象存储 HTTP Endpoint 仅允许访问 CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS 精确放行的主机")
	}
	return parsed, nil
}

func publicHTTPSStorageEndpoint(endpoint string) bool {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return false
	}
	_, err = outbound.ValidateOutboundURL(parsed.String())
	return err == nil && !outbound.AllowedPrivateUpstreamHost(outbound.URLHostPort(parsed))
}

// s3Location 收敛 S3 协议客户端的连接参数，确保普通请求和预签名使用同一套寻址规则。
type s3Location struct {
	endpoint       *url.URL
	forcePathStyle bool
	region         string
	bucket         string
	sessionToken   string
}

func resolveS3Location(setting Settings) (s3Location, error) {
	setting = NormalizeSettings(setting)
	endpoint, err := ValidateStorageEndpoint(setting.Endpoint)
	if err != nil {
		return s3Location{}, err
	}
	if setting.Region == "" || setting.Bucket == "" || setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return s3Location{}, fmt.Errorf("%s Region、Bucket 或访问密钥不完整", setting.ServiceName())
	}
	forcePathStyle := setting.PathStyle
	sessionToken := setting.SessionToken
	return s3Location{endpoint: endpoint, forcePathStyle: forcePathStyle, region: setting.Region, bucket: setting.Bucket, sessionToken: sessionToken}, nil
}

func newS3Client(setting Settings, timeout time.Duration) (*awss3.Client, s3Location, error) {
	location, err := resolveS3Location(setting)
	if err != nil {
		return nil, s3Location{}, err
	}
	if setting.Runtime.Pool == nil {
		return nil, s3Location{}, errors.New("S3 出站连接池未配置")
	}
	httpClient := setting.Runtime.Pool.OutboundHTTPClient(timeout)
	if httpClient == nil {
		return nil, s3Location{}, errors.New("S3 出站客户端不可用")
	}
	config := aws.Config{
		Region:      location.region,
		Credentials: credentials.NewStaticCredentialsProvider(setting.AccessKeyID, setting.AccessKeySecret, location.sessionToken),
		HTTPClient:  httpClient,
	}
	client := awss3.NewFromConfig(config, func(options *awss3.Options) {
		options.BaseEndpoint = aws.String(strings.TrimRight(location.endpoint.String(), "/"))
		options.UsePathStyle = location.forcePathStyle
		// 关闭默认校验和注入，避免 S3 兼容实现因不识别新校验头而拒绝上传。
		options.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		options.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	})
	return client, location, nil
}

func putS3Object(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	client, _, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	input := &awss3.PutObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	var seekable io.ReadSeeker
	if reader, ok := body.(io.ReadSeeker); ok {
		seekable = reader
	} else {
		limit := setting.Runtime.NonSeekableBufferBytes
		if limit <= 0 {
			limit = 64 * 1024 * 1024
		}
		data, readErr := io.ReadAll(io.LimitReader(body, limit+1))
		if readErr != nil {
			return "", readErr
		}
		if int64(len(data)) > limit {
			return "", fmt.Errorf("%s 上传流超出 %d MiB 非可寻址内存缓冲上限", setting.ServiceName(), limit/(1024*1024))
		}
		seekable = bytes.NewReader(data)
	}
	input.Body = seekable
	if mimeType != "" {
		input.ContentType = aws.String(mimeType)
	}
	if size >= 0 {
		input.ContentLength = aws.Int64(size)
	}
	output, err := client.PutObject(ctx, input)
	if err != nil {
		return "", fmt.Errorf("%s 上传失败：%w", setting.ServiceName(), err)
	}
	return strings.Trim(aws.ToString(output.ETag), `"`), nil
}

func getS3ObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, _, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return nil, err
	}
	input := &awss3.GetObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	if rangeHeader != "" {
		input.Range = aws.String(rangeHeader)
	}
	output, err := client.GetObject(ctx, input)
	if err != nil {
		var responseErr *smithyhttp.ResponseError
		if errors.As(err, &responseErr) && responseErr.HTTPStatusCode() == http.StatusRequestedRangeNotSatisfiable {
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: http.StatusRequestedRangeNotSatisfiable, AcceptRanges: "bytes"}, nil
		}
		return nil, fmt.Errorf("%s 读取失败：%w", setting.ServiceName(), err)
	}
	status := http.StatusOK
	if rangeHeader != "" && aws.ToString(output.ContentRange) != "" {
		status = http.StatusPartialContent
	}
	return &ObjectStream{
		Body: output.Body, ETag: aws.ToString(output.ETag), StatusCode: status,
		ContentLength: aws.ToInt64(output.ContentLength), ContentRange: aws.ToString(output.ContentRange),
		AcceptRanges: kernel.FirstNonEmpty(aws.ToString(output.AcceptRanges), "bytes"),
		MimeType:     aws.ToString(output.ContentType),
	}, nil
}

func headS3Object(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, _, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return nil, err
	}
	output, err := client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(setting.Bucket),
		Key:    aws.String(strings.TrimLeft(objectKey, "/")),
	})
	if err != nil {
		return nil, fmt.Errorf("%s 元信息读取失败：%w", setting.ServiceName(), err)
	}
	return applyHeadRange(&ObjectStream{
		Body:          http.NoBody,
		ETag:          strings.Trim(aws.ToString(output.ETag), `"`),
		StatusCode:    http.StatusOK,
		ContentLength: aws.ToInt64(output.ContentLength),
		AcceptRanges:  kernel.FirstNonEmpty(aws.ToString(output.AcceptRanges), "bytes"),
		MimeType:      aws.ToString(output.ContentType),
	}, rangeHeader), nil
}

const maxSigV4PresignTTL = 7 * 24 * time.Hour

func sigV4PresignTTL(signedAt, expiresAt time.Time) time.Duration {
	ttl := expiresAt.Sub(signedAt)
	if ttl > maxSigV4PresignTTL {
		return maxSigV4PresignTTL
	}
	return ttl
}

// s3PresignURL 手工构造 SigV4 预签名 URL，保留固定签名时间（SignedAt）语义以保证浏览器缓存复用。
func s3PresignURL(ctx context.Context, setting Settings, location s3Location, objectKey string, signing objectURLSigning) (string, error) {
	if !signing.ExpiresAt.After(time.Now()) {
		return "", fmt.Errorf("%s 签名有效期必须晚于当前时间", setting.ServiceName())
	}
	signedAt := signingTime(signing.SignedAt)
	ttl := sigV4PresignTTL(signedAt, signing.ExpiresAt)
	if ttl <= 0 {
		return "", fmt.Errorf("%s 签名有效期无效", setting.ServiceName())
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", fmt.Errorf("%s 对象路径为空", setting.ServiceName())
	}
	target := *location.endpoint
	if location.forcePathStyle {
		target.Path = "/" + strings.Trim(location.bucket, "/") + "/" + key
	} else {
		target.Host = location.bucket + "." + location.endpoint.Host
		target.Path = "/" + key
	}
	query := target.Query()
	query.Set("X-Amz-Expires", strconv.FormatInt(int64(ttl/time.Second), 10))
	if signing.CacheControl != "" {
		query.Set("response-cache-control", signing.CacheControl)
	}
	if signing.ContentDisposition != "" {
		query.Set("response-content-disposition", signing.ContentDisposition)
	}
	target.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", err
	}
	signer := awsv4.NewSigner(func(options *awsv4.SignerOptions) {
		options.DisableURIPathEscaping = true
	})
	signed, _, err := signer.PresignHTTP(ctx, aws.Credentials{
		AccessKeyID: setting.AccessKeyID, SecretAccessKey: setting.AccessKeySecret, SessionToken: location.sessionToken,
	}, request, "UNSIGNED-PAYLOAD", "s3", location.region, signedAt)
	if err != nil {
		return "", fmt.Errorf("%s 下载地址签名失败：%w", setting.ServiceName(), err)
	}
	return signed, nil
}

func signedS3ObjectURL(ctx context.Context, setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	_, location, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	return s3PresignURL(ctx, setting, location, objectKey, signing)
}

func deleteS3Object(ctx context.Context, setting Settings, objectKey string) error {
	client, _, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return err
	}
	_, err = client.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/")),
	})
	var responseErr *smithyhttp.ResponseError
	if errors.As(err, &responseErr) && responseErr.HTTPStatusCode() == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("删除 %s 对象失败：%w", setting.ServiceName(), err)
	}
	return nil
}

func measureS3Bucket(ctx context.Context, setting Settings) (int64, error) {
	client, _, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return 0, err
	}
	var total int64
	var token *string
	for {
		input := &awss3.ListObjectsV2Input{Bucket: aws.String(setting.Bucket)}
		if token != nil {
			input.ContinuationToken = token
		}
		output, err := client.ListObjectsV2(ctx, input)
		if err != nil {
			return 0, fmt.Errorf("%s 容量统计失败：%w", setting.ServiceName(), err)
		}
		for _, item := range output.Contents {
			total += aws.ToInt64(item.Size)
		}
		if !aws.ToBool(output.IsTruncated) || aws.ToString(output.NextContinuationToken) == "" {
			return total, nil
		}
		token = output.NextContinuationToken
	}
}
