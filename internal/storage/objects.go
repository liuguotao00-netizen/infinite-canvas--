package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/outbound"

	"github.com/aws/aws-sdk-go/aws/credentials"
	awsv4 "github.com/aws/aws-sdk-go/aws/signer/v4"
	qiniuAuth "github.com/qiniu/go-sdk/v7/auth"
	qiniuStorage "github.com/qiniu/go-sdk/v7/storage"
	cos "github.com/tencentyun/cos-go-sdk-v5"
)

type ObjectStream struct {
	Body          io.ReadCloser
	StatusCode    int
	ETag          string
	ContentLength int64
	ContentRange  string
	AcceptRanges  string
}

func PutObject(setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	return putObjectContext(context.Background(), setting, objectKey, mimeType, size, body)
}

func putObjectContext(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	setting = NormalizeSettings(setting)
	if setting.Provider == ProviderTencent {
		return putCOSObject(ctx, setting, objectKey, mimeType, size, body)
	}
	if setting.Provider == ProviderQiniu {
		return putQiniuObject(ctx, setting, objectKey, mimeType, size, body)
	}
	if usesS3Protocol(setting.Provider) {
		return putS3Object(ctx, setting, objectKey, mimeType, size, body)
	}
	return putAliyunOSSObject(ctx, setting, objectKey, mimeType, size, body)
}

func GetObjectRange(setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	return getObjectRangeContext(context.Background(), setting, objectKey, rangeHeader)
}

func getObjectRangeContext(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	setting = NormalizeSettings(setting)
	if usesS3Protocol(setting.Provider) {
		return getS3ObjectRange(ctx, setting, objectKey, rangeHeader)
	}
	if setting.Provider == ProviderTencent {
		return getCOSObjectRange(ctx, setting, objectKey, rangeHeader)
	}
	if setting.Provider == ProviderQiniu {
		return getQiniuObjectRange(ctx, setting, objectKey, rangeHeader)
	}
	return getAliyunOSSObjectRange(ctx, setting, objectKey, rangeHeader)
}

func DeleteObject(setting Settings, objectKey string) error {
	setting = NormalizeSettings(setting)
	switch setting.Provider {
	case ProviderTencent:
		return deleteTencentCOSObject(setting, objectKey)
	case ProviderQiniu:
		return deleteQiniuObject(setting, objectKey)
	case ProviderAliyun:
		return deleteAliyunOSSObject(setting, objectKey)
	default:
		return deleteS3Object(setting, objectKey)
	}
}

