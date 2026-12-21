package dto

import (
	"reflect"
	"testing"
)

// TestApiCallLogEntityHasNoDisplayOnlyGormFields 确保 api_call_logs 实体只保留持久化字段，
// 展示字段全部位于查询 DTO APICallLogView，避免 gorm:"-" 字段污染写库模型。
func TestApiCallLogEntityHasNoDisplayOnlyGormFields(t *testing.T) {
	typ := reflect.TypeOf(ApiCallLog{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.Tag.Get("gorm") == "-" {
			t.Fatalf("entity field %s still carries gorm:\"-\"", field.Name)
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
