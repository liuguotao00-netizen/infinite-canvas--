package protocol

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSplitAccessSecretPair(t *testing.T) {
	ak, sk, ok := SplitAccessSecretPair("AKID_VOLC:SK_VOLC:EXTRA")
	if !ok || ak != "AKID_VOLC" || sk != "SK_VOLC:EXTRA" {
		t.Fatalf("SplitAccessSecretPair = (%q, %q, %v)", ak, sk, ok)
	}
	for _, invalid := range []string{"", "ONLY_AK", ":ONLY_SK", "ONLY_AK:", " : "} {
		if _, _, ok := SplitAccessSecretPair(invalid); ok {
			t.Fatalf("SplitAccessSecretPair(%q) should fail", invalid)
		}
	}
}

func TestRequestPayloadReadsAndRewindsWithinLimit(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "https://example.com/v1/generate", strings.NewReader(`{"prompt":"hello"}`))
	req.GetBody = nil

	data, err := RequestPayload(req)
	if err != nil {
		t.Fatalf("RequestPayload error: %v", err)
	}
	if string(data) != `{"prompt":"hello"}` {
		t.Fatalf("payload = %q", string(data))
	}
	reread, err := io.ReadAll(req.Body)
	if err != nil || string(reread) != `{"prompt":"hello"}` {
		t.Fatalf("rewound body = %q err=%v", string(reread), err)
	}
}

func TestRequestPayloadRejectsOversizedBody(t *testing.T) {
	oversized := bytes.Repeat([]byte("a"), int(maxAuthPayloadBytes)+64)
	req := httptest.NewRequest(http.MethodPost, "https://example.com/v1/generate", bytes.NewReader(oversized))
	data, err := RequestPayload(req)
	if err == nil || data != nil {
		t.Fatalf("oversized payload must fail, got len=%d err=%v", len(data), err)
	}
	if !strings.Contains(err.Error(), "超过大小限制") {
		t.Fatalf("unexpected oversized error: %v", err)
	}
}