func MeasureBucket(setting Settings) (int64, error) {
	setting = NormalizeSettings(setting)
	switch setting.Provider {
	case ProviderTencent:
		return measureCOSBucket(setting)
	case ProviderQiniu:
		return measureQiniuBucket(setting)
	case ProviderAliyun:
		return measureAliyunBucket(setting)
	default:
		return measureS3Bucket(setting)
	}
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
	if usesS3Protocol(setting.Provider) {
		return signedS3ObjectURL(setting, objectKey, signing)
	}
	if setting.Provider == ProviderQiniu {
		return signedQiniuS3ObjectURL(setting, objectKey, signing)
	}
	if setting.Provider == ProviderTencent {
		return signedCOSObjectURL(setting, objectKey, signing)
	}
	return signedAliyunOSSObjectURL(setting, objectKey, signing)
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

// ---- 阿里云 OSS（V1 签名） ----

func putAliyunOSSObject(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	req, err := newOSSRequest(http.MethodPut, setting, objectKey, mimeType, body)
	if err != nil {
		return "", err
	}
	req = req.WithContext(ctx)
	if size >= 0 {
		req.ContentLength = size
	}
	resp, err := outbound.OutboundHTTPClient(setting.Runtime.TransferTimeout).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", newHTTPStatusError(setting.Provider, resp, detail)
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func getAliyunOSSObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	req, err := newOSSRequest(http.MethodGet, setting, objectKey, "", nil)
	if err != nil {
		return nil, err
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := outbound.OutboundHTTPClient(setting.Runtime.TransferTimeout).Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		defer resp.Body.Close()
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("OSS 读取失败：%s %s", resp.Status, strings.TrimSpace(string(detail)))
	}
	return &ObjectStream{Body: resp.Body, ETag: resp.Header.Get("ETag"), StatusCode: resp.StatusCode, ContentLength: resp.ContentLength, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: firstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes")}, nil
}

func signedAliyunOSSObjectURL(setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	if !signing.ExpiresAt.After(time.Now()) {
		return "", errors.New("OSS 签名有效期必须晚于当前时间")
	}
	baseURL, err := ossBucketBaseURL(setting)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(setting.AccessKeyID) == "" || strings.TrimSpace(setting.AccessKeySecret) == "" {
		return "", errors.New("OSS 访问密钥不可用")
	}
	objectKey = strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if objectKey == "" {
		return "", errors.New("OSS 对象路径为空")
	}
	baseURL.Path = strings.TrimRight(baseURL.Path, "/") + "/" + objectKey
	expires := strconv.FormatInt(signing.ExpiresAt.UTC().Unix(), 10)
	canonicalResource := "/" + setting.Bucket + "/" + objectKey
	query := baseURL.Query()
	overrides := make([]string, 0, 2)
	if signing.CacheControl != "" {
		query.Set("response-cache-control", signing.CacheControl)
		overrides = append(overrides, "response-cache-control="+signing.CacheControl)
	}
	if signing.ContentDisposition != "" {
		query.Set("response-content-disposition", signing.ContentDisposition)
		overrides = append(overrides, "response-content-disposition="+signing.ContentDisposition)
	}
	if len(overrides) > 0 {
		canonicalResource += "?" + strings.Join(overrides, "&")
	}
	stringToSign := strings.Join([]string{http.MethodGet, "", "", expires, canonicalResource}, "\n")
	mac := hmac.New(sha1.New, []byte(setting.AccessKeySecret))
	_, _ = mac.Write([]byte(stringToSign))
	query.Set("OSSAccessKeyId", setting.AccessKeyID)
	query.Set("Expires", expires)
	query.Set("Signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	baseURL.RawQuery = query.Encode()
	return baseURL.String(), nil
}

func deleteAliyunOSSObject(setting Settings, objectKey string) error {
	req, err := newOSSRequest(http.MethodDelete, setting, objectKey, "", nil)
	if err != nil {
		return err
	}
	resp, err := outbound.OutboundHTTPClient(setting.Runtime.TransferTimeout).Do(req)
	if err != nil {
		return fmt.Errorf("删除阿里云 OSS 对象失败：%w", err)
	}
	defer resp.Body.Close()
	if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusNotFound {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("删除阿里云 OSS 对象失败：%s %s", resp.Status, strings.TrimSpace(string(detail)))
	}
	return nil
}

func measureAliyunBucket(setting Settings) (int64, error) {
	var token string
	var total int64
	for {
		req, err := newAliyunListRequest(setting, token)
		if err != nil {
			return 0, err
		}
		resp, err := outbound.OutboundHTTPClient(setting.Runtime.TransferTimeout).Do(req)
		if err != nil {
			return 0, err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return 0, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return 0, fmt.Errorf("阿里云 OSS 容量统计失败：%s %s", resp.Status, strings.TrimSpace(string(body)))
		}
		var result struct {
			IsTruncated           bool   `xml:"IsTruncated"`
			NextContinuationToken string `xml:"NextContinuationToken"`
			Contents              []struct {
				Size int64 `xml:"Size"`
			} `xml:"Contents"`
		}
		if err := xml.Unmarshal(body, &result); err != nil {
			return 0, err
		}
		for _, item := range result.Contents {
			total += item.Size
		}
		if !result.IsTruncated || strings.TrimSpace(result.NextContinuationToken) == "" {
			return total, nil
		}
		token = result.NextContinuationToken
	}
}

func newAliyunListRequest(setting Settings, token string) (*http.Request, error) {
	baseURL, err := ossBucketBaseURL(setting)
	if err != nil {
		return nil, err
	}
	baseURL.Path = "/"
	query := baseURL.Query()
	query.Set("list-type", "2")
	query.Set("max-keys", "1000")
	canonicalResource := "/" + setting.Bucket + "/"
	if token != "" {
		query.Set("continuation-token", token)
		canonicalResource += "?continuation-token=" + token
	}
	baseURL.RawQuery = query.Encode()
	req, err := http.NewRequest(http.MethodGet, baseURL.String(), nil)
	if err != nil {
		return nil, err
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	stringToSign := strings.Join([]string{http.MethodGet, "", "", date, canonicalResource}, "\n")
	mac := hmac.New(sha1.New, []byte(setting.AccessKeySecret))
	_, _ = mac.Write([]byte(stringToSign))
	req.Header.Set("Authorization", "OSS "+setting.AccessKeyID+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return req, nil
}

func newOSSRequest(method string, setting Settings, objectKey string, contentType string, body io.Reader) (*http.Request, error) {
	baseURL, err := ossBucketBaseURL(setting)
	if err != nil {
		return nil, err
	}
	baseURL.Path = strings.TrimRight(baseURL.Path, "/") + "/" + strings.TrimLeft(objectKey, "/")
	var reqBody io.Reader
	if body != nil {
		reqBody = io.NopCloser(body)
	}
	req, err := http.NewRequest(method, baseURL.String(), reqBody)
	if err != nil {
		return nil, err
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	stringToSign := strings.Join([]string{method, "", contentType, date, "/" + setting.Bucket + "/" + objectKey}, "\n")
	mac := hmac.New(sha1.New, []byte(setting.AccessKeySecret))
	_, _ = mac.Write([]byte(stringToSign))
	req.Header.Set("Authorization", "OSS "+setting.AccessKeyID+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return req, nil
}

func ossBucketBaseURL(setting Settings) (*url.URL, error) {
	endpoint := strings.TrimRight(setting.Endpoint, "/")
	if endpoint == "" {
		return nil, errors.New("OSS Endpoint 为空")
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	if parsed.Host == "" {
		return nil, errors.New("OSS Endpoint 格式不正确")
	}
	host := parsed.Hostname()
	if host != "localhost" && net.ParseIP(host) == nil && !strings.HasPrefix(strings.ToLower(parsed.Host), strings.ToLower(setting.Bucket)+".") {
		parsed.Host = setting.Bucket + "." + parsed.Host
	}
	return parsed, nil
}

// ---- 腾讯云 COS ----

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
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: resp.StatusCode, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: firstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes")}, nil
		}
		return nil, fmt.Errorf("COS 读取失败：%w", err)
	}
	return &ObjectStream{Body: resp.Body, ETag: resp.Header.Get("ETag"), StatusCode: resp.StatusCode, ContentLength: resp.ContentLength, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: firstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes")}, nil
}

func signedCOSObjectURL(setting Settings, objectKey string, signing objectURLSigning) (string, error) {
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
	signedURL, err := client.Object.GetPresignedURL(context.Background(), http.MethodGet, objectKey, setting.AccessKeyID, setting.AccessKeySecret, signing.ExpiresAt.Sub(signedAt), options)
	if err != nil {
		return "", err
	}
	return signedURL.String(), nil
}

func deleteTencentCOSObject(setting Settings, objectKey string) error {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return err
	}
	resp, err := client.Object.Delete(context.Background(), objectKey)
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

func measureCOSBucket(setting Settings) (int64, error) {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return 0, err
	}
	var marker string
	var total int64
	for {
		result, _, err := client.Bucket.Get(context.Background(), &cos.BucketGetOptions{Marker: marker, MaxKeys: 1000})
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
	httpClient := outbound.OutboundHTTPClient(timeout)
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

func putQiniuObject(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return "", errors.New("七牛云 Kodo 访问密钥不可用")
	}
	if setting.Bucket == "" || objectKey == "" {
		return "", errors.New("七牛云 Kodo Bucket 或对象路径为空")
	}
	config := qiniuStorage.NewConfig()
	config.Region = qiniuRegionForSetting(setting)
	if strings.TrimSpace(setting.Endpoint) != "" {
		config.UpHost = strings.TrimRight(setting.Endpoint, "/")
	}
	uploader := qiniuStorage.NewFormUploader(config)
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
	signedURL, err := signedQiniuS3ObjectURL(setting, objectKey, objectURLSigning{ExpiresAt: time.Now().Add(setting.Runtime.AccessURLTTL)})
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
	resp, err := outbound.OutboundHTTPClient(setting.Runtime.TransferTimeout).Do(req)
	if err != nil {
		return nil, fmt.Errorf("七牛云 Kodo 读取失败：%w", err)
	}
	if (resp.StatusCode < 200 || resp.StatusCode >= 300) && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		defer resp.Body.Close()
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("七牛云 Kodo 读取失败：%s %s", resp.Status, strings.TrimSpace(string(detail)))
	}
	return &ObjectStream{Body: resp.Body, ETag: resp.Header.Get("ETag"), StatusCode: resp.StatusCode, ContentLength: resp.ContentLength, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: firstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes")}, nil
}

const maxSigV4PresignTTL = 7 * 24 * time.Hour

func sigV4PresignTTL(signedAt, expiresAt time.Time) time.Duration {
	ttl := expiresAt.Sub(signedAt)
	if ttl > maxSigV4PresignTTL {
		return maxSigV4PresignTTL
	}
	return ttl
}

func signedQiniuS3ObjectURL(setting Settings, objectKey string, signing objectURLSigning) (string, error) {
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
	baseURL.RawQuery = query.Encode()
	req, err := http.NewRequest(http.MethodGet, baseURL.String(), nil)
	if err != nil {
		return "", err
	}
	signer := awsv4.NewSigner(credentials.NewStaticCredentials(setting.AccessKeyID, setting.AccessKeySecret, ""))
	signedAt := signingTime(signing.SignedAt)
	if _, err := signer.Presign(req, nil, "s3", region, sigV4PresignTTL(signedAt, signing.ExpiresAt), signedAt); err != nil {
		return "", fmt.Errorf("七牛云 Kodo S3 签名失败：%w", err)
	}
	return req.URL.String(), nil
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

func deleteQiniuObject(setting Settings, objectKey string) error {
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return errors.New("七牛云 Kodo 访问密钥不可用")
	}
	if setting.Bucket == "" || strings.TrimSpace(objectKey) == "" {
		return errors.New("七牛云 Kodo Bucket 或对象路径为空")
	}
	mac := qiniuAuth.New(setting.AccessKeyID, setting.AccessKeySecret)
	manager := qiniuStorage.NewBucketManager(mac, &qiniuStorage.Config{Region: qiniuRegionForSetting(setting), UseHTTPS: !strings.HasPrefix(strings.ToLower(setting.Endpoint), "http://")})
	if err := manager.Delete(setting.Bucket, strings.TrimLeft(objectKey, "/")); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such") || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil
		}
		return fmt.Errorf("删除七牛云 Kodo 对象失败：%w", err)
	}
	return nil
}

func measureQiniuBucket(setting Settings) (int64, error) {
	if setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return 0, errors.New("七牛云 Kodo 访问密钥不可用")
	}
	mac := qiniuAuth.New(setting.AccessKeyID, setting.AccessKeySecret)
	manager := qiniuStorage.NewBucketManager(mac, &qiniuStorage.Config{Region: qiniuRegionForSetting(setting), UseHTTPS: !strings.HasPrefix(strings.ToLower(setting.Endpoint), "http://")})
	var marker string
	var total int64
	for {
		entries, _, nextMarker, hasNext, err := manager.ListFiles(setting.Bucket, "", "", marker, 1000)
		if err != nil {
			return 0, fmt.Errorf("七牛云 Kodo 容量统计失败：%w", err)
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
