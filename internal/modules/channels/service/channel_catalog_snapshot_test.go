package service

import (
	"encoding/json"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"testing"
)

func TestChannelCatalogDigestChangesWithConnection(t *testing.T) {
	base := channelsdto.ModelChannel{BaseURL: "https://api.example/v1", APIFormat: "openai", APIKey: "key-a"}
	first := ChannelCatalogDigest(base)
	base.APIKey = "key-b"
	second := ChannelCatalogDigest(base)
	if first == "" || first == second {
		t.Fatalf("digest should change when api key changes: %q vs %q", first, second)
	}
	base.APIKey = "key-a"
	if ChannelCatalogDigest(base) != first {
		t.Fatal("digest should be stable for same connection fields")
	}
}

func TestNormalizeCatalogModelType(t *testing.T) {
	cases := map[string]string{
		"text": "text", "IMAGE": "image", " Video ": "video", "audio": "audio",
		"embedding": "", "": "",
	}
	for in, want := range cases {
		if got := normalizeCatalogModelType(in); got != want {
			t.Fatalf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestChannelModelCatalogKeyNormalizes(t *testing.T) {
	if got := ChannelModelCatalogKey("  models/Foo-Bar "); got != "foo-bar" {
		t.Fatalf("got %q", got)
	}
	if got := ChannelModelCatalogKey("Models/Foo"); got != "models/foo" {
		t.Fatalf("only exact models/ prefix is stripped, got %q", got)
	}
}

func TestRetiredChannelModelKeys(t *testing.T) {
	raw, _ := json.Marshal([]string{"models/Alpha", "beta", ""})
	keys := RetiredChannelModelKeys(string(raw))
	if !keys["alpha"] || !keys["beta"] || keys[""] {
		t.Fatalf("unexpected keys: %#v", keys)
	}
	if len(RetiredChannelModelKeys("not-json")) != 0 {
		t.Fatal("invalid json should yield empty set")
	}
}
