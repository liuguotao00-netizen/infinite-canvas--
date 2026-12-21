package protocol

import (
	"strings"
	"testing"
)

func TestManifestRejectsUnknownFieldsAtEveryLevel(t *testing.T) {
	base := string(providerKindManifest("", `["text"]`))
	topLevelUnknown := strings.Replace(base, `"apiVersion":"yingce.plugin/v2",`, `"apiVersion":"yingce.plugin/v2","unexpectedFlag":true,`, 1)
	if _, err := LoadManifest([]byte(topLevelUnknown)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("top-level unknown field error = %v", err)
	}
	providerUnknown := strings.Replace(base, `"label":"Provider Kind Test",`, `"label":"Provider Kind Test","unexpectedProviderField":1,`, 1)
	if _, err := LoadManifest([]byte(providerUnknown)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("provider unknown field error = %v", err)
	}
	operationUnknown := strings.Replace(base, `"method":"POST"`, `"method":"POST","unexpectedOperationField":true`, 1)
	if _, err := LoadManifest([]byte(operationUnknown)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("operation unknown field error = %v", err)
	}
	if _, err := LoadManifest(append([]byte(base), []byte(` {"apiVersion":"yingce.plugin/v2"}`)...)); err == nil {
		t.Fatal("trailing JSON value was accepted")
	}
}
