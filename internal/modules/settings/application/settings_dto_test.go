package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// TestAdminSettingsDTOFieldParity 防止 model.Settings 新增字段后 DTO 映射漏字段。
func TestAdminSettingsDTOFieldParity(t *testing.T) {
	assertSameJSONFields(t, reflect.TypeOf(settingsdto.PublicSetting{}), reflect.TypeOf(AdminPublicSettingsView{}), "public")
	// private.storage 由 storage 模块在装配层注入到管理端响应 DTO，不再属于 settings 私有模型。
	assertSameJSONFieldsIgnoring(t, reflect.TypeOf(settingsdto.PrivateSetting[settingsdto.ChannelConfig]{}), reflect.TypeOf(AdminPrivateSettingsView{}), "private", "storage")
	assertSameJSONFields(t, reflect.TypeOf(settingsdto.Settings[settingsdto.ChannelConfig]{}), reflect.TypeOf(AdminSettingsView{}), "settings")
}

func assertSameJSONFieldsIgnoring(t *testing.T, modelType, dtoType reflect.Type, name string, ignore ...string) {
	t.Helper()
	modelFields := jsonFieldSet(modelType)
	dtoFields := jsonFieldSet(dtoType)
	for _, field := range ignore {
		delete(modelFields, field)
		delete(dtoFields, field)
	}
	for field := range modelFields {
		if !dtoFields[field] {
			t.Errorf("%s DTO missing field %q", name, field)
		}
	}
	for field := range dtoFields {
		if !modelFields[field] {
			t.Errorf("%s DTO has extra field %q", name, field)
		}
	}
}

func assertSameJSONFields(t *testing.T, modelType, dtoType reflect.Type, name string) {
	t.Helper()
	modelFields := jsonFieldSet(modelType)
	dtoFields := jsonFieldSet(dtoType)
	for field := range modelFields {
		if !dtoFields[field] {
			t.Errorf("%s DTO missing field %q", name, field)
		}
	}
	for field := range dtoFields {
		if !modelFields[field] {
			t.Errorf("%s DTO has extra field %q", name, field)
		}
	}
}

func jsonFieldSet(structType reflect.Type) map[string]bool {
	result := map[string]bool{}
	for i := 0; i < structType.NumField(); i++ {
		field := structType.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == "" {
			tag = field.Name
		}
		if tag == "-" {
			continue
		}
		result[tag] = true
	}
	return result
}

func TestFeaturesJSONIsNotOmittedWhenEmpty(t *testing.T) {
	view := adminSettingsViewFromModel(settingsdto.Settings[settingsdto.ChannelConfig]{})
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"features":{"creditsEnabled":false`) {
		t.Fatalf("features field must be serialized even when zero: %s", raw)
	}
	rawModel, err := json.Marshal(settingsdto.Settings[settingsdto.ChannelConfig]{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawModel), `"features":{`) {
		t.Fatalf("model settings features field must not use omitempty: %s", rawModel)
	}
}
