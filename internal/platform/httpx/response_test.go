package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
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

func TestFailErrorMasksAdminConfigAndIncludesRequestID(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-ID", "req-test-1234")
	err := kernel.BadRequest("成本价档未配置").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	FailError(rec, err)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var envelope Response
	if decErr := json.Unmarshal(rec.Body.Bytes(), &envelope); decErr != nil {
		t.Fatal(decErr)
	}
	if envelope.Msg != "当前模型暂不可用，请联系管理员处理" {
		t.Fatalf("msg = %q", envelope.Msg)
	}
	if envelope.RequestID != "req-test-1234" {
		t.Fatalf("requestId = %q, want req-test-1234", envelope.RequestID)
	}
	if strings.Contains(rec.Body.String(), "成本价档") {
		t.Fatalf("admin detail leaked in response: %s", rec.Body.String())
	}
}

func TestSafeCSVRowEscapesFormula(t *testing.T) {
	row := SafeCSVRow([]string{"=1+1", "@cmd", "plain"})
	if row[0] != "'=1+1" || row[1] != "'@cmd" || row[2] != "plain" {
		t.Fatalf("row = %v", row)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestFailErrorClientCancelReturns499WithEnvelopeAndWarnLog(t *testing.T) {
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	// 1. FailError 遇到 context.Canceled / broken pipe / conn reset / ErrAbortHandler 均返回 499 + 非空标准信封 + WARN 日志，绝不静默返 200 空体。
	for _, errCase := range []error{
		context.Canceled,
		fmt.Errorf("query aborted: %w", context.Canceled),
		fmt.Errorf("write tcp: %w", syscall.EPIPE),
		fmt.Errorf("read tcp: %w", syscall.ECONNRESET),
		http.ErrAbortHandler,
		errors.New("write tcp 127.0.0.1:8080: broken pipe"),
	} {
		logBuf.Reset()
		rec := httptest.NewRecorder()
		rec.Header().Set("X-Request-ID", "req-499-test")
		FailError(rec, errCase)
		if rec.Code != kernel.CodeClientClosedRequest {
			t.Fatalf("cancel/disconnect err %v status = %d, want 499", errCase, rec.Code)
		}
		var env Response
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("cancel/disconnect err %v invalid JSON body %q: %v", errCase, rec.Body.String(), err)
		}
		if env.Code != 1 || env.Reason != string(kernel.ReasonClientCanceled) || env.Msg == "" || env.RequestID != "req-499-test" {
			t.Fatalf("cancel/disconnect err %v unexpected envelope: %+v", errCase, env)
		}
		if !strings.Contains(logBuf.String(), "level=WARN") {
			t.Fatalf("cancel/disconnect err %v should log WARN, got %s", errCase, logBuf.String())
		}
		if strings.Contains(logBuf.String(), "level=ERROR") {
			t.Fatalf("cancel/disconnect err %v must not log ERROR, got %s", errCase, logBuf.String())
		}
	}

	// 2. 4xx 业务 AppError 即使 Cause 为 context.Canceled，仍按业务 4xx 输出，不被 499 覆盖。
	logBuf.Reset()
	bizRec := httptest.NewRecorder()
	FailError(bizRec, kernel.NewBusinessErrorWithCause(kernel.ReasonConflict, "业务冲突", context.Canceled))
	if bizRec.Code != http.StatusConflict {
		t.Fatalf("4xx AppError with canceled cause status = %d, want 409", bizRec.Code)
	}

	// 3. DecodeJSON 读 body 遇 context.Canceled 统一回落 FailError 返回 499 + 非空标准信封。
	logBuf.Reset()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	decReq := httptest.NewRequest(http.MethodPost, "/api/v1/test", errReader{err: context.Canceled}).WithContext(ctx)
	decRec := httptest.NewRecorder()
	var dst decodeTestDTO
	if err := DecodeJSON(decRec, decReq, &dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("DecodeJSON err = %v, want context.Canceled", err)
	}
	if decRec.Code != kernel.CodeClientClosedRequest || decRec.Body.Len() == 0 {
		t.Fatalf("DecodeJSON cancel status=%d body=%q, want 499 with JSON envelope", decRec.Code, decRec.Body.String())
	}
	if strings.Contains(logBuf.String(), "level=ERROR") {
		t.Fatalf("DecodeJSON cancel must not log ERROR, got %s", logBuf.String())
	}

	// 4. 对照组：context.DeadlineExceeded 与普通内部错误仍必须输出 500 JSON 并记录 ERROR。
	logBuf.Reset()
	r3 := httptest.NewRecorder()
	FailError(r3, context.DeadlineExceeded)
	if r3.Code != http.StatusInternalServerError || !strings.Contains(logBuf.String(), "level=ERROR") {
		t.Fatalf("deadline exceeded should return 500 + ERROR log, got status=%d log=%s", r3.Code, logBuf.String())
	}
}