func TestSignVolcengineV4MatchesCanonicalVector(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 12, 30, 45, 0, time.UTC)
	body := `{"prompt":"hello world","ratio":"16:9"}`
	req, err := http.NewRequest(http.MethodPost, "https://visual.volcengineapi.com:443/v1/cv?Action=CVProcess&Version=2022-08-31&q=hello+world", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Custom", "val1")
	req.Header.Set("User-Agent", "ignored-by-volc-v4")

	if err := ApplyManifestAuth(req, "AK-TEST-123:SK-SECRET-456", ManifestAuth{
		Type:    "volcengine-v4",
		Region:  "cn-north-1",
		Service: "cv",
	}, fixed); err != nil {
		t.Fatalf("ApplyManifestAuth volcengine-v4: %v", err)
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
	rewound, err := io.ReadAll(req.Body)
	if err != nil || string(rewound) != body {
		t.Fatalf("rewound body = %q err=%v", string(rewound), err)
	}
	if err := SignVolcengineV4(req, "", "sk", "cn-north-1", "cv", fixed); err == nil {
		t.Fatal("missing ak should fail")
	}
	if err := SignVolcengineV4(req, "ak", "sk", "cn-north-1", "", fixed); err == nil {
		t.Fatal("missing service should fail")
	}
}

func TestApplyBuiltinFormatAuth(t *testing.T) {
	reqOpenAI := httptest.NewRequest(http.MethodPost, "https://example.com/v1/chat/completions", nil)
	ApplyBuiltinFormatAuth(reqOpenAI, "openai", "sk-123")
	if got := reqOpenAI.Header.Get("Authorization"); got != "Bearer sk-123" {
		t.Fatalf("openai header = %q", got)
	}

	reqGemini := httptest.NewRequest(http.MethodPost, "https://example.com/v1beta/models", nil)
	ApplyBuiltinFormatAuth(reqGemini, "gemini", "gm-123")
	if got := reqGemini.Header.Get("x-goog-api-key"); got != "gm-123" {
		t.Fatalf("gemini header = %q", got)
	}

	reqClaude := httptest.NewRequest(http.MethodPost, "https://example.com/v1/messages", nil)
	ApplyBuiltinFormatAuth(reqClaude, "claude-api", "cl-123")
	if got := reqClaude.Header.Get("x-api-key"); got != "cl-123" {
		t.Fatalf("claude header = %q", got)
	}
	if got := reqClaude.Header.Get("anthropic-version"); got != "2023-06-01" {
		t.Fatalf("anthropic-version = %q", got)
	}
}

func TestAuthGuardsNilRequestAndNilURL(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	nilURLReq := &http.Request{Method: http.MethodPost, Header: make(http.Header)}

	// ApplyBuiltinFormatAuth 无 error 返回值，遇到 nil 或 req.URL == nil 必须安全无副作用返回。
	ApplyBuiltinFormatAuth(nil, "openai", "sk-123")
	ApplyBuiltinFormatAuth(nilURLReq, "openai", "sk-123")
	if got := nilURLReq.Header.Get("Authorization"); got != "" {
		t.Fatalf("nil URL request should not be mutated, got Authorization=%q", got)
	}

	for _, req := range []*http.Request{nil, nilURLReq} {
		if err := ApplyManifestAuth(req, "sk-123", ManifestAuth{Type: "bearer"}, fixed); err == nil {
			t.Fatal("ApplyManifestAuth must fail on nil req or nil URL")
		}
		if err := SignVolcengineV4(req, "ak", "sk", "cn-north-1", "cv", fixed); err == nil {
			t.Fatal("SignVolcengineV4 must fail on nil req or nil URL")
		}
		if err := signAWSV4(req, "ak", "sk", ManifestAuth{Region: "us-east-1", Service: "bedrock"}, fixed); err == nil {
			t.Fatal("signAWSV4 must fail on nil req or nil URL")
		}
		if err := signTC3(req, "ak", "sk", ManifestAuth{Service: "hunyuan"}, fixed); err == nil {
			t.Fatal("signTC3 must fail on nil req or nil URL")
		}
	}
}

func TestApplyManifestAuthRejectsEmptyCredential(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		auth ManifestAuth
	}{
		{"bearer", ManifestAuth{Type: "bearer"}},
		{"header", ManifestAuth{Type: "header", Header: "X-API-Key"}},
		{"query", ManifestAuth{Type: "query", Query: "api_key"}},
		{"basic", ManifestAuth{Type: "basic"}},
		{"basic_with_username", ManifestAuth{Type: "basic", Username: "fixed-user"}},
		{"anthropic", ManifestAuth{Type: "anthropic"}},
		{"gemini", ManifestAuth{Type: "gemini"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://example.com/v1/test", nil)
			err := ApplyManifestAuth(req, "   ", tc.auth, fixed)
			if err == nil {
				t.Fatalf("%s with empty credential must return error", tc.name)
			}
			if got := req.Header.Get("Authorization"); got != "" {
				t.Fatalf("empty credential must not set Authorization, got %q", got)
			}
			if got := req.URL.RawQuery; got != "" {
				t.Fatalf("empty credential must not set query, got %q", got)
			}
		})
	}

	// none 与未声明类型仍允许空密钥无错通过。
	reqNone := httptest.NewRequest(http.MethodGet, "https://example.com/v1/public", nil)
	if err := ApplyManifestAuth(reqNone, "", ManifestAuth{Type: "none"}, fixed); err != nil {
		t.Fatalf("auth type none must succeed: %v", err)
	}
	reqImplicit := httptest.NewRequest(http.MethodGet, "https://example.com/v1/public", nil)
	if err := ApplyManifestAuth(reqImplicit, "", ManifestAuth{}, fixed); err != nil {
		t.Fatalf("implicit empty auth type with empty key must succeed: %v", err)
	}
}

