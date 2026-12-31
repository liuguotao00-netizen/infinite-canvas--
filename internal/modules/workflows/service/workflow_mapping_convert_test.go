package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"testing"
)

func TestWorkflowVideoResolutionPixelsAndDimensionsRejectLegacyAliases(t *testing.T) {
	validCases := []struct {
		input string
		want  int
	}{
		{"480p", 480},
		{"720p", 720},
		{"1080P", 1080},
		{"2160p", 2160},
		{"720", 720},
		{"2k", 1440},
		{"2K", 1440},
		{"4k", 2160},
		{"4K", 2160},
		{"auto", 720},
		{"default", 720},
	}
	for _, tc := range validCases {
		if got := workflowVideoResolutionPixels(tc.input); got != tc.want {
			t.Fatalf("workflowVideoResolutionPixels(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}

	// 已移除旧别名 low/medium/high，均不得再映射为有效分辨率。
	for _, legacy := range []string{"low", "LOW", "medium", "MEDIUM", "high", "HIGH", "", "*", "ultra", "0p", "-480p"} {
		if got := workflowVideoResolutionPixels(legacy); got != 0 {
			t.Fatalf("workflowVideoResolutionPixels(%q) = %d, want 0", legacy, got)
		}
		if dims, ok := workflowVideoDimensions("16:9", legacy); ok || dims != ([2]int{}) {
			t.Fatalf("workflowVideoDimensions(16:9, %q) = (%v, %v), want zero/false", legacy, dims, ok)
		}
	}

	// 标准分辨率结合画幅比例应准确输出偶数像素尺寸。
	dims, ok := workflowVideoDimensions("16:9", "1080p")
	if !ok || dims != ([2]int{1920, 1080}) {
		t.Fatalf("workflowVideoDimensions(16:9, 1080p) = (%v, %v), want ([1920 1080], true)", dims, ok)
	}
	dims4k, ok := workflowVideoDimensions("9:16", "4k")
	if !ok || dims4k != ([2]int{2160, 3840}) {
		t.Fatalf("workflowVideoDimensions(9:16, 4k) = (%v, %v), want ([2160 3840], true)", dims4k, ok)
	}
}

func TestValidateWorkflowFieldValueSelectListAndIntPrecision(t *testing.T) {
	// 1. LIST 与 SELECT 枚举校验（字符串选项）。
	listField := settingsdto.WorkflowFieldMapping{
		NodeID:    "3",
		FieldName: "sampler_name",
		FieldType: "LIST",
		Options:   []any{"euler", "dpmpp_2m"},
	}
	got, err := ValidateWorkflowFieldValue(listField, "euler")
	if err != nil || got != "euler" {
		t.Fatalf("LIST valid value = (%#v, %v), want (euler, nil)", got, err)
	}
	if _, err := ValidateWorkflowFieldValue(listField, "invalid_sampler"); err == nil {
		t.Fatal("LIST invalid value must fail")
	}

	// 2. SELECT 数值枚举对齐 JSON float64 整数（含大整数，拒绝科学计数法误判）。
	selectNumField := settingsdto.WorkflowFieldMapping{
		NodeID:    "4",
		FieldName: "resolution",
		FieldType: "SELECT",
		Options:   []any{float64(512), float64(1024), float64(1000000)},
	}
	gotNum, err := ValidateWorkflowFieldValue(selectNumField, float64(1000000.0))
	if err != nil || gotNum != int64(1000000) {
		t.Fatalf("SELECT large float64 int = (%#v, %v), want (int64(1000000), nil)", gotNum, err)
	}
	gotFromStr, err := ValidateWorkflowFieldValue(selectNumField, "512.0")
	if err != nil || gotFromStr != int64(512) {
		t.Fatalf("SELECT numeric string = (%#v, %v), want (int64(512), nil)", gotFromStr, err)
	}
	if _, err := ValidateWorkflowFieldValue(selectNumField, float64(768)); err == nil {
		t.Fatal("SELECT out-of-options numeric value must fail")
	}

	// 3. LIST 字符串数值选项对齐 JSON float64 整数（例如 ["10", "20"] 传入 float64(20.0)）。
	listStrNumField := settingsdto.WorkflowFieldMapping{
		NodeID:    "5",
		FieldName: "batch_size",
		FieldType: "LIST",
		Options:   []any{"10", "20", "30"},
	}
	gotStrNum, err := ValidateWorkflowFieldValue(listStrNumField, float64(20.0))
	if err != nil || gotStrNum != "20" {
		t.Fatalf("LIST string-numeric option with float64(20.0) = (%#v, %v), want (\"20\", nil)", gotStrNum, err)
	}

	// 4. INT 字段精确规范化 JSON float64 整数（含 1e+06）并拒绝小数。
	intField := settingsdto.WorkflowFieldMapping{
		NodeID:    "6",
		FieldName: "seed",
		FieldType: "INT",
		Min:       0,
		Max:       2000000,
		Step:      1,
	}
	gotInt, err := ValidateWorkflowFieldValue(intField, float64(1000000.0))
	if err != nil || gotInt != int64(1000000) {
		t.Fatalf("INT float64(1000000.0) = (%#v, %v), want (int64(1000000), nil)", gotInt, err)
	}
	if _, err := ValidateWorkflowFieldValue(intField, float64(20.5)); err == nil {
		t.Fatal("INT fractional float64(20.5) must fail")
	}
}
