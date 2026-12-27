package storage

import (
	"context"
	"errors"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateStorageEndpoint(t *testing.T) {
	if _, err := ValidateStorageEndpoint("https://s3.us-east-1.amazonaws.com"); err != nil {
		t.Fatalf("public https endpoint should pass: %v", err)
	}
	for _, bad := range []string{
		"https://user:pass@s3.example.com",
		"https://s3.example.com/bucket",
		"https://s3.example.com?x=1",
		"https://s3.example.com#frag",
		"http://s3.example.com",
	} {
		if _, err := ValidateStorageEndpoint(bad); err == nil {
			t.Fatalf("endpoint %q should be rejected", bad)
		}
	}
}

func TestVolcengineTOSLocation(t *testing.T) {
	region, endpoint := NormalizeVolcengineTOSLocation("cn-beijing", "https://tos-cn-beijing.volces.com", "bucket")
	if region != "cn-beijing" || endpoint != "https://tos-cn-beijing.volces.com" {
		t.Fatalf("normalized = %s %s", region, endpoint)
	}
	if err := ValidateVolcengineTOSLocation("cn-beijing", endpoint); err != nil {
		t.Fatalf("official endpoint should pass: %v", err)
	}
	if err := ValidateVolcengineTOSLocation("cn-shanghai", endpoint); err == nil {
		t.Fatal("region mismatch should be rejected")
	}
	if err := ValidateVolcengineTOSLocation("cn-beijing", "https://s3.example.com"); err == nil {
		t.Fatal("non-official endpoint should be rejected")
	}
}

func TestAllowedProviderAndPreset(t *testing.T) {
	if !SupportedProvider("aliyun") || !SupportedProvider("tencent") || !SupportedProvider("qiniu") || !SupportedProvider("volcengine") || !SupportedProvider("s3") {
		t.Fatal("known providers should be supported")
	}
	if SupportedProvider("webdav") {
		t.Fatal("unknown provider should be rejected")
	}
	if !SupportedS3Preset("rustfs") || SupportedS3Preset("minio") {
		t.Fatal("s3 preset whitelist mismatch")
	}
}

func TestPublicOrigin(t *testing.T) {
	if !PublicOrigin(Settings{Provider: ProviderS3, Endpoint: "https://s3.us-east-1.amazonaws.com"}) {
		t.Fatal("public s3 endpoint should be browser reachable")
	}
	if PublicOrigin(Settings{Provider: ProviderS3, Endpoint: "http://127.0.0.1:9000"}) {
		t.Fatal("http endpoint is not public origin")
	}
	if PublicOrigin(Settings{Provider: ProviderVolcengine, Endpoint: "https://tos-cn-beijing.ivolces.com"}) {
		t.Fatal("volcengine internal endpoint is not public origin")
	}
}

func TestSignedOriginObjectURLs(t *testing.T) {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderS3, Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Minute},
	}
	expires := time.Now().UTC().Add(time.Hour)
	signed, err := SignedOriginObjectURL(setting, "path/a.png", expires)
	if err != nil {
		t.Fatalf("presign failed: %v", err)
	}
	if !strings.Contains(signed, "X-Amz-Signature=") || !strings.Contains(signed, "media.s3.us-east-1.amazonaws.com/path/a.png") {
		t.Fatalf("signed url = %s", signed)
	}
	download, err := SignedOriginObjectDownloadURL(setting, "path/a.png", expires, "报告.pdf")
	if err != nil {
		t.Fatalf("download presign failed: %v", err)
	}
	if !strings.Contains(download, "response-content-disposition=") || !strings.Contains(download, "attachment") {
		t.Fatalf("download url = %s", download)
	}
}

func TestSignedAliyunObjectURL(t *testing.T) {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderAliyun, Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", Region: "oss-cn-hangzhou",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Minute},
	}
	signed, err := SignedOriginObjectURL(setting, "path/a.png", time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("presign failed: %v", err)
	}
	if !strings.Contains(signed, "OSSAccessKeyId=AKID") || !strings.Contains(signed, "Signature=") || !strings.Contains(signed, "media.oss-cn-hangzhou.aliyuncs.com/path/a.png") {
		t.Fatalf("signed url = %s", signed)
	}
}

func TestDescribeStorageError(t *testing.T) {
	auth := DescribeStorageError(&HTTPStatusError{StatusCode: 403, Code: "AccessDenied"}, "阿里云 OSS")
	if !strings.Contains(auth, "鉴权失败") || !strings.Contains(auth, "AccessDenied") {
		t.Fatalf("auth message = %q", auth)
	}
	missing := DescribeStorageError(&HTTPStatusError{StatusCode: 404, Code: "NoSuchBucket"}, "S3")
	if !strings.Contains(missing, "Bucket 不存在") {
		t.Fatalf("not found message = %q", missing)
	}
	rate := DescribeStorageError(&HTTPStatusError{StatusCode: 429, Code: "Throttling"}, "S3")
	if !strings.Contains(rate, "稍后重试") {
		t.Fatalf("rate limit message = %q", rate)
	}
	network := DescribeStorageError(&url.Error{Op: "Get", URL: "https://s3.example.com", Err: errors.New("dial tcp: connection refused")}, "S3")
	if !strings.Contains(network, "无法连接") {
		t.Fatalf("network message = %q", network)
	}
}

