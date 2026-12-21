package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mfncanvas/internal/platform/kernel"
)

type decodeTestDTO struct {
	Name string `json:"name" validate:"required"`
	Age  int    `json:"age" validate:"gte=0"`
}

func TestDecodeJSONStrictAndValidated(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"alice","unknown":1}`))
	var dst decodeTestDTO
	if err := DecodeJSON(rec, req, &dst); err == nil {
		t.Fatal("unknown field must be rejected")
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	var envelope Response
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Reason != "invalid_argument" {
		t.Fatalf("envelope = %+v err=%v", envelope, err)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":""}`))
	if err := DecodeJSON(rec, req, &dst); err == nil {
		t.Fatal("validation must fail")
	}
}

func TestDecodeJSONBodyLimit(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+strings.Repeat("a", 64)+`"}`))
	var dst decodeTestDTO
	if err := DecodeJSONWithLimit(rec, req, &dst, 32); err == nil {
		t.Fatal("oversized body must fail")
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestFailErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		status     int
		reason     string
		msg        string
		forbidBody string
	}{
		{
			name:   "app error",
			err:    &kernel.AppError{Status: 409, Reason: kernel.ReasonCanvasRevisionConflict, Message: "revision conflict", Details: map[string]any{"currentRevision": 3}},
			status: 409,
			reason: "canvas_revision_conflict",
			msg:    "revision conflict",
		},
		{
			name:   "business error with stable reason",
			err:    kernel.NewBusinessError(kernel.ReasonDailyUploadExceeded, "quota"),
			status: http.StatusTooManyRequests,
			reason: "daily_upload_exceeded",
			msg:    "quota",
		},
		{
			name:       "unknown error",
			err:        errors.New("secret sql detail"),
			status:     500,
			reason:     "internal",
			msg:        "内部错误",
			forbidBody: "secret sql detail",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			FailError(rec, tc.err)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			var envelope Response
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if envelope.Reason != tc.reason || envelope.Msg != tc.msg {
				t.Fatalf("envelope = %+v", envelope)
			}
			if envelope.Data != nil {
				if data, ok := envelope.Data.(map[string]any); ok {
					if _, has := data["errorCode"]; has {
						t.Fatal("data.errorCode must not be emitted")
					}
					if _, has := data["reason"]; has {
						t.Fatal("data.reason must not be emitted")
					}
				}
			}
			if tc.forbidBody != "" && strings.Contains(rec.Body.String(), tc.forbidBody) {
				t.Fatal("internal error leaked to response")
			}
			if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("security headers missing: %v", rec.Header())
			}
		})
	}
}

func TestSafeCSVRowEscapesFormula(t *testing.T) {
	row := SafeCSVRow([]string{"=1+1", "@cmd", "plain"})
	if row[0] != "'=1+1" || row[1] != "'@cmd" || row[2] != "plain" {
		t.Fatalf("row = %v", row)
	}
}
