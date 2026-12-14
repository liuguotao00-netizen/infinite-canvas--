package generation

import (
	"encoding/json"
	"testing"
)

func TestPrepareCapabilityConfigForSave_setsVersion(t *testing.T) {
	raw := json.RawMessage(`{"image":{"maxOutputs":2}}`)
	out, err := PrepareCapabilityConfigForSave("image", "openai-images", "dall-e-3", raw)
	if err != nil {
		t.Fatal(err)
	}
	var profile ModelCapabilityConfig
	if err := json.Unmarshal(out, &profile); err != nil {
		t.Fatal(err)
	}
	if profile.Version < 1 {
		t.Fatalf("expected version >= 1, got %d", profile.Version)
	}
	if profile.Image == nil || profile.Image.MaxOutputs != 2 {
		t.Fatalf("expected image.maxOutputs=2, got %+v", profile.Image)
	}
}