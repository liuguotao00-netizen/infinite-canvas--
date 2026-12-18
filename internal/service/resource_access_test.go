package service

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/assets"
	"mfncanvas/internal/model"
)

func TestSignedResourceAccessURL(t *testing.T) {
	resource := &model.Resource{ID: "res-1"}
	expires := time.Now().UTC().Add(time.Hour)
	signed, err := signedResourceAccessURL(resource, assets.VariantOriginal, expires, false)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/api/public/resources/res-1/file" {
		t.Fatalf("path = %s", parsed.Path)
	}
	query := parsed.Query()
	if query.Get("variant") != "original" || query.Get("signature") == "" || query.Get("expires") == "" {
		t.Fatalf("query = %#v", query)
	}
	if err := verifyPublicResourceSignature("res-1", "original", query.Get("expires"), query.Get("signature")); err != nil {
		t.Fatalf("signature should verify: %v", err)
	}
}

func TestResourceDownloadName(t *testing.T) {
	if got := resourceDownloadName(model.Resource{ID: "res-1", ObjectKey: "users/u/image/a.png"}); got != "a.png" {
		t.Fatalf("download name = %q", got)
	}
	if got := resourceDownloadName(model.Resource{ID: "res-1"}); got != "res-1" {
		t.Fatalf("fallback download name = %q", got)
	}
}

func TestProviderStorageMediaURLUsesResolver(t *testing.T) {
	prev := providerMediaURLResolver
	providerMediaURLResolver = func(object generationMediaObject) (string, error) {
		return "https://storage.example.com/presigned", nil
	}
	t.Cleanup(func() { providerMediaURLResolver = prev })
	value, err := providerStorageMediaURL(generationMediaObject{ID: "obj-1", ObjectStorage: true})
	if err != nil || !strings.Contains(value, "presigned") {
		t.Fatalf("url = %q err=%v", value, err)
	}
}
