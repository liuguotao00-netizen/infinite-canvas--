package anchorcard

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidateCharacterCardStrictAndCoverKey(t *testing.T) {
	tooManyOutfits := make([]CharacterOutfit, MaxCharacterOutfits+1)
	if _, err := ValidateCharacterCardStrict(CharacterCard{Name: "小晴", Outfits: tooManyOutfits}); err == nil {
		t.Fatal("expected outfit limit error")
	}
	if _, err := ValidateCharacterCardStrict(CharacterCard{Name: strings.Repeat("角", MaxNameRunes+1)}); err == nil {
		t.Fatal("expected name rune limit error")
	}
	card, err := ValidateCharacterCardStrict(CharacterCard{
		Name:             "小晴",
		SelectedOutfitID: "missing",
		Outfits: []CharacterOutfit{
			{ID: "outfit-1", Label: "无图"},
			{ID: "outfit-2", Label: "风衣", StorageKey: "res-outfit-2"},
		},
		VoiceSampleResourceKey: "res-voice-1",
	})
	if err != nil {
		t.Fatalf("ValidateCharacterCardStrict: %v", err)
	}
	if card.SelectedOutfitID != "outfit-2" {
		t.Fatalf("SelectedOutfitID = %q, want outfit-2", card.SelectedOutfitID)
	}
	if got := DeriveCharacterCoverKey(card); got != "res-outfit-2" {
		t.Fatalf("DeriveCharacterCoverKey = %q, want res-outfit-2", got)
	}
	if !HasVoiceAudioSample(card) || !HasVoiceProfile(card) {
		t.Fatal("expected HasVoiceAudioSample and HasVoiceProfile to be true")
	}
	textVoiceOnly := CharacterCard{Name: "旁白", VoiceTimbre: "低沉磁性"}
	if HasVoiceAudioSample(textVoiceOnly) {
		t.Fatal("text-only voice profile must not report HasVoiceAudioSample")
	}
	if !HasVoiceProfile(textVoiceOnly) {
		t.Fatal("text-only voice profile must report HasVoiceProfile")
	}
}

func TestValidateProductCardStrictCoverAndShareSanitize(t *testing.T) {
	if _, err := ValidateProductCardStrict(ProductCard{
		Name:          "面霜",
		SellingPoints: make([]string, MaxSellingPoints+1),
	}, false); err == nil {
		t.Fatal("expected selling points limit error")
	}
	card, err := ValidateProductCardStrict(ProductCard{
		Name:          "修护面霜",
		SellingPoints: []string{"轻盈不粘腻", "48小时保湿"},
		Images: []ProductImage{
			{ID: "img-1", Angle: "front", StorageKey: "res-front"},
			{ID: "img-2", Angle: "cutout", StorageKey: "res-cutout"},
		},
		ActiveImageIds: []string{},
	}, true)
	if err != nil {
		t.Fatalf("ValidateProductCardStrict: %v", err)
	}
	// 无 activeImageIds 时优先 cutout -> front。
	if got := DeriveProductCoverKey(card); got != "res-cutout" {
		t.Fatalf("DeriveProductCoverKey = %q, want res-cutout", got)
	}

	meta := map[string]any{
		"sourceCardId": "priv-card-1",
		"productCard":  ProductToMap(card),
	}
	imgIDs, audioIDs := AllReferencedMediaResources("product", meta)
	if !reflect.DeepEqual(imgIDs, []string{"res-front", "res-cutout"}) || len(audioIDs) != 0 {
		t.Fatalf("AllReferencedMediaResources = (%v, %v)", imgIDs, audioIDs)
	}
	SanitizeCardMetadataForPublicShare("product", meta, func(storageKey, previewURL string) string {
		if storageKey != "" {
			return "https://share.example/" + storageKey
		}
		return previewURL
	})
	if _, exists := meta["sourceCardId"]; exists {
		t.Fatal("sourceCardId must be stripped on public share")
	}
	rawImages := meta["productCard"].(map[string]any)["images"].([]any)
	for _, item := range rawImages {
		m := item.(map[string]any)
		if _, hasKey := m["storageKey"]; hasKey {
			t.Fatalf("storageKey leaked in public share: %#v", m)
		}
		if !strings.HasPrefix(m["previewUrl"].(string), "https://share.example/") {
			t.Fatalf("previewUrl not rewritten: %#v", m)
		}
	}
}
