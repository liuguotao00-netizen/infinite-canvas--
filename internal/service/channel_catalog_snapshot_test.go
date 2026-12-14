package service

import (
	"encoding/json"
	"testing"

	"mfncanvas/internal/model"
)

func TestChannelCatalogDigestChangesWithConnection(t *testing.T) {
	base := model.ModelChannel{BaseURL: "https://api.example/v1", APIFormat: "openai", APIKey: "key-a"}
	first := channelCatalogDigest(base)
	base.APIKey = "key-b"
	second := channelCatalogDigest(base)
	if first == "" || first == second {
		t.Fatalf("digest should change when api key changes: %q vs %q", first, second)
	}
	base.APIKey = "key-a"
	if channelCatalogDigest(base) != first {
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
	if got := channelModelCatalogKey("  models/Foo-Bar "); got != "foo-bar" {
		t.Fatalf("got %q", got)
	}
	if got := channelModelCatalogKey("Models/Foo"); got != "models/foo" {
		t.Fatalf("only exact models/ prefix is stripped, got %q", got)
	}
}

func TestRetiredChannelModelKeys(t *testing.T) {
	raw, _ := json.Marshal([]string{"models/Alpha", "beta", ""})
	keys := retiredChannelModelKeys(string(raw))
	if !keys["alpha"] || !keys["beta"] || keys[""] {
		t.Fatalf("unexpected keys: %#v", keys)
	}
	if len(retiredChannelModelKeys("not-json")) != 0 {
		t.Fatal("invalid json should yield empty set")
	}
}

func TestAssertChannelModelReadyToEnable(t *testing.T) {
	t.Run("missing protocol", func(t *testing.T) {
		err := assertChannelModelReadyToEnable(model.ChannelModel{Capability: "image", PriceConfigured: true, CapabilityConfigJSON: `{"version":1}`})
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("missing price", func(t *testing.T) {
		err := assertChannelModelReadyToEnable(model.ChannelModel{
			Capability: "image", Protocol: "openai-images", PriceConfigured: false, CapabilityConfigJSON: `{"version":1}`,
		})
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("non-audio missing contract", func(t *testing.T) {
		err := assertChannelModelReadyToEnable(model.ChannelModel{
			Capability: "video", Protocol: "openai-videos", PriceConfigured: true,
		})
		if err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("audio without contract ok", func(t *testing.T) {
		err := assertChannelModelReadyToEnable(model.ChannelModel{
			Capability: "audio", Protocol: "openai-audio", PriceConfigured: true,
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
