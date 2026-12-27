package dto

import (
	"reflect"
	"testing"
)

// TestApiCallLogDTOHasNoGormTagsAndViewHasDisplayFields 确保 dto.ApiCallLog 不携带任何 gorm 标签，
// 且展示字段全部位于查询 DTO APICallLogView。
func TestApiCallLogDTOHasNoGormTagsAndViewHasDisplayFields(t *testing.T) {
	typ := reflect.TypeOf(ApiCallLog{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if _, hasGorm := field.Tag.Lookup("gorm"); hasGorm {
			t.Fatalf("dto field %s must not carry gorm tag", field.Name)
		}
	}
	view := reflect.TypeOf(APICallLogView{})
	displayFields := map[string]bool{"UserDisplayName": false, "ChannelName": false, "MediaPreviewURL": false, "GenerationContent": false}
	for i := 0; i < view.NumField(); i++ {
		if _, ok := displayFields[view.Field(i).Name]; ok {
			displayFields[view.Field(i).Name] = true
		}
	}
	for name, found := range displayFields {
		if !found {
			t.Fatalf("query DTO missing display field %s", name)
		}
	}
}
