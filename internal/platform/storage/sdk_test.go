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

func TestQiniuSDKRequiresOutboundPoolAndHonorsContext(t *testing.T) {
	setting := Settings{
		Provider: ProviderQiniu, Region: "z0", Bucket: "media",
		AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{TransferTimeout: time.Second},
	}
	if err := deleteQiniuObject(context.Background(), setting, "a.txt"); err == nil || !strings.Contains(err.Error(), "出站连接池") {
		t.Fatalf("nil pool qiniu delete error = %v", err)
	}
	if _, err := measureQiniuBucket(context.Background(), setting); err == nil || !strings.Contains(err.Error(), "出站连接池") {
		t.Fatalf("nil pool qiniu measure error = %v", err)
	}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting.Runtime.Pool = pool
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := deleteQiniuObject(ctx, setting, "a.txt"); err == nil {
		t.Fatal("canceled qiniu delete must fail")
	}
	if _, err := measureQiniuBucket(ctx, setting); err == nil {
		t.Fatal("canceled qiniu measure must fail")
	}
	if _, err := putQiniuObject(ctx, setting, "a.txt", "text/plain", 5, strings.NewReader("hello")); err == nil {
		t.Fatal("canceled qiniu put must fail")
	}
}

func TestQiniuRequestsGoThroughOutboundPolicy(t *testing.T) {
	previous := config.Cfg.AllowedPrivateUpstreamHosts
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = previous })
	config.Cfg.AllowedPrivateUpstreamHosts = ""
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		_, _ = io.Copy(io.Discard, request.Body)
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("X-Reqid", "test-reqid")
		_, _ = io.WriteString(writer, `{"hash":"qhash","key":"obj"}`)
	}))
	defer server.Close()
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := Settings{
		Provider: ProviderQiniu, Region: "z0", Endpoint: server.URL, Bucket: "media",
		AccessKeyID: "AKID", AccessKeySecret: "SECRET", Runtime: RuntimePolicy{Pool: pool, TransferTimeout: time.Second},
	}
	if _, err := putQiniuObject(context.Background(), setting, "obj", "text/plain", 5, strings.NewReader("hello")); err == nil {
		t.Fatal("private qiniu endpoint must be blocked without allowlist")
	}
	if hits.Load() != 0 {
		t.Fatal("blocked qiniu request reached upstream")
	}
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	hash, err := putQiniuObject(context.Background(), setting, "obj", "text/plain", 5, strings.NewReader("hello"))
	if err != nil {
		t.Fatalf("allowed qiniu put failed: %v", err)
	}
	if hash != "qhash" || hits.Load() == 0 {
		t.Fatalf("qiniu put hash=%q hits=%d", hash, hits.Load())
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
