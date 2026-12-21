package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mfncanvas/internal/platform/kernel"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/platform/outbound"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsv4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	qiniuAuth "github.com/qiniu/go-sdk/v7/auth"
	qiniuClient "github.com/qiniu/go-sdk/v7/client"
	qiniuStorage "github.com/qiniu/go-sdk/v7/storage"
	cos "github.com/tencentyun/cos-go-sdk-v5"
)

func putCOSObject(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	options := &cos.ObjectPutOptions{ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: mimeType, ContentLength: size}}
	resp, err := client.Object.Put(ctx, objectKey, body, options)
	if err != nil {
		return "", fmt.Errorf("COS 上传失败：%w", err)
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func getCOSObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return nil, err
	}
	resp, err := client.Object.Get(ctx, objectKey, &cos.ObjectGetOptions{Range: rangeHeader})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: resp.StatusCode, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: kernel.FirstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes")}, nil
		}
		return nil, fmt.Errorf("COS 读取失败：%w", err)
	}
	return &ObjectStream{Body: resp.Body, ETag: resp.Header.Get("ETag"), StatusCode: resp.StatusCode, ContentLength: resp.ContentLength, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: kernel.FirstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes"), MimeType: resp.Header.Get("Content-Type")}, nil
}

func signedCOSObjectURL(ctx context.Context, setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	setting = NormalizeSettings(setting)
	if strings.TrimSpace(setting.AccessKeyID) == "" || strings.TrimSpace(setting.AccessKeySecret) == "" {
		return "", errors.New("COS 访问密钥不可用")
	}
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return "", errors.New("COS 对象路径为空")
	}
	if !signing.ExpiresAt.After(time.Now()) {
		return "", errors.New("COS 签名有效期必须晚于当前时间")
	}
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return "", err
	}
	signedAt := signingTime(signing.SignedAt)
	query := url.Values{}
	if signing.CacheControl != "" {
		query.Set("response-cache-control", signing.CacheControl)
	}
	if signing.ContentDisposition != "" {
		query.Set("response-content-disposition", signing.ContentDisposition)
	}
	options := &cos.PresignedURLOptions{Query: &query, AuthTime: &cos.AuthTime{SignStartTime: signedAt, SignEndTime: signing.ExpiresAt, KeyStartTime: signedAt, KeyEndTime: signing.ExpiresAt}}
	signedURL, err := client.Object.GetPresignedURL(ctx, http.MethodGet, objectKey, setting.AccessKeyID, setting.AccessKeySecret, signing.ExpiresAt.Sub(signedAt), options)
	if err != nil {
		return "", err
	}
	return signedURL.String(), nil
}

func deleteTencentCOSObject(ctx context.Context, setting Settings, objectKey string) error {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return err
	}
	resp, err := client.Object.Delete(ctx, objectKey)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("删除腾讯云 COS 对象失败：%w", err)
	}
	return nil
}

func measureCOSBucket(ctx context.Context, setting Settings) (int64, error) {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return 0, err
	}
	var marker string
	var total int64
	for {
		result, _, err := client.Bucket.Get(ctx, &cos.BucketGetOptions{Marker: marker, MaxKeys: 1000})
		if err != nil {
			return 0, fmt.Errorf("COS 容量统计失败：%w", err)
		}
		for _, item := range result.Contents {
			total += item.Size
		}
		if !result.IsTruncated || strings.TrimSpace(result.NextMarker) == "" {
			return total, nil
		}
		marker = result.NextMarker
	}
}

func newCOSClient(setting Settings, timeout time.Duration) (*cos.Client, error) {
	bucketURL, err := cosBucketBaseURL(setting)
	if err != nil {
		return nil, err
	}
	if setting.Runtime.Pool == nil {
		return nil, errors.New("COS 出站连接池未配置")
	}
	httpClient := setting.Runtime.Pool.OutboundHTTPClient(timeout)
	if httpClient == nil {
		return nil, errors.New("COS 出站客户端不可用")
	}
	httpClient.Transport = &cos.AuthorizationTransport{SecretID: setting.AccessKeyID, SecretKey: setting.AccessKeySecret, Transport: httpClient.Transport}
	return cos.NewClient(&cos.BaseURL{BucketURL: bucketURL}, httpClient), nil
}

