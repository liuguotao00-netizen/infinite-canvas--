package protocol

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func TestFrozenProtocolConstantsAndSignatures(t *testing.T) {
	if ControlProtocolVersion != "mfn.bridge.control/v1" {
		t.Fatalf("unexpected ControlProtocolVersion: %s", ControlProtocolVersion)
	}
	if CapabilityProtocolVersion != "mfn.bridge.capability/v1" {
		t.Fatalf("unexpected CapabilityProtocolVersion: %s", CapabilityProtocolVersion)
	}

	if got := string(PairingExchangeMessage("mfdc_1", "https://mfn.example.com", 1700000000)); got != "mfn-bridge-pair/v1\x00mfdc_1\x00https://mfn.example.com\x001700000000" {
		t.Fatalf("unexpected PairingExchangeMessage: %q", got)
	}
	if got := string(TokenRefreshMessage("dev_1", "hash_r", 1700000001)); got != "mfn-bridge-refresh/v1\x00dev_1\x00hash_r\x001700000001" {
		t.Fatalf("unexpected TokenRefreshMessage: %q", got)
	}
	if got := string(ConnectProofMessage("dev_1", "hash_a", 1700000002)); got != "mfn-bridge-connect/v1\x00dev_1\x00hash_a\x001700000002" {
		t.Fatalf("unexpected ConnectProofMessage: %q", got)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	msg := ConnectProofMessage("dev_9", HashToken("mfba_tok"), 1700000100)
	sigB64 := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, msg))
	if err := VerifySignature(pubB64, msg, sigB64); err != nil {
		t.Fatalf("VerifySignature failed: %v", err)
	}
}

func TestThirteenFirstClassCanvasNodeTypesAndServerHello(t *testing.T) {
	expected := []string{
		"image", "panorama", "text", "config", "video", "audio",
		"colorgrade", "media-conversion", "director", "group", "note", "character", "product",
	}
	if len(ValidCanvasNodeTypes) != 13 {
		t.Fatalf("expected 13 node types, got %d", len(ValidCanvasNodeTypes))
	}
	for _, nt := range expected {
		if !IsValidCanvasNodeType(nt) {
			t.Fatalf("node type %q must be valid", nt)
		}
	}
	if IsValidCanvasNodeType("drama") || IsValidCanvasNodeType("unknown") {
		t.Fatal("unsupported legacy node type must be rejected")
	}

	var hello ServerHelloPayload
	rawHello := []byte(`{"deviceId":"brd_1","connectionEpoch":7,"heartbeatInterval":15,"protocol":"mfn.bridge.control/v1"}`)
	if err := json.Unmarshal(rawHello, &hello); err != nil {
		t.Fatalf("unmarshal ServerHelloPayload failed: %v", err)
	}
	if hello.DeviceID != "brd_1" || hello.ConnectionEpoch != 7 || hello.HeartbeatInterval != 15 || hello.Protocol != ControlProtocolVersion {
		t.Fatalf("unexpected ServerHelloPayload: %+v", hello)
	}
}

func TestValidateCapabilitySnapshotRejectsPathAndSecretLeak(t *testing.T) {
	for _, leaked := range []string{
		"/Users/alice/bin/ffmpeg",
		"/home/ubuntu/bin/ffmpeg",
		`C:\Users\Alice\ffmpeg.exe`,
		`c:\users\alice\ffmpeg.exe`,
	} {
		snap := CapabilitySnapshot{
			Protocol:      CapabilityProtocolVersion,
			GrantRevision: 1,
			Probe: ProbeSummary{
				OS:            "darwin",
				Arch:          "arm64",
				DetectedTools: map[string]string{"ffmpeg": leaked},
			},
			TrustProfile: TrustProfileSummary{
				GrantRevision: 1,
			},
			ObservedAt: time.Now().UTC(),
		}
		if err := ValidateCapabilitySnapshot(&snap); err == nil {
			t.Fatalf("expected user home path leak %q in DetectedTools to be rejected", leaked)
		}
	}
}
