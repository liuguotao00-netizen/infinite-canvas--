package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos/enum"

	"mfncanvas/internal/platform/kernel"
)

// 火山引擎 TOS 使用官方 ve-tos-golang-sdk 直连原生 TOS Endpoint（tos-<region>.<domain>）；
// 历史 s3 兼容域名保留原样并在校验阶段拒绝，不再自动归一化。
var volcengineTOSHostPattern = regexp.MustCompile(`^(?:([a-z0-9][a-z0-9-]*)\.)?tos-([a-z0-9-]+)\.(volces\.com|ivolces\.com)$`)

var volcengineTOSRegionPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)

func parseVolcengineTOSHost(hostname string) (bucket, region, domain string, ok bool) {
	match := volcengineTOSHostPattern.FindStringSubmatch(strings.TrimSuffix(strings.ToLower(hostname), "."))
	if match == nil || strings.HasPrefix(match[2], "s3-") {
		// tos-s3-<region> 是旧 S3 兼容域名，不属于官方原生 TOS Endpoint。
		return "", "", "", false
	}
	return match[1], match[2], match[3], true
}

func validVolcengineTOSRegion(region string) bool {
	region = strings.ToLower(strings.TrimSpace(region))
	return region != "" && !strings.HasPrefix(region, "s3-") && volcengineTOSRegionPattern.MatchString(region)
}

func volcengineTOSEndpoint(region string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	if !validVolcengineTOSRegion(region) {
		return ""
	}
	return "https://tos-" + region + ".volces.com"
}

func NormalizeVolcengineTOSLocation(region, endpoint, bucket string) (string, string) {
	region = strings.ToLower(strings.TrimSpace(region))
	if endpoint == "" {
		return region, volcengineTOSEndpoint(region)
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return region, endpoint
	}
	hostBucket, hostRegion, domain, ok := parseVolcengineTOSHost(parsed.Hostname())
	if !ok || (hostBucket != "" && hostBucket != strings.ToLower(strings.TrimSpace(bucket))) {
		return region, strings.TrimRight(endpoint, "/")
	}
	if region == "" {
		region = hostRegion
	}
	hostname := "tos-" + hostRegion + "." + domain
	if port := parsed.Port(); port != "" {
		hostname = net.JoinHostPort(hostname, port)
	}
	parsed.Host = hostname
	return region, strings.TrimRight(parsed.String(), "/")
}

func ValidateVolcengineTOSLocation(region, endpoint string) error {
	region = strings.ToLower(strings.TrimSpace(region))
	if region != "" && !validVolcengineTOSRegion(region) {
		return kernel.BadRequest("火山引擎 TOS Region 格式不正确，例如 cn-beijing")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" {
		return kernel.BadRequest("火山引擎 TOS Endpoint 格式不正确")
	}
	hostBucket, hostRegion, _, official := parseVolcengineTOSHost(parsed.Hostname())
	if !official {
		return kernel.BadRequest("火山引擎 TOS 仅支持官方 Endpoint（tos-<地域>.volces.com），其他服务请选择 S3 兼容存储")
	}
	if hostBucket != "" {
		return kernel.BadRequest("火山引擎 TOS Endpoint 中的 Bucket 与配置不一致")
	}
	if region == "" {
		return kernel.BadRequest("请填写火山引擎 TOS Region")
	}
	if hostRegion != region {
		return kernel.BadRequest("火山引擎 TOS Region 与 Endpoint 地域不一致")
	}
	return nil
}

func volcengineTOSInternalEndpoint(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	_, _, domain, ok := parseVolcengineTOSHost(parsed.Hostname())
	return ok && domain == "ivolces.com"
}

type tosDriver struct{ setting Settings }

func (d tosDriver) Put(ctx context.Context, objectKey, mimeType string, size int64, body io.Reader) (string, error) {
	return putVolcengineTOSObject(ctx, d.setting, objectKey, mimeType, size, body)
}
func (d tosDriver) Get(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return getVolcengineTOSObjectRange(ctx, d.setting, objectKey, rangeHeader)
}
func (d tosDriver) Head(ctx context.Context, objectKey, rangeHeader string) (*ObjectStream, error) {
	return headVolcengineTOSObject(ctx, d.setting, objectKey, rangeHeader)
}
func (d tosDriver) Delete(ctx context.Context, objectKey string) error {
	return deleteVolcengineTOSObject(ctx, d.setting, objectKey)
}
func (d tosDriver) Measure(ctx context.Context) (int64, error) {
	return measureVolcengineTOSBucket(ctx, d.setting)
}
func (d tosDriver) SignURL(ctx context.Context, objectKey string, options SignedURLOptions) (string, error) {
	return signedVolcengineTOSObjectURL(ctx, d.setting, objectKey, options.signing())
}

