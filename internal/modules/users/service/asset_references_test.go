package service

import (
	"reflect"
	"testing"
)

func TestAssetPrimaryResourceIDsExcludesCoverAndExtractsPrimaryFields(t *testing.T) {
	payload := `{
		"id":"a1",
		"coverUrl":"/api/resources/res-cover/file",
		"data":{"storageKey":"resource:res-data","url":"/api/resources/res-url/file"},
		"metadata":{"resourceKey":"resource:res-meta"}
	}`
	got := AssetPrimaryResourceIDs(payload)
	want := []string{"res-data", "res-meta", "res-url"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ids=%v want=%v", got, want)
	}
	if got := AssetPrimaryResourceIDs(`{"coverUrl":"resource:res-cover"}`); len(got) != 0 {
		t.Fatalf("cover-only asset must not expose main resources: %v", got)
	}
	if got := AssetPrimaryResourceIDs("not-json"); got != nil {
		t.Fatalf("invalid payload ids=%v", got)
	}
}
