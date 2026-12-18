package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/outbound"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/aws/session"
	awsv4 "github.com/aws/aws-sdk-go/aws/signer/v4"
	awss3 "github.com/aws/aws-sdk-go/service/s3"
)

// ValidateStorageEndpoint 校验对象存储 Endpoint：必须是服务根 URL；HTTP 仅允许私网白名单主机。
func ValidateStorageEndpoint(raw string) (*url.URL, error) {
	parsed, err := outbound.ValidateOutboundURL(raw)
	if err != nil {
		return nil, err
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") != "" {
		return nil, kernel.BadAuthRequest("对象存储 Endpoint 必须是服务根 URL，不能包含认证信息、路径、查询参数或片段")
	}
	if parsed.Scheme == "http" && !outbound.AllowedPrivateUpstreamHost(parsed.Hostname()) {
		return nil, kernel.BadAuthRequest("对象存储 HTTP Endpoint 仅允许访问 CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS 精确放行的主机")
	}
	return parsed, nil
}

func standardAWSS3Endpoint(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "s3.amazonaws.com" ||
		strings.HasPrefix(host, "s3.") && (strings.HasSuffix(host, ".amazonaws.com") || strings.HasSuffix(host, ".amazonaws.com.cn")) ||
		strings.HasPrefix(host, "s3-") && strings.HasSuffix(host, ".amazonaws.com")
}

func publicHTTPSStorageEndpoint(endpoint string) bool {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return false
	}
	return outbound.ValidateOutboundHost(parsed.Hostname()) == nil && !outbound.AllowedPrivateUpstreamHost(parsed.Hostname())
}

func newS3Client(setting Settings, timeout time.Duration) (*awss3.S3, error) {
	setting = NormalizeSettings(setting)
	endpoint, err := ValidateStorageEndpoint(setting.Endpoint)
	if err != nil {
		return nil, err
	}
	if setting.Region == "" || setting.Bucket == "" || setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return nil, fmt.Errorf("%s Region、Bucket 或访问密钥不完整", setting.ServiceName())
	}
	forcePathStyle := setting.PathStyle || !standardAWSS3Endpoint(endpoint.String())
	sessionToken := setting.SessionToken
	if setting.Provider == ProviderVolcengine {
		forcePathStyle = false
		sessionToken = ""
	}
	config := aws.NewConfig().
		WithRegion(setting.Region).
		WithEndpoint(endpoint.String()).
		WithCredentials(credentials.NewStaticCredentials(setting.AccessKeyID, setting.AccessKeySecret, sessionToken)).
		WithHTTPClient(outbound.OutboundHTTPClient(timeout)).
		WithS3ForcePathStyle(forcePathStyle).
		WithDisableSSL(endpoint.Scheme == "http")
	sess, err := session.NewSession(config)
	if err != nil {
		return nil, err
	}
	return awss3.New(sess), nil
}

func putS3Object(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	client, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	input := &awss3.PutObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	var seekable io.ReadSeeker
	if reader, ok := body.(io.ReadSeeker); ok {
		seekable = reader
	} else {
		data, readErr := io.ReadAll(body)
		if readErr != nil {
			return "", readErr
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
	output, err := client.PutObjectWithContext(ctx, input)
	if err != nil {
		return "", fmt.Errorf("%s 上传失败：%w", setting.ServiceName(), err)
	}
	return strings.Trim(aws.StringValue(output.ETag), `"`), nil
}

func getS3ObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return nil, err
	}
	input := &awss3.GetObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	if rangeHeader != "" {
		input.Range = aws.String(rangeHeader)
	}
	output, err := client.GetObjectWithContext(ctx, input)
	if err != nil {
		var requestFailure awserr.RequestFailure
		if errors.As(err, &requestFailure) && requestFailure.StatusCode() == http.StatusRequestedRangeNotSatisfiable {
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: http.StatusRequestedRangeNotSatisfiable, AcceptRanges: "bytes"}, nil
		}
		return nil, fmt.Errorf("%s 读取失败：%w", setting.ServiceName(), err)
	}
	status := http.StatusOK
	if rangeHeader != "" && aws.StringValue(output.ContentRange) != "" {
		status = http.StatusPartialContent
	}
	return &ObjectStream{
		Body: output.Body, ETag: aws.StringValue(output.ETag), StatusCode: status,
		ContentLength: aws.Int64Value(output.ContentLength), ContentRange: aws.StringValue(output.ContentRange),
		AcceptRanges: firstNonEmpty(aws.StringValue(output.AcceptRanges), "bytes"),
	}, nil
}

func signedS3ObjectURL(setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	client, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	if !signing.ExpiresAt.After(time.Now()) {
		return "", fmt.Errorf("%s 签名有效期必须晚于当前时间", setting.ServiceName())
	}
	input := &awss3.GetObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	if signing.CacheControl != "" {
		input.ResponseCacheControl = aws.String(signing.CacheControl)
	}
	if signing.ContentDisposition != "" {
		input.ResponseContentDisposition = aws.String(signing.ContentDisposition)
	}
	req, _ := client.GetObjectRequest(input)
	signedAt := signingTime(signing.SignedAt)
	req.Handlers.Sign.Swap(awsv4.SignRequestHandler.Name, request.NamedHandler{
		Name: awsv4.SignRequestHandler.Name,
		Fn: func(r *request.Request) {
			awsv4.SignSDKRequestWithCurrentTime(r, func() time.Time { return signedAt }, func(s *awsv4.Signer) { s.DisableURIPathEscaping = true })
		},
	})
	value, err := req.Presign(sigV4PresignTTL(signedAt, signing.ExpiresAt))
	if err != nil {
		return "", fmt.Errorf("%s 下载地址签名失败：%w", setting.ServiceName(), err)
	}
	return value, nil
}

func deleteS3Object(setting Settings, objectKey string) error {
	client, err := newS3Client(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return err
	}
	_, err = client.DeleteObjectWithContext(context.Background(), &awss3.DeleteObjectInput{
		Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/")),
	})
	var requestFailure awserr.RequestFailure
	if errors.As(err, &requestFailure) && requestFailure.StatusCode() == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("删除 %s 对象失败：%w", setting.ServiceName(), err)
	}
	return nil
}

func measureS3Bucket(setting Settings) (int64, error) {
	client, err := newS3Client(setting, setting.Runtime.TransferTimeout)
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
		output, err := client.ListObjectsV2(input)
		if err != nil {
			return 0, fmt.Errorf("%s 容量统计失败：%w", setting.ServiceName(), err)
		}
		for _, item := range output.Contents {
			total += aws.Int64Value(item.Size)
		}
		if !aws.BoolValue(output.IsTruncated) || aws.StringValue(output.NextContinuationToken) == "" {
			return total, nil
		}
		token = output.NextContinuationToken
	}
}
