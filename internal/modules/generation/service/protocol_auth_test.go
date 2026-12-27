package service

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProtocolRequestPayloadReadsAndRewindsWithinLimit(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "https://example.com/v1/generate", strings.NewReader(`{"prompt":"hello"}`))
	req.GetBody = nil

	data, err := ProtocolRequestPayload(req)
	if err != nil {
		t.Fatalf("ProtocolRequestPayload error: %v", err)
	}
	if string(data) != `{"prompt":"hello"}` {
		t.Fatalf("payload = %q", string(data))
	}
	reread, err := io.ReadAll(req.Body)
	if err != nil || string(reread) != `{"prompt":"hello"}` {
		t.Fatalf("rewound body = %q err=%v", string(reread), err)
	}
}

func TestProtocolRequestPayloadRejectsOversizedBody(t *testing.T) {
	oversized := bytes.Repeat([]byte("a"), int(maxProtocolAuthPayloadBytes)+64)
	req := httptest.NewRequest(http.MethodPost, "https://example.com/v1/generate", bytes.NewReader(oversized))
	data, err := ProtocolRequestPayload(req)
	if err == nil || data != nil {
		t.Fatalf("oversized payload must fail, got len=%d err=%v", len(data), err)
	}
	if !strings.Contains(err.Error(), "超过大小限制") {
		t.Fatalf("unexpected oversized error: %v", err)
	}
}

func TestSignProtocolVolcengineV4MatchesCanonicalVector(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 12, 30, 45, 0, time.UTC)
	body := `{"prompt":"hello world","ratio":"16:9"}`
	req, err := http.NewRequest(http.MethodPost, "https://visual.volcengineapi.com:443/v1/cv?Action=CVProcess&Version=2022-08-31&q=hello+world", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Custom", "val1")
	req.Header.Set("User-Agent", "ignored-by-volc-v4")

	if err := SignProtocolVolcengineV4(req, "AK-TEST-123", "SK-SECRET-456", "cn-north-1", "cv", fixed); err != nil {
		t.Fatalf("SignProtocolVolcengineV4: %v", err)
	}
	const wantAuth = "HMAC-SHA256 Credential=AK-TEST-123/20260501/cn-north-1/cv/request, SignedHeaders=content-type;host;x-content-sha256;x-custom;x-date, Signature=c119e1383972b9d1301a0938d192cc4ccf6ba90c1223cabe248f6873d6945b31"
	const wantHash = "f226460b4f6b0a24cffbec8939df87709766d6838466bcae1a80dc9eb0102954"
	if got := req.Header.Get("Authorization"); got != wantAuth {
		t.Fatalf("Authorization = %q, want %q", got, wantAuth)
	}
	if got := req.Header.Get("X-Content-Sha256"); got != wantHash {
		t.Fatalf("X-Content-Sha256 = %q, want %q", got, wantHash)
	}
	if got := req.Header.Get("X-Date"); got != "20260501T123045Z" {
		t.Fatalf("X-Date = %q, want 20260501T123045Z", got)
	}
	// 请求体签名后应可继续读取。
	rewound, err := io.ReadAll(req.Body)
	if err != nil || string(rewound) != body {
		t.Fatalf("rewound body = %q err=%v", string(rewound), err)
	}
	// 缺少凭据或 service 必须报错。
	if err := SignProtocolVolcengineV4(req, "", "sk", "cn-north-1", "cv", fixed); err == nil {
		t.Fatal("missing ak should fail")
	}
	if err := SignProtocolVolcengineV4(req, "ak", "sk", "cn-north-1", "", fixed); err == nil {
		t.Fatal("missing service should fail")
	}
}
