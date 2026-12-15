package generation

import "testing"

func TestOfficialDeclarativeVideoInterface(t *testing.T) {
	name, ok := OfficialDeclarativeVideoInterface("volcengine-ark-seedance-25")
	if !ok || name != "火山方舟" {
		t.Fatalf("seedance name=%q ok=%v", name, ok)
	}
	name, ok = OfficialDeclarativeVideoInterface("wenew-h3-video")
	if !ok || name != "WeNew H3" {
		t.Fatalf("wenew name=%q ok=%v", name, ok)
	}
	name, ok = OfficialDeclarativeVideoInterface("gemini-veo")
	if !ok || name != "Gemini Veo" {
		t.Fatalf("veo name=%q ok=%v", name, ok)
	}
	if _, ok := OfficialDeclarativeVideoInterface("openai-image"); ok {
		t.Fatal("image protocol must not be an official video interface")
	}
	if _, ok := OfficialDeclarativeVideoInterface("custom-video"); ok {
		t.Fatal("custom protocol must stay on the handwritten error path")
	}
}