func newVolcengineTOSClient(setting Settings) (*tos.ClientV2, error) {
	setting = NormalizeSettings(setting)
	if strings.TrimSpace(setting.AccessKeyID) == "" || strings.TrimSpace(setting.AccessKeySecret) == "" {
		return nil, errors.New("火山引擎 TOS 访问密钥不可用")
	}
	if strings.TrimSpace(setting.Endpoint) == "" {
		return nil, errors.New("火山引擎 TOS Endpoint 不能为空")
	}
	if strings.TrimSpace(setting.Bucket) == "" {
		return nil, errors.New("火山引擎 TOS Bucket 不能为空")
	}
	credentials := tos.NewStaticCredentials(setting.AccessKeyID, setting.AccessKeySecret)
	if setting.SessionToken != "" {
		credentials.WithSecurityToken(setting.SessionToken)
	}
	options := []tos.ClientOption{
		tos.WithCredentials(credentials),
		tos.WithRegion(setting.Region),
		tos.WithSocketTimeout(setting.Runtime.TransferTimeout, setting.Runtime.TransferTimeout),
	}
	if setting.Runtime.Pool == nil {
		return nil, errors.New("火山引擎 TOS 出站连接池未配置")
	}
	httpClient := setting.Runtime.Pool.OutboundHTTPClient(setting.Runtime.TransferTimeout)
	if httpClient == nil || httpClient.Transport == nil {
		return nil, errors.New("火山引擎 TOS 出站客户端不可用")
	}
	// 完整透传受控出站客户端的 Transport、Timeout 与 CheckRedirect，并关闭 SDK 层自动重定向，
	// 避免仅传 HTTPTransport 时丢失逐跳 SSRF 重定向拦截。
	tosHTTPClient := *httpClient
	if tosHTTPClient.CheckRedirect == nil {
		tosHTTPClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return errors.New("火山引擎 TOS 不允许重定向")
		}
	}
	options = append(options,
		tos.WithFollowRedirectTimes(0),
		tos.WithTransport(tos.NewDefaultTransportWithClient(tosHTTPClient)),
	)
	client, err := tos.NewClientV2(setting.Endpoint, options...)
	if err != nil {
		return nil, fmt.Errorf("创建火山引擎 TOS 客户端失败：%w", err)
	}
	return client, nil
}

func putVolcengineTOSObject(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	client, err := newVolcengineTOSClient(setting)
	if err != nil {
		return "", err
	}
	setting = NormalizeSettings(setting)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", errors.New("火山引擎 TOS 对象路径为空")
	}
	input := &tos.PutObjectV2Input{
		PutObjectBasicInput: tos.PutObjectBasicInput{
			Bucket: setting.Bucket, Key: key, ContentType: mimeType, ContentLength: size,
		},
		Content: body,
	}
	output, err := client.PutObjectV2(ctx, input)
	if err != nil {
		return "", fmt.Errorf("火山引擎 TOS 写入失败：%w", err)
	}
	return strings.Trim(output.ETag, `"`), nil
}

func getVolcengineTOSObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, err := newVolcengineTOSClient(setting)
	if err != nil {
		return nil, err
	}
	setting = NormalizeSettings(setting)
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return nil, errors.New("火山引擎 TOS 对象路径为空")
	}
	input := &tos.GetObjectV2Input{Bucket: setting.Bucket, Key: key}
	if rangeHeader = strings.TrimSpace(rangeHeader); rangeHeader != "" {
		input.Range = rangeHeader
	}
	output, err := client.GetObjectV2(ctx, input)
	if err != nil {
		if tos.StatusCode(err) == 416 {
			return &ObjectStream{Body: http.NoBody, StatusCode: 416}, nil
		}
		return nil, fmt.Errorf("火山引擎 TOS 读取失败：%w", err)
	}
	status := 200
	if strings.TrimSpace(output.ContentRange) != "" {
		status = 206
	}
	return &ObjectStream{
		Body: output.Content, ETag: strings.Trim(output.ETag, `"`), StatusCode: status,
		ContentLength: output.ContentLength, ContentRange: output.ContentRange,
		AcceptRanges: "bytes", MimeType: output.ContentType,
	}, nil
}

