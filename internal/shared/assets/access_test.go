package assets

import (
	"mfncanvas/internal/platform/outbound"
	"net/url"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/platform/storage"
)

func TestNormalizeAccessOptions(t *testing.T) {
	options, err := NormalizeAccessOptions(AccessOptions{}, false)
	if err != nil || options.Purpose != PurposeDisplay || options.Variant != VariantOriginal {
		t.Fatalf("defaults = %#v err=%v", options, err)
	}
	if _, err := NormalizeAccessOptions(AccessOptions{Purpose: PurposeProvider}, false); err == nil {
		t.Fatal("provider purpose must be rejected for browser callers")
	}
	options, err = NormalizeAccessOptions(AccessOptions{Purpose: PurposeDownload, Variant: VariantPlayback, DownloadName: "a.png"}, false)
	if err != nil || options.Variant != VariantOriginal || options.DownloadName != "a.png" {
		t.Fatalf("download normalize = %#v err=%v", options, err)
	}
}

func TestResolveAccessLocalDownloadCarriesFileName(t *testing.T) {
	resource := &Resource{ID: "res-download", Status: ResourceStatusReady, Provider: "local", ObjectKey: "k.png", MimeType: "image/png"}
	access, err := ResolveAccess(resource, storage.Settings{}, AccessOptions{Purpose: PurposeDownload, DownloadName: "报告 1.pdf"}, time.Now().UTC(), func(variant ResourceVariant, expires time.Time) (string, error) {
		return "/api/public/resources/res-download/file?variant=" + string(variant) + "&expires=1&signature=sig", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if access.Delivery != DeliveryLocal || access.DownloadName != "报告 1.pdf" {
		t.Fatalf("access = %#v", access)
	}
	parsed, err := url.Parse(access.URL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("download") != "1" || query.Get("downloadName") != "报告 1.pdf" || query.Get("signature") != "sig" {
		t.Fatalf("download url = %s", access.URL)
	}
}

func TestResolveAccessLocal(t *testing.T) {
	resource := &Resource{ID: "res-1", Status: ResourceStatusReady, Provider: "local", ObjectKey: "k.png", MimeType: "image/png"}
	access, err := ResolveAccess(resource, storage.Settings{}, AccessOptions{}, time.Now().UTC(), func(variant ResourceVariant, expires time.Time) (string, error) {
		return "/api/public/resources/res-1/file?variant=" + string(variant), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if access.Delivery != DeliveryLocal || !strings.Contains(access.URL, "variant=original") {
		t.Fatalf("access = %#v", access)
	}
}

func TestResolveAccessCloudOriginAndDownload(t *testing.T) {
	resource := &Resource{ID: "res-2", Status: ResourceStatusReady, Provider: "s3", ObjectKey: "k.png", MimeType: "image/png"}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := storage.NormalizeSettings(storage.Settings{Runtime: storage.RuntimePolicy{Pool: pool},
		Provider: storage.ProviderS3, Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET",
	})
	access, err := ResolveAccess(resource, setting, AccessOptions{}, time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if access.Delivery != DeliveryOrigin || !strings.Contains(access.URL, "X-Amz-Signature=") {
		t.Fatalf("display access = %#v", access)
	}
	download, err := ResolveAccess(resource, setting, AccessOptions{Purpose: PurposeDownload, DownloadName: "a.png"}, time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if download.Delivery != DeliveryOrigin || !strings.Contains(download.URL, "response-content-disposition=") {
		t.Fatalf("download access = %#v", download)
	}
}

func TestResolveAccessPrivateOriginPolicy(t *testing.T) {
	resource := &Resource{ID: "res-3", Status: ResourceStatusReady, Provider: "s3", ObjectKey: "k.png", MimeType: "image/png"}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	privateSetting := storage.NormalizeSettings(storage.Settings{Runtime: storage.RuntimePolicy{Pool: pool},
		Provider: storage.ProviderS3, Region: "us-east-1", Endpoint: "http://127.0.0.1:9000",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET", AllowPrivateProxy: false,
	})
	if _, err := ResolveAccess(resource, privateSetting, AccessOptions{Purpose: PurposeProvider, AllowProvider: true}, time.Now().UTC(), nil); err == nil {
		t.Fatal("private origin without proxy should fail")
	}
	proxySetting := privateSetting
	proxySetting.AllowPrivateProxy = true
	access, err := ResolveAccess(resource, proxySetting, AccessOptions{Purpose: PurposeProvider, AllowProvider: true}, time.Now().UTC(), func(variant ResourceVariant, expires time.Time) (string, error) {
		return "/api/public/resources/res-3/file", nil
	})
	if err != nil || access.Delivery != DeliveryProxy || access.FallbackReason != "private_origin" {
		t.Fatalf("proxy access = %#v err=%v", access, err)
	}
}

func TestResolveAccessForceProxy(t *testing.T) {
	resource := &Resource{ID: "res-4", Status: ResourceStatusReady, Provider: "s3", ObjectKey: "k.png", MimeType: "image/png"}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	setting := storage.NormalizeSettings(storage.Settings{Runtime: storage.RuntimePolicy{Pool: pool},
		Provider: storage.ProviderS3, Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com",
		Bucket: "media", AccessKeyID: "AKID", AccessKeySecret: "SECRET",
	})
	access, err := ResolveAccess(resource, setting, AccessOptions{ForceProxy: true}, time.Now().UTC(), func(variant ResourceVariant, expires time.Time) (string, error) {
		return "/api/public/resources/res-4/file?proxy=1", nil
	})
	if err != nil || access.Delivery != DeliveryProxy || access.FallbackReason != "forced_proxy" {
		t.Fatalf("forced proxy access = %#v err=%v", access, err)
	}
}

func TestUnknownVariantRejected(t *testing.T) {
	resource := &Resource{ID: "res-5", Status: ResourceStatusReady, Provider: "local", ObjectKey: "k.png", MimeType: "image/png"}
	if _, err := ResolveAccess(resource, storage.Settings{}, AccessOptions{Variant: ResourceVariant("thumbnail")}, time.Now().UTC(), func(variant ResourceVariant, expires time.Time) (string, error) {
		return "/api/public/resources/res-5/file", nil
	}); err == nil {
		t.Fatal("removed thumbnail variant should be rejected")
	}
}
