package service

import (
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/config"
)

func TestPrepareGenerationPolicySecretGuardAndNormalize(t *testing.T) {
	origKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "test-encrypt-key-for-generation-policy-32bytes"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = origKey })

	now := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	in := DefaultGenerationPolicy()
	in.ImageCompress.MinTriggerKB = 2048
	in.ImageCompress.MaxLongSidePx = 3072
	in.Moderation.Enabled = true
	in.Moderation.BlockedKeywords = []string{"  违禁词A ", "违禁词a", "违禁词B"}
	in.Moderation.RemoteEnabled = true
	in.Moderation.RemoteEndpointURL = "https://1.1.1.1/v1/moderations"
	in.Moderation.RemoteAPIKey = "sk-mod-secret-123"

	raw, pub, err := PrepareGenerationPolicyForSave(nil, in, "admin-1", now)
	if err != nil {
		t.Fatalf("PrepareGenerationPolicyForSave: %v", err)
	}
	if pub.Moderation.RemoteAPIKey != "" || !pub.Moderation.RemoteAPIKeySet {
		t.Fatalf("public view must hide plaintext key and set RemoteAPIKeySet=true: %+v", pub.Moderation)
	}
	if len(pub.Moderation.BlockedKeywords) != 2 {
		t.Fatalf("keywords must deduplicate case-insensitively, got %+v", pub.Moderation.BlockedKeywords)
	}

	// 未改 URL 且未传新 Key 时，允许保留原加密密钥。
	in2 := pub
	in2.Moderation.RemoteAPIKey = ""
	raw2, pub2, err := PrepareGenerationPolicyForSave(raw, in2, "admin-1", now.Add(time.Minute))
	if err != nil || !pub2.Moderation.RemoteAPIKeySet {
		t.Fatalf("keeping same endpoint should preserve key: err=%v, pub=%+v", err, pub2)
	}

	// 修改 RemoteEndpointURL 时未重填 Key 且未显式清除旧 Key 必须拒绝（防密钥外泄）。
	in3 := pub2
	in3.Moderation.RemoteEndpointURL = "https://93.184.216.34/v1/moderations"
	if _, _, err := PrepareGenerationPolicyForSave(raw2, in3, "admin-1", now.Add(2*time.Minute)); err == nil {
		t.Fatal("changing remoteEndpointUrl without new key or clear flag must fail")
	}

	// 拒绝内网/环回地址防 SSRF。
	in4 := generationdto.GenerationPolicySetting{
		ImageCompress: DefaultGenerationPolicy().ImageCompress,
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:           true,
			RemoteEnabled:     true,
			RemoteEndpointURL: "http://127.0.0.1:8080/v1/moderations",
			RemoteAPIKey:      "sk-test",
		},
	}
	if _, _, err := PrepareGenerationPolicyForSave(nil, in4, "admin-1", now); err == nil {
		t.Fatal("loopback moderation endpoint must be rejected by outbound SSRF guard")
	}
}
