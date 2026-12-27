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
	"strings"
	"time"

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
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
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
			if resp.Body != nil {
				_ = resp.Body.Close()
			}
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: resp.StatusCode, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: kernel.FirstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes")}, nil
		}
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, fmt.Errorf("COS 读取失败：%w", err)
	}
	return &ObjectStream{Body: resp.Body, ETag: resp.Header.Get("ETag"), StatusCode: resp.StatusCode, ContentLength: resp.ContentLength, ContentRange: resp.Header.Get("Content-Range"), AcceptRanges: kernel.FirstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes"), MimeType: resp.Header.Get("Content-Type")}, nil
}

func headCOSObject(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, err := newCOSClient(setting, setting.Runtime.TransferTimeout)
	if err != nil {
		return nil, err
	}
	resp, err := client.Object.Head(ctx, objectKey, nil)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("COS 元信息读取失败：%w", err)
	}
	return applyHeadRange(&ObjectStream{
		Body:          http.NoBody,
		ETag:          strings.Trim(resp.Header.Get("ETag"), `"`),
		StatusCode:    http.StatusOK,
		ContentLength: resp.ContentLength,
		AcceptRanges:  kernel.FirstNonEmpty(resp.Header.Get("Accept-Ranges"), "bytes"),
		MimeType:      resp.Header.Get("Content-Type"),
	}, rangeHeader), nil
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
	if setting.SessionToken != "" {
		query.Set("x-cos-security-token", setting.SessionToken)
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
	httpClient.Transport = &cos.AuthorizationTransport{
		SecretID:     setting.AccessKeyID,
		SecretKey:    setting.AccessKeySecret,
		SessionToken: setting.SessionToken,
		Transport:    httpClient.Transport,
	}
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
