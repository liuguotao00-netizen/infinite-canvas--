package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type generationSpecCase struct {
	Name             string         `json:"name"`
	Valid            bool           `json:"valid"`
	Input            map[string]any `json:"input"`
	ExpectedMetadata map[string]any `json:"expectedMetadata"`
	ExpectedTask     map[string]any `json:"expectedTask"`
	ErrorPath        string         `json:"errorPath"`
}

func TestGenerationSpecCrossEndCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "generation_spec_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []generationSpecCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("缺少跨端生成合同样例")
	}
	for _, item := range cases {
		encoded, err := json.Marshal(item.Input)
		if err != nil {
			t.Fatalf("%s: %v", item.Name, err)
		}
		var spec GenerationSpec
		if err := json.Unmarshal(encoded, &spec); err != nil {
			t.Fatalf("%s: %v", item.Name, err)
		}
		validateErr := spec.Validate()
		if !item.Valid {
			if validateErr == nil {
				t.Errorf("%s: 期望拒绝，实际通过", item.Name)
				continue
			}
			field, ok := validateErr.(*FieldError)
			if !ok || field.Path != item.ErrorPath {
				t.Errorf("%s: 错误路径=%v，期望 %s", item.Name, validateErr, item.ErrorPath)
			}
			continue
		}
		if validateErr != nil {
			t.Errorf("%s: %v", item.Name, validateErr)
			continue
		}
		metadata, err := spec.NodeMetadata()
		if err != nil {
			t.Errorf("%s: %v", item.Name, err)
			continue
		}
		for key, want := range item.ExpectedMetadata {
			if got := metadata[key]; !reflect.DeepEqual(normalizeJSONValue(got), normalizeJSONValue(want)) {
				t.Errorf("%s: metadata.%s=%#v，期望 %#v", item.Name, key, got, want)
			}
		}
		task := spec.Options.TaskConfig()
		for key, want := range item.ExpectedTask {
			if got := task[key]; !reflect.DeepEqual(normalizeJSONValue(got), normalizeJSONValue(want)) {
				t.Errorf("%s: task.%s=%#v，期望 %#v", item.Name, key, got, want)
			}
		}
	}
}

func normalizeJSONValue(value any) any {
	raw, _ := json.Marshal(value)
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}