func cosBucketBaseURL(setting Settings) (*url.URL, error) {
	setting = NormalizeSettings(setting)
	endpoint := strings.TrimRight(setting.Endpoint, "/")
	if endpoint == "" {
		return nil, errors.New("COS Endpoint 为空")
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") != "" {
		return nil, errors.New("COS Endpoint 格式不正确")
	}
	if setting.Bucket == "" {
		return nil, errors.New("COS Bucket 为空")
	}
	host := strings.ToLower(parsed.Hostname())
	if strings.HasSuffix(host, ".myqcloud.com") || strings.HasSuffix(host, ".tencentcos.cn") {
		if strings.HasPrefix(host, "cos.") || strings.HasPrefix(host, "cos-internal.") || strings.HasPrefix(host, "cos-website.") {
			parsed.Host = setting.Bucket + "." + parsed.Host
		} else if !strings.HasPrefix(host, strings.ToLower(setting.Bucket)+".") {
			return nil, errors.New("COS Endpoint 中的 Bucket 与配置不一致")
		}
	}
	return parsed, nil
}

// ---- 七牛云 Kodo ----

// qiniuHTTPClient 把统一出站客户端注入七牛 SDK，确保请求走 outbound 的 SSRF/超时/重定向策略。
func qiniuHTTPClient(setting Settings) (*qiniuClient.Client, error) {
	if setting.Runtime.Pool == nil {
		return nil, errors.New("七牛云 Kodo 出站连接池未配置")
	}
	httpClient := setting.Runtime.Pool.OutboundHTTPClient(setting.Runtime.TransferTimeout)
	if httpClient == nil {
		return nil, errors.New("七牛云 Kodo 出站客户端不可用")
	}
	return &qiniuClient.Client{Client: httpClient}, nil
}

func runWithContext(ctx context.Context, fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}

func putQiniuObject(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return "", errors.New("七牛云 Kodo 访问密钥不可用")
	}
	if setting.Bucket == "" || objectKey == "" {
		return "", errors.New("七牛云 Kodo Bucket 或对象路径为空")
	}
	httpClient, err := qiniuHTTPClient(setting)
	if err != nil {
		return "", err
	}
	config := qiniuStorage.NewConfig()
	config.Region = qiniuRegionForSetting(setting)
	if strings.TrimSpace(setting.Endpoint) != "" {
		config.UpHost = strings.TrimRight(setting.Endpoint, "/")
		config.UseHTTPS = !strings.HasPrefix(strings.ToLower(setting.Endpoint), "http://")
	}
	uploader := qiniuStorage.NewFormUploaderEx(config, httpClient)
	policy := qiniuStorage.PutPolicy{Scope: setting.Bucket + ":" + strings.TrimLeft(objectKey, "/"), Expires: 3600}
	token := policy.UploadToken(qiniuAuth.New(setting.AccessKeyID, setting.AccessKeySecret))
	ret := qiniuStorage.PutRet{}
	extra := &qiniuStorage.PutExtra{MimeType: mimeType}
	if size < 0 {
		size = 0
	}
	if err := uploader.Put(ctx, &ret, token, strings.TrimLeft(objectKey, "/"), body, size, extra); err != nil {
		return "", fmt.Errorf("七牛云 Kodo 上传失败：%w", err)
	}
	return ret.Hash, nil
}

func getQiniuObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	if setting.Runtime.Pool == nil {
		return nil, errors.New("七牛云 Kodo 出站连接池未配置")
	}
	signedURL, err := signedQiniuS3ObjectURL(ctx, setting, objectKey, objectURLSigning{ExpiresAt: time.Now().Add(setting.Runtime.AccessURLTTL)})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
	if err != nil {
		return nil, err
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	httpClient := setting.Runtime.Pool.OutboundHTTPClient(setting.Runtime.TransferTimeout)
	if httpClient == nil {
		return nil, errors.New("七牛云 Kodo 出站客户端不可用")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("七牛云 Kodo 读取失败：%w", err)
	}
	if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		defer resp.Body.Close()
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("七牛云 Kodo 读取失败：%s %s", resp.Status, strings.TrimSpace(string(detail)))
	}
	return &ObjectStream{Body: resp.Body, ETag: resp.Header.Get("ETag"), StatusCode: resp.StatusCode, ContentLength: resp.ContentLength, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: kernel.FirstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes"), MimeType: resp.Header.Get("Content-Type")}, nil
}

const maxSigV4PresignTTL = 7 * 24 * time.Hour

func sigV4PresignTTL(signedAt, expiresAt time.Time) time.Duration {
	ttl := expiresAt.Sub(signedAt)
	if ttl > maxSigV4PresignTTL {
		return maxSigV4PresignTTL
	}
	return ttl
}

func signedQiniuS3ObjectURL(ctx context.Context, setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	setting = NormalizeSettings(setting)
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return "", errors.New("七牛云 Kodo 访问密钥不可用")
	}
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return "", errors.New("七牛云 Kodo 对象路径为空")
	}
	region := qiniuS3Region(setting)
	if region == "" {
		return "", errors.New("七牛云 Kodo S3 Region 不可用")
	}
	baseURL, err := qiniuS3BaseURL(setting, region)
	if err != nil {
		return "", err
	}
	baseURL.Path = "/" + objectKey
	if !signing.ExpiresAt.After(time.Now()) {
		return "", errors.New("七牛云 Kodo S3 签名有效期必须晚于当前时间")
	}
	query := baseURL.Query()
	if signing.CacheControl != "" {
		query.Set("response-cache-control", signing.CacheControl)
	}
	if signing.ContentDisposition != "" {
		query.Set("response-content-disposition", signing.ContentDisposition)
	}
	signedAt := signingTime(signing.SignedAt)
	ttl := sigV4PresignTTL(signedAt, signing.ExpiresAt)
	if ttl <= 0 {
		return "", errors.New("七牛云 Kodo S3 签名有效期无效")
	}
	query.Set("X-Amz-Expires", strconv.FormatInt(int64(ttl/time.Second), 10))
	baseURL.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL.String(), nil)
	if err != nil {
		return "", err
	}
	signer := awsv4.NewSigner()
	signed, _, err := signer.PresignHTTP(ctx, aws.Credentials{
		AccessKeyID: setting.AccessKeyID, SecretAccessKey: setting.AccessKeySecret,
	}, req, "UNSIGNED-PAYLOAD", "s3", region, signedAt)
	if err != nil {
		return "", fmt.Errorf("七牛云 Kodo S3 签名失败：%w", err)
	}
	return signed, nil
}

func qiniuS3BaseURL(setting Settings, region string) (*url.URL, error) {
	endpoint := strings.TrimSpace(setting.Endpoint)
	if endpoint == "" {
		return &url.URL{Scheme: "https", Host: setting.Bucket + ".s3." + region + ".qiniucs.com"}, nil
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, errors.New("七牛云 Kodo Endpoint 无效")
	}
	if parsed.Path != "" && strings.Trim(parsed.Path, "/") != "" {
		return nil, errors.New("七牛云 Kodo Endpoint 必须是服务根 URL")
	}
	host := parsed.Host
	bucketPrefix := strings.ToLower(setting.Bucket) + "."
	if !strings.HasPrefix(strings.ToLower(host), bucketPrefix) {
		host = setting.Bucket + "." + host
	}
	return &url.URL{Scheme: parsed.Scheme, Host: host}, nil
}

func qiniuRegionForSetting(setting Settings) *qiniuStorage.Region {
	return qiniuRegion(qiniuS3Region(setting))
}