func TestStripVolcengineDefaultPortIPv6(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"[::1]:443", "[::1]"},
		{"[::1]:80", "[::1]"},
		{"[::1]:8443", "[::1]:8443"},
		{"[2001:db8::1]", "[2001:db8::1]"},
		{"visual.volcengineapi.com:443", "visual.volcengineapi.com"},
		{"visual.volcengineapi.com:80", "visual.volcengineapi.com"},
		{"visual.volcengineapi.com:8080", "visual.volcengineapi.com:8080"},
		{"visual.volcengineapi.com", "visual.volcengineapi.com"},
	}
	for _, tc := range tests {
		if got := stripVolcengineDefaultPort(tc.in); got != tc.want {
			t.Fatalf("stripVolcengineDefaultPort(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSignAWSV4AndTC3RespectReqHostAndMultiValueHeaders(t *testing.T) {
	fixed := time.Date(2026, 5, 1, 12, 30, 45, 0, time.UTC)

	// AWS SigV4：优先尊重 req.Host（剥离默认端口 :443），支持从 req.Host 推断 region，并正确拼接多值 Header。
	reqA, err := http.NewRequest(http.MethodPost, "https://127.0.0.1:443/model/invoke", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	reqA.Host = "bedrock-runtime.us-west-2.amazonaws.com:443"
	reqA.Header.Add("X-Custom", "  foo   bar ")
	reqA.Header.Add("X-Custom", "baz")

	reqB, err := http.NewRequest(http.MethodPost, "https://bedrock-runtime.us-west-2.amazonaws.com/model/invoke", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	reqB.Header.Set("X-Custom", "foo bar,baz")

	authAWS := ManifestAuth{Type: "aws-sigv4", Service: "bedrock"}
	if err := ApplyManifestAuth(reqA, "AK_AWS:SK_AWS", authAWS, fixed); err != nil {
		t.Fatalf("signAWSV4 reqA: %v", err)
	}
	if err := ApplyManifestAuth(reqB, "AK_AWS:SK_AWS", authAWS, fixed); err != nil {
		t.Fatalf("signAWSV4 reqB: %v", err)
	}
	if reqA.Header.Get("Authorization") != reqB.Header.Get("Authorization") {
		t.Fatalf("AWS SigV4 mismatch:\nA=%s\nB=%s", reqA.Header.Get("Authorization"), reqB.Header.Get("Authorization"))
	}
	if !strings.Contains(reqA.Header.Get("Authorization"), "/us-west-2/bedrock/aws4_request") {
		t.Fatalf("expected region inferred from req.Host, got %s", reqA.Header.Get("Authorization"))
	}

	// TC3：优先尊重 req.Host 并剥离默认端口 :443，多值 Content-Type 合并一致。
	tcA, err := http.NewRequest(http.MethodPost, "https://127.0.0.1:443/", strings.NewReader(`{"Action":"Chat"}`))
	if err != nil {
		t.Fatal(err)
	}
	tcA.Host = "hunyuan.tencentcloudapi.com:443"
	tcA.Header.Add("Content-Type", "application/json")
	tcA.Header.Add("Content-Type", "charset=utf-8")

	tcB, err := http.NewRequest(http.MethodPost, "https://hunyuan.tencentcloudapi.com/", strings.NewReader(`{"Action":"Chat"}`))
	if err != nil {
		t.Fatal(err)
	}
	tcB.Header.Set("Content-Type", "application/json,charset=utf-8")

	authTC3 := ManifestAuth{Type: "tc3", Service: "hunyuan", Region: "ap-guangzhou"}
	if err := ApplyManifestAuth(tcA, "SID_TC:SKEY_TC", authTC3, fixed); err != nil {
		t.Fatalf("signTC3 tcA: %v", err)
	}
	if err := ApplyManifestAuth(tcB, "SID_TC:SKEY_TC", authTC3, fixed); err != nil {
		t.Fatalf("signTC3 tcB: %v", err)
	}
	if tcA.Header.Get("Authorization") != tcB.Header.Get("Authorization") {
		t.Fatalf("TC3 signature mismatch:\nA=%s\nB=%s", tcA.Header.Get("Authorization"), tcB.Header.Get("Authorization"))
	}
}
