package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// TestAdminSettingsSubdomainDTOJSONContracts 固化管理端设置子域对称 DTO 的精确 JSON 字段集合。
func TestAdminSettingsSubdomainDTOJSONContracts(t *testing.T) {
	assertExactJSONFields(t, reflect.TypeOf(settingsdto.AdminBasicSettingsPayload{}), "AdminBasicSettingsPayload", "auth", "apiLog")
	assertExactJSONFields(t, reflect.TypeOf(settingsdto.AdminSmsSettingsPayload{}), "AdminSmsSettingsPayload", "enabled", "sms")
	assertExactJSONFields(t, reflect.TypeOf(settingsdto.PrivatePaymentSetting{}), "PrivatePaymentSetting", "defaultCurrency", "usdCnyRate", "membership", "storage")
	assertExactJSONFields(t, reflect.TypeOf(settingsdto.AdminPublicSettingsPayload{}), "AdminPublicSettingsPayload", "modelChannel", "auth", "site", "features")
	assertExactJSONFields(t, reflect.TypeOf(settingsdto.PublicSetting{}), "PublicSetting", "modelChannel", "auth", "site", "features", "generationPolicy")
	assertExactJSONFields(t, reflect.TypeOf(settingsdto.PublicFeatureAvailability{}), "PublicFeatureAvailability", "creditsEnabled", "frontendModelsEnabled", "pluginCenterEnabled", "systemPluginsVisibleToUsers", "localBridgeEnabled")
}

func assertExactJSONFields(t *testing.T, structType reflect.Type, name string, want ...string) {
	t.Helper()
	got := jsonFieldSet(structType)
	wantSet := make(map[string]bool, len(want))
	for _, field := range want {
		wantSet[field] = true
		if !got[field] {
			t.Errorf("%s DTO missing field %q", name, field)
		}
	}
	for field := range got {
		if !wantSet[field] {
			t.Errorf("%s DTO has unexpected extra field %q", name, field)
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
	rawPublic, err := json.Marshal(settingsdto.PublicSetting{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawPublic), `"features":{"creditsEnabled":false`) {
		t.Fatalf("public settings features field must be serialized even when zero: %s", rawPublic)
	}
	rawModel, err := json.Marshal(settingsdto.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawModel), `"features":{`) {
		t.Fatalf("model settings features field must not use omitempty: %s", rawModel)
	}
}
