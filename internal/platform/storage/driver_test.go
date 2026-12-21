package storage

import (
	"context"
	"fmt"
	"io"
	"mfncanvas/internal/platform/outbound"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"

	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func TestDriverForSelectsProviderImplementation(t *testing.T) {
	tests := []struct {
		provider string
		want     string
	}{
		{ProviderS3, "storage.s3Driver"},
		{ProviderVolcengine, "storage.tosDriver"},
		{ProviderAliyun, "storage.ossDriver"},
		{ProviderTencent, "storage.cosDriver"},
		{ProviderQiniu, "storage.qiniuDriver"},
		{"unknown", "storage.s3Driver"},
	}
	for _, test := range tests {
		driver, err := driverFor(NormalizeSettings(Settings{Provider: test.provider}))
		if err != nil {
			t.Fatalf("driverFor(%s) error: %v", test.provider, err)
		}
		if got := fmt.Sprintf("%T", driver); got != test.want {
			t.Fatalf("driverFor(%s) = %s, want %s", test.provider, got, test.want)
		}
	}
}

func TestS3PresignUsesFixedSigningTimeAndPathAddressing(t *testing.T) {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderS3, Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Minute},
	}
	signedAt := time.Now().UTC().Truncate(time.Second)
	expires := signedAt.Add(time.Hour)
	first, err := SignedOriginObjectDisplayURL(setting, "path/a.png", signedAt, expires)
	if err != nil {
		t.Fatalf("presign failed: %v", err)
	}
	second, err := SignedOriginObjectDisplayURL(setting, "path/a.png", signedAt, expires)
	if err != nil {
		t.Fatalf("presign repeat failed: %v", err)
	}
	if first != second {
		t.Fatalf("same signing window must produce stable url:\n%s\n%s", first, second)
	}
	parsed, err := url.Parse(first)
	if err != nil {
		t.Fatalf("parse signed url: %v", err)
	}
	if parsed.Host != "media.s3.us-east-1.amazonaws.com" || parsed.Path != "/path/a.png" {
		t.Fatalf("virtual host url = %s", first)
	}
	query := parsed.Query()
	if query.Get("X-Amz-Expires") != "3600" || query.Get("X-Amz-Signature") == "" {
		t.Fatalf("presign query = %s", parsed.RawQuery)
	}
	if query.Get("X-Amz-Date") != signedAt.Format("20060102T150405Z") {
		t.Fatalf("X-Amz-Date = %q", query.Get("X-Amz-Date"))
	}
	if !strings.Contains(query.Get("X-Amz-Credential"), "/us-east-1/s3/aws4_request") {
		t.Fatalf("credential = %q", query.Get("X-Amz-Credential"))
	}
	pathSetting := setting
	pathSetting.Endpoint = "https://s3.amazonaws.com"
	pathSetting.PathStyle = true
	location, err := resolveS3Location(pathSetting)
	if err != nil {
		t.Fatalf("resolve path style: %v", err)
	}
	pathURL, err := s3PresignURL(context.Background(), pathSetting, location, "path/a.png", objectURLSigning{SignedAt: signedAt, ExpiresAt: expires})
	if err != nil {
		t.Fatalf("path style presign failed: %v", err)
	}
	if !strings.HasPrefix(pathURL, "https://s3.amazonaws.com/media/path/a.png?") {
		t.Fatalf("path style url = %s", pathURL)
	}
}

func TestQiniuPresignUsesSigV4(t *testing.T) {
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderQiniu, Region: "z0", Bucket: "media",
		AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Minute},
	}
	signed, err := SignedOriginObjectURL(setting, "path/a.png", time.Now().UTC().Add(time.Hour))
	if err != nil {
		t.Fatalf("qiniu presign failed: %v", err)
	}
	if !strings.Contains(signed, "media.s3.cn-east-1.qiniucs.com/path/a.png?") ||
		!strings.Contains(signed, "X-Amz-Signature=") ||
		!strings.Contains(signed, "X-Amz-Expires=") {
		t.Fatalf("qiniu signed url = %s", signed)
	}
}