func headVolcengineTOSObject(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	client, err := newVolcengineTOSClient(setting)
	if err != nil {
		return nil, err
	}
	setting = NormalizeSettings(setting)
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return nil, errors.New("火山引擎 TOS 对象路径为空")
	}
	output, err := client.HeadObjectV2(ctx, &tos.HeadObjectV2Input{Bucket: setting.Bucket, Key: key})
	if err != nil {
		return nil, fmt.Errorf("火山引擎 TOS 元信息读取失败：%w", err)
	}
	return applyHeadRange(&ObjectStream{
		Body:          http.NoBody,
		ETag:          strings.Trim(output.ETag, `"`),
		StatusCode:    http.StatusOK,
		ContentLength: output.ContentLength,
		AcceptRanges:  "bytes",
		MimeType:      output.ContentType,
	}, rangeHeader), nil
}

func deleteVolcengineTOSObject(ctx context.Context, setting Settings, objectKey string) error {
	client, err := newVolcengineTOSClient(setting)
	if err != nil {
		return err
	}
	setting = NormalizeSettings(setting)
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return errors.New("火山引擎 TOS 对象路径为空")
	}
	if _, err := client.DeleteObjectV2(ctx, &tos.DeleteObjectV2Input{Bucket: setting.Bucket, Key: key}); err != nil {
		if tos.StatusCode(err) == 404 || strings.EqualFold(tos.Code(err), "NoSuchKey") {
			return nil
		}
		return fmt.Errorf("删除火山引擎 TOS 对象失败：%w", err)
	}
	return nil
}

func measureVolcengineTOSBucket(ctx context.Context, setting Settings) (int64, error) {
	client, err := newVolcengineTOSClient(setting)
	if err != nil {
		return 0, err
	}
	setting = NormalizeSettings(setting)
	var marker string
	var total int64
	for {
		input := &tos.ListObjectsV2Input{Bucket: setting.Bucket, ListObjectsInput: tos.ListObjectsInput{MaxKeys: 1000, Marker: marker}}
		output, err := client.ListObjectsV2(ctx, input)
		if err != nil {
			return 0, fmt.Errorf("火山引擎 TOS 容量统计失败：%w", err)
		}
		for _, item := range output.Contents {
			total += item.Size
		}
		if !output.IsTruncated || strings.TrimSpace(output.NextMarker) == "" {
			return total, nil
		}
		if output.NextMarker == marker {
			return total, nil
		}
		marker = output.NextMarker
	}
}

func signedVolcengineTOSObjectURL(ctx context.Context, setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	now := time.Now().UTC()
	if !signing.ExpiresAt.After(now) {
		return "", errors.New("火山引擎 TOS 签名有效期必须晚于当前时间")
	}
	client, err := newVolcengineTOSClient(setting)
	if err != nil {
		return "", err
	}
	setting = NormalizeSettings(setting)
	key := strings.TrimLeft(strings.TrimSpace(objectKey), "/")
	if key == "" {
		return "", errors.New("火山引擎 TOS 对象路径为空")
	}
	// 使用 Unix 秒差对齐 ExpiresAt，消除 Sub().Seconds() 小数截断导致的 1 秒抖动。
	ttl := signing.ExpiresAt.Unix() - now.Unix()
	if ttl <= 0 {
		ttl = 1
	}
	query := map[string]string{}
	if signing.CacheControl != "" {
		query["response-cache-control"] = signing.CacheControl
	}
	if signing.ContentDisposition != "" {
		query["response-content-disposition"] = signing.ContentDisposition
	}
	output, err := client.PreSignedURL(&tos.PreSignedURLInput{
		HTTPMethod: enum.HttpMethodGet, Bucket: setting.Bucket, Key: key, Expires: ttl, Query: query,
	})
	if err != nil {
		return "", fmt.Errorf("火山引擎 TOS 下载地址签名失败：%w", err)
	}
	_ = ctx
	return output.SignedUrl, nil
}
