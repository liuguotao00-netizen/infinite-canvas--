package model

import (
	"reflect"
	"testing"
)

// TestApiCallLogModelHasNoDisplayOnlyGormFields 确保 api_call_logs 持久化表模型只保留持久化字段，
// 展示字段全部位于查询 DTO APICallLogView，避免 gorm:"-" 字段污染写库模型。
func TestApiCallLogModelHasNoDisplayOnlyGormFields(t *testing.T) {
	typ := reflect.TypeOf(ApiCallLog{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.Tag.Get("gorm") == "-" {
			t.Fatalf("model field %s still carries gorm:\"-\"", field.Name)
		}
	}
}