func TestExtractStorageErrorSupportsAWSSDKv2(t *testing.T) {
	apiErr := &testAPIError{code: "AccessDenied"}
	responseErr := &smithyhttp.ResponseError{
		Response: &smithyhttp.Response{Response: &http.Response{StatusCode: http.StatusForbidden}},
		Err:      apiErr,
	}
	info := extractStorageError(responseErr)
	if info.code != "AccessDenied" || info.statusCode != http.StatusForbidden {
		t.Fatalf("info = %+v", info)
	}
	if info := extractStorageError(apiErr); info.code != "AccessDenied" {
		t.Fatalf("api info = %+v", info)
	}
}

type testAPIError struct{ code string }

func (e *testAPIError) Error() string     { return e.code }
func (e *testAPIError) ErrorCode() string { return e.code }
func (e *testAPIError) ErrorMessage() string {
	return e.code
}
func (e *testAPIError) ErrorFault() smithy.ErrorFault { return smithy.FaultClient }

func TestS3DriverRoundTripWithSDKv2(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })

	var putCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !strings.HasPrefix(request.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Errorf("missing sigv4 authorization: %q", request.Header.Get("Authorization"))
		}
		if request.Header.Get("X-Amz-Sdk-Checksum-Algorithm") != "" || request.Header.Get("X-Amz-Checksum-Crc32") != "" {
			t.Errorf("unexpected checksum headers: %v", request.Header)
		}
		switch {
		case request.Method == http.MethodPut && request.URL.Path == "/media/hello.txt":
			putCount.Add(1)
			data, _ := io.ReadAll(request.Body)
			if string(data) != "hello" || request.Header.Get("Content-Type") != "text/plain" {
				t.Errorf("put body=%q content-type=%q", data, request.Header.Get("Content-Type"))
			}
			writer.Header().Set("ETag", `"etag-1"`)
			writer.WriteHeader(http.StatusOK)
		case request.Method == http.MethodGet && request.URL.Query().Get("list-type") == "2":
			writer.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(writer, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>hello.txt</Key><Size>5</Size></Contents><Contents><Key>world.txt</Key><Size>7</Size></Contents></ListBucketResult>`)
		case request.Method == http.MethodGet && request.URL.Path == "/media/hello.txt":
			writer.Header().Set("ETag", `"etag-1"`)
			writer.Header().Set("Content-Range", "bytes 0-4/5")
			writer.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(writer, "hello")
		case request.Method == http.MethodDelete && request.URL.Path == "/media/hello.txt":
			writer.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.String())
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderS3, Region: "us-east-1", Endpoint: server.URL, Bucket: "media",
		AccessKeyID: "AKID", AccessKeySecret: "SECRET", PathStyle: true,
		Runtime: RuntimePolicy{Pool: pool, TransferTimeout: 5 * time.Second},
	}
	driver, err := driverFor(NormalizeSettings(setting))
	if err != nil {
		t.Fatalf("driverFor: %v", err)
	}
	etag, err := driver.Put(context.Background(), "hello.txt", "text/plain", 5, strings.NewReader("hello"))
	if err != nil || etag != "etag-1" {
		t.Fatalf("put etag=%q err=%v", etag, err)
	}
	stream, err := driver.Get(context.Background(), "hello.txt", "bytes=0-4")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	data, _ := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if stream.StatusCode != http.StatusPartialContent || string(data) != "hello" || stream.ContentRange != "bytes 0-4/5" {
		t.Fatalf("stream=%+v body=%q", stream, data)
	}
	total, err := driver.Measure(context.Background())
	if err != nil || total != 12 {
		t.Fatalf("measure total=%d err=%v", total, err)
	}
	if err := driver.Delete(context.Background(), "hello.txt"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if putCount.Load() != 1 {
		t.Fatalf("put count = %d", putCount.Load())
	}
}