func qiniuS3Region(setting Settings) string {
	region := strings.ToLower(strings.TrimSpace(setting.Region))
	if region == "" {
		endpoint := strings.ToLower(setting.Endpoint)
		for _, candidate := range []string{"z0", "z1", "z2", "na0", "as0", "cn-east-1", "cn-north-1", "cn-south-1", "us-north-1", "ap-southeast-1", "cn-east-2"} {
			if strings.Contains(endpoint, candidate) {
				region = candidate
				break
			}
		}
	}
	switch region {
	case "", "z0", "cn-east-1":
		return "cn-east-1"
	case "z1", "cn-north-1":
		return "cn-north-1"
	case "z2", "cn-south-1":
		return "cn-south-1"
	case "na0", "us-north-1":
		return "us-north-1"
	case "as0", "ap-southeast-1":
		return "ap-southeast-1"
	case "cn-east-2", "zhejiang2":
		return "cn-east-2"
	default:
		return ""
	}
}

func qiniuRegion(region string) *qiniuStorage.Region {
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "z1", "cn-north-1":
		return &qiniuStorage.ZoneHuabei
	case "z2", "cn-south-1":
		return &qiniuStorage.ZoneHuanan
	case "na0", "us-north-1":
		return &qiniuStorage.ZoneBeimei
	case "as0", "ap-southeast-1":
		return &qiniuStorage.ZoneXinjiapo
	case "cn-east-2", "zhejiang2":
		return &qiniuStorage.ZoneHuadongZheJiang2
	default:
		return &qiniuStorage.ZoneHuadong
	}
}

func deleteQiniuObject(ctx context.Context, setting Settings, objectKey string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return errors.New("七牛云 Kodo 访问密钥不可用")
	}
	if setting.Bucket == "" || strings.TrimSpace(objectKey) == "" {
		return errors.New("七牛云 Kodo Bucket 或对象路径为空")
	}
	httpClient, err := qiniuHTTPClient(setting)
	if err != nil {
		return err
	}
	mac := qiniuAuth.New(setting.AccessKeyID, setting.AccessKeySecret)
	config := &qiniuStorage.Config{Region: qiniuRegionForSetting(setting), UseHTTPS: !strings.HasPrefix(strings.ToLower(setting.Endpoint), "http://")}
	manager := qiniuStorage.NewBucketManagerEx(mac, config, httpClient)
	key := strings.TrimLeft(objectKey, "/")
	if err := runWithContext(ctx, func() error { return manager.Delete(setting.Bucket, key) }); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such") || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil
		}
		return fmt.Errorf("删除七牛云 Kodo 对象失败：%w", err)
	}
	return nil
}

func measureQiniuBucket(ctx context.Context, setting Settings) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return 0, errors.New("七牛云 Kodo 访问密钥不可用")
	}
	httpClient, err := qiniuHTTPClient(setting)
	if err != nil {
		return 0, err
	}
	mac := qiniuAuth.New(setting.AccessKeyID, setting.AccessKeySecret)
	config := &qiniuStorage.Config{Region: qiniuRegionForSetting(setting), UseHTTPS: !strings.HasPrefix(strings.ToLower(setting.Endpoint), "http://")}
	manager := qiniuStorage.NewBucketManagerEx(mac, config, httpClient)
	var marker string
	var total int64
	for {
		ret, hasNext, listErr := manager.ListFilesWithContext(ctx, setting.Bucket,
			qiniuStorage.ListInputOptionsMarker(marker),
			qiniuStorage.ListInputOptionsLimit(1000),
		)
		if listErr != nil {
			return 0, fmt.Errorf("七牛云 Kodo 容量统计失败：%w", listErr)
		}
		entries := []qiniuStorage.ListItem{}
		nextMarker := ""
		if ret != nil {
			entries = ret.Items
			nextMarker = ret.Marker
		}
		for _, item := range entries {
			total += item.Fsize
		}
		if !hasNext || strings.TrimSpace(nextMarker) == "" {
			return total, nil
		}
		marker = nextMarker
	}
}