func TestSignedVolcengineTOSObjectURLUsesOfficialSDK(t *testing.T) {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderVolcengine, Endpoint: "https://tos-cn-beijing.volces.com", Region: "cn-beijing",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Minute},
	}
	signed, err := SignedOriginObjectURL(setting, "path/a.png", time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("tos presign failed: %v", err)
	}
	if !strings.Contains(signed, "X-Tos-Algorithm=TOS4-HMAC-SHA256") || !strings.Contains(signed, "X-Tos-Signature=") {
		t.Fatalf("tos signed url is not official SDK format: %s", signed)
	}
}

func TestVolcengineS3EndpointCompatibilityRemoved(t *testing.T) {
	if _, endpoint := NormalizeVolcengineTOSLocation("cn-beijing", "https://tos-s3-cn-beijing.volces.com", "media"); !strings.Contains(endpoint, "tos-s3-") {
		t.Fatalf("legacy tos-s3 endpoint must stay untouched instead of being rewritten: %s", endpoint)
	}
	if err := ValidateVolcengineTOSLocation("cn-beijing", "https://tos-s3-cn-beijing.volces.com"); err == nil {
		t.Fatal("legacy tos-s3 endpoint must be rejected")
	}
}

// TestQiniuPublicOriginMatchesSignedDomainPolicy 验证七牛 PublicOrigin 与真实签名域名一致：
// 空 Endpoint 时需有效 Region；配置非公网或 HTTP Endpoint 时必须返回 false；
// 显式配置合法公网 HTTPS Endpoint 时即使区域不在预设 6 区域列表也放行。
func TestQiniuPublicOriginMatchesSignedDomainPolicy(t *testing.T) {
	if !PublicOrigin(Settings{Provider: ProviderQiniu, Region: "z0"}) {
		t.Fatal("qiniu with valid region and empty endpoint uses public https domain")
	}
	if PublicOrigin(Settings{Provider: ProviderQiniu, Region: ""}) {
		t.Fatal("qiniu without region and endpoint must not be public origin")
	}
	if PublicOrigin(Settings{Provider: ProviderQiniu, Region: "invalid-region"}) {
		t.Fatal("qiniu with invalid region and empty endpoint must not be public origin")
	}
	if PublicOrigin(Settings{Provider: ProviderQiniu, Region: "z0", Endpoint: "http://127.0.0.1:9000"}) {
		t.Fatal("qiniu with private http endpoint must not be public origin")
	}
	if PublicOrigin(Settings{Provider: ProviderQiniu, Region: "z0", Endpoint: "http://s3.cn-east-1.qiniucs.com"}) {
		t.Fatal("qiniu with plain http endpoint must not be public origin")
	}
	if !PublicOrigin(Settings{Provider: ProviderQiniu, Region: "cn-northwest-1", Endpoint: "https://s3.cn-northwest-1.qiniucs.com"}) {
		t.Fatal("qiniu with explicit public https endpoint must be allowed even for extended region")
	}
}

// TestVolcengineTOSClientBlocksRedirectSSRF 验证火山 TOS 底层 HTTP 客户端继承了受控 CheckRedirect
// 且禁用自动重定向，遇到 302 跳转至未授权内网目标时严禁跟跳。
func TestVolcengineTOSClientBlocksRedirectSSRF(t *testing.T) {
	var internalHits atomic.Int32
	internalTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internalHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer internalTarget.Close()

	tosRedirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internalTarget.URL+"/metadata", http.StatusFound)
	}))
	defer tosRedirector.Close()

	parsedRedirector, err := url.Parse(tosRedirector.URL)
	if err != nil {
		t.Fatal(err)
	}
	prevAllowed := config.Cfg.AllowedPrivateUpstreamHosts
	// 仅放行首跳测试端点的精确 host:port，不放行跳转目标 internalTarget。
	config.Cfg.AllowedPrivateUpstreamHosts = parsedRedirector.Host
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevAllowed })

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderVolcengine, Region: "cn-beijing", Endpoint: tosRedirector.URL,
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET",
		Runtime: RuntimePolicy{Pool: pool, TransferTimeout: 5 * time.Second},
	}
	if _, err := getVolcengineTOSObjectRange(context.Background(), setting, "a.png", ""); err == nil {
		t.Fatal("expected redirected TOS request to fail instead of succeeding")
	}
	if internalHits.Load() != 0 {
		t.Fatalf("TOS client followed redirect to blocked internal target, hits=%d", internalHits.Load())
	}
}
