package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type decodeContractTestDTO struct {
	Name  string `json:"name" validate:"required"`
	Count int    `json:"count" validate:"gte=0"`
}

func decodeEnvelope(t *testing.T, recorder *httptest.ResponseRecorder) Response {
	t.Helper()
	var envelope Response
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("invalid json envelope: %v body=%s", err, recorder.Body.String())
	}
	return envelope
}

func TestDecodeJSONStrictRules(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantReason string
		wantSubstr string
	}{
		{name: "valid", body: `{"name":"ok","count":2}`, wantStatus: http.StatusOK},
		{name: "unknown field", body: `{"name":"ok","unknown":1}`, wantStatus: http.StatusBadRequest, wantSubstr: "未知字段"},
		{name: "multiple json values", body: `{"name":"ok"}{"name":"second"}`, wantStatus: http.StatusBadRequest, wantSubstr: "单个 JSON"},
		{name: "empty body", body: ``, wantStatus: http.StatusBadRequest},
		{name: "validate required field", body: `{"count":1}`, wantStatus: http.StatusBadRequest, wantSubstr: "Name 校验失败"},
		{name: "validate range field", body: `{"name":"ok","count":-1}`, wantStatus: http.StatusBadRequest, wantSubstr: "Count 校验失败"},
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(testCase.body))
			var dst decodeContractTestDTO
			err := DecodeJSON(recorder, request, &dst)
			if testCase.wantStatus == http.StatusOK {
				if err != nil {
					t.Fatalf("unexpected decode error: %v", err)
				}
				if dst.Name != "ok" || dst.Count != 2 {
					t.Fatalf("decoded = %+v", dst)
				}
				return
			}
			if err == nil {
				t.Fatal("expected decode failure")
			}
			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
			}
			envelope := decodeEnvelope(t, recorder)
			if envelope.Reason != "invalid_argument" {
				t.Fatalf("top-level reason = %q body=%s", envelope.Reason, recorder.Body.String())
			}
			if testCase.wantSubstr != "" && !strings.Contains(envelope.Msg, testCase.wantSubstr) {
				t.Fatalf("msg = %q does not contain %q", envelope.Msg, testCase.wantSubstr)
			}
		})
	}
}

func TestDecodeJSONBodySizeLimit(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"name":"`+strings.Repeat("a", 200)+`"}`))
	var dst decodeContractTestDTO
	if err := DecodeJSONWithLimit(recorder, request, &dst, 64); err == nil {
		t.Fatal("expected limit failure")
	}
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", recorder.Code)
	}
	if envelope := decodeEnvelope(t, recorder); !strings.Contains(envelope.Msg, "大小限制") {
		t.Fatalf("msg = %q", envelope.Msg)
	}
}

func TestDecodeJSONRejectsNonPointerTarget(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"name":"ok"}`))
	if err := DecodeJSON(recorder, request, decodeContractTestDTO{}); err == nil {
		t.Fatal("non pointer target must fail")
	}
}

func TestDecodeJSONAllowsSliceTargetsAndValidatesElements(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`[{"name":"a","count":1},{"name":"b","count":2}]`))
	var dst []decodeContractTestDTO
	if err := DecodeJSON(recorder, request, &dst); err != nil {
		t.Fatalf("slice decode should pass: %v", err)
	}
	if len(dst) != 2 || dst[1].Name != "b" {
		t.Fatalf("decoded = %+v", dst)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`[{"name":"a","count":-1}]`))
	if err := DecodeJSON(recorder, request, &dst); err == nil {
		t.Fatal("invalid slice element must be rejected")
	}
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", recorder.Code)
	}
	if envelope := decodeEnvelope(t, recorder); envelope.Reason != "invalid_argument" || !strings.Contains(envelope.Msg, "Count") {
		t.Fatalf("envelope = %+v", envelope)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`[{"name":"a","unknown":1}]`))
	if err := DecodeJSON(recorder, request, &dst); err == nil {
		t.Fatal("unknown slice element field must be rejected")
	}
}

func TestDecodeOptionalJSONAllowsEmptyAndRejectsTrailing(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(""))
	var dst decodeContractTestDTO
	if err := DecodeOptionalJSON(recorder, request, &dst); err != nil {
		t.Fatalf("empty optional body should pass: %v", err)
	}
	if recorder.Code != http.StatusOK {
		t.Fatalf("empty optional body wrote status=%d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"name":"ok"}{"name":"second"}`))
	if err := DecodeOptionalJSON(recorder, request, &dst); err == nil {
		t.Fatal("trailing second JSON value must be rejected")
	}
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("trailing status = %d", recorder.Code)
	}
	if envelope := decodeEnvelope(t, recorder); envelope.Reason != "invalid_argument" {
		t.Fatalf("reason = %q", envelope.Reason)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"name":"ok","extra":1}`))
	if err := DecodeOptionalJSON(recorder, request, &dst); err == nil {
		t.Fatal("unknown field must be rejected in optional decode")
	}
}
