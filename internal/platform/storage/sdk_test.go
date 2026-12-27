package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
)

func TestS3ClientRequiresOutboundPool(t *testing.T) {
	setting := Settings{
		Provider: ProviderS3, Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET",
	}
	if _, _, err := newS3Client(setting, time.Second); err == nil || !strings.Contains(err.Error(), "出站连接池") {
		t.Fatalf("nil pool S3 error = %v", err)
	}
	if err := deleteS3Object(context.Background(), setting, "a.txt"); err == nil {
		t.Fatal("delete with nil pool must return error")
	}
}

func TestQiniuS3DriverRequiresOutboundPoolAndHonorsContext(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })

	setting := Settings{
		Provider: ProviderQiniu, Region: "z0", Endpoint: "http://127.0.0.1:9000", Bucket: "media",
		AccessKeyID: "AKID", AccessKeySecret: "SECRET", PathStyle: true, Runtime: RuntimePolicy{TransferTimeout: time.Second},
	}
	if err := DeleteObjectContext(context.Background(), setting, "a.txt"); err == nil || !strings.Contains(err.Error(), "出站连接池") {
		t.Fatalf("nil pool qiniu delete error = %v", err)
	}
	if _, err := MeasureBucketContext(context.Background(), setting); err == nil || !strings.Contains(err.Error(), "出站连接池") {
		t.Fatalf("nil pool qiniu measure error = %v", err)
	}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting.Runtime.Pool = pool
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := DeleteObjectContext(ctx, setting, "a.txt"); err == nil {
		t.Fatal("canceled qiniu delete must fail")
	}
	if _, err := MeasureBucketContext(ctx, setting); err == nil {
		t.Fatal("canceled qiniu measure must fail")
	}
	if _, err := PutObjectContext(ctx, setting, "a.txt", "text/plain", 5, strings.NewReader("hello")); err == nil {
		t.Fatal("canceled qiniu put must fail")
	}
}

func TestQiniuRequestsGoThroughS3AndOutboundPolicy(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })
	config.Cfg.AllowedPrivateUpstreamHosts = ""
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		if !strings.HasPrefix(request.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Errorf("qiniu request must use SigV4 via S3 driver, got %q", request.Header.Get("Authorization"))
		}
		switch {
		case request.Method == http.MethodPut && request.URL.Path == "/media/obj":
			_, _ = io.Copy(io.Discard, request.Body)
			writer.Header().Set("ETag", `"qhash"`)
			writer.WriteHeader(http.StatusOK)
		case request.Method == http.MethodHead && request.URL.Path == "/media/obj":
			writer.Header().Set("ETag", `"qhash"`)
			writer.Header().Set("Content-Type", "text/plain")
			writer.Header().Set("Content-Length", "5")
			writer.WriteHeader(http.StatusOK)
		case request.Method == http.MethodGet && request.URL.Query().Get("list-type") == "2":
			writer.Header().Set("Content-Type", "application/xml")
			_, _ = io.WriteString(writer, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>obj</Key><Size>5</Size></Contents></ListBucketResult>`)
		case request.Method == http.MethodGet && request.URL.Path == "/media/obj":
			writer.Header().Set("ETag", `"qhash"`)
			writer.Header().Set("Content-Range", "bytes 0-3/5")
			writer.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(writer, "hell")
		case request.Method == http.MethodDelete && request.URL.Path == "/media/obj":
			writer.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected qiniu s3 request %s %s", request.Method, request.URL.String())
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderQiniu, Region: "z0", Endpoint: server.URL, Bucket: "media",
		AccessKeyID: "AKID", AccessKeySecret: "SECRET", PathStyle: true,
		Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Second},
	}
	if _, err := PutObjectContext(context.Background(), setting, "obj", "text/plain", 5, strings.NewReader("hello")); err == nil {
		t.Fatal("private qiniu endpoint must be blocked without allowlist")
	}
	if hits.Load() != 0 {
		t.Fatal("blocked qiniu request reached upstream")
	}
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	etag, err := PutObjectContext(context.Background(), setting, "obj", "text/plain", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("allowed qiniu put failed: %v", err)
	}
	if etag != "qhash" || hits.Load() == 0 {
		t.Fatalf("qiniu put etag=%q hits=%d", etag, hits.Load())
	}
	headStream, err := HeadObjectContext(context.Background(), setting, "obj", "bytes=0-3")
	if err != nil || headStream.StatusCode != http.StatusPartialContent || headStream.ContentLength != 4 {
		t.Fatalf("qiniu head=%+v err=%v", headStream, err)
	}
	stream, err := GetObjectRangeContext(context.Background(), setting, "obj", "bytes=0-3")
	if err != nil {
		t.Fatalf("qiniu get: %v", err)
	}
	body, _ := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if string(body) != "hell" {
		t.Fatalf("qiniu body=%q", body)
	}
	total, err := MeasureBucketContext(context.Background(), setting)
	if err != nil || total != 5 {
		t.Fatalf("qiniu measure=%d err=%v", total, err)
	}
	if err := DeleteObjectContext(context.Background(), setting, "obj"); err != nil {
		t.Fatalf("qiniu delete: %v", err)
	}
}

func TestStorageEndpointAllowlistMatchesHostPort(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1:9000"
	if _, err := ValidateStorageEndpoint("http://127.0.0.1:9000"); err != nil {
		t.Fatalf("exact host:port should be allowed: %v", err)
	}
	if _, err := ValidateStorageEndpoint("http://127.0.0.1:9001"); err == nil {
		t.Fatal("different port must be rejected for host:port allowlist")
	}
	config.Cfg.AllowedPrivateUpstreamHosts = "[::1]:9000"
	if _, err := ValidateStorageEndpoint("http://[::1]:9000"); err != nil {
		t.Fatalf("IPv6 host:port should be allowed: %v", err)
	}
}
