package service

import (
	"strings"
	"testing"
)

// TestLogRedactionTable 表驱动锁定日志脱敏契约：任何新增敏感字段格式都必须被脱敏，
// 同时保留非敏感上下文用于排障。
func TestLogRedactionTable(t *testing.T) {
	longBase64 := strings.Repeat("A", 512)
	cases := []struct {
		name      string
		body      string
		url       string
		forbidden []string
	}{
		{
			name:      "authorization bearer header",
			body:      `{"headers":{"Authorization":"Bearer secret-token-123"},"prompt":"keep me"}`,
			forbidden: []string{"secret-token-123"},
		},
		{
			name:      "api key field",
			body:      `{"api_key":"sk-test-secret","nested":{"password":"p@ss"}}`,
			forbidden: []string{"sk-test-secret", "p@ss"},
		},
		{
			name:      "cookie field",
			body:      `{"Cookie":"session=abc123; theme=dark"}`,
			forbidden: []string{"abc123"},
		},
		{
			name:      "inline image data url",
			body:      `{"image":"data:image/png;base64,` + strings.Repeat("QUJD", 200) + `"}`,
			forbidden: []string{strings.Repeat("QUJD", 100)},
		},
		{
			name:      "long base64 string",
			body:      `{"payload":"` + longBase64 + `"}`,
			forbidden: []string{longBase64},
		},
		{
			name: "signed query url",
			url:  "https://s3.amazonaws.com/bucket/key?X-Amz-Signature=abcdef123456&X-Amz-Credential=AKIA%2F2026",
			// X-Amz-* query values must be redacted before storing upstream URL.
			forbidden: []string{"abcdef123456", "AKIA%2F2026"},
		},
		{
			name:      "userinfo url",
			url:       "https://user:secretpass@example.com/api?access_token=tok123",
			forbidden: []string{"secretpass", "tok123"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := ""
			if tc.body != "" {
				out = FormatStoredAPICallBody(RedactLogText(tc.body))
			}
			if tc.url != "" {
				out = RedactLogURL(tc.url)
			}
			for _, secret := range tc.forbidden {
				if strings.Contains(out, secret) {
					t.Fatalf("secret %q leaked in %q", secret, out)
				}
			}
		})
	}
}

func TestFormatStoredAPICallBodyKeepsSafePrompt(t *testing.T) {
	out := FormatStoredAPICallBody(RedactLogText(`{"prompt":"一只猫坐在窗边","authorization":"Bearer x"}`))
	if !strings.Contains(out, "一只猫坐在窗边") {
		t.Fatalf("safe prompt should be preserved: %q", out)
	}
	if strings.Contains(out, "Bearer x") {
		t.Fatalf("authorization leaked: %q", out)
	}
}
