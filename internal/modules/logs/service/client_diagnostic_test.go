package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
)

func TestComputeDiagnosticFingerprintPrefersLatestCrashAndError(t *testing.T) {
	t.Run("前置旧404与尾部最新ErrorBoundary崩溃时指纹命中尾部最新崩溃", func(t *testing.T) {
		old404 := logsdto.ClientDiagnosticEvent{
			ID:         "ev-old-404",
			Level:      "error",
			Category:   "request",
			Code:       "HTTP_404",
			HTTPStatus: 404,
			Message:    "GET /api/v1/assets/missing 404 Not Found",
		}
		latestBoundaryCrash := logsdto.ClientDiagnosticEvent{
			ID:       "ev-latest-boundary",
			Level:    "error",
			Category: "runtime",
			Code:     "react_render_error",
			Message:  "TypeError: Cannot read properties of undefined (reading 'nodes')\nat CanvasStage",
		}

		got := ComputeDiagnosticFingerprint("/canvas/proj-1", "", []logsdto.ClientDiagnosticEvent{
			old404,
			{ID: "ev-info", Level: "info", Category: "sync", Message: "autosave ok"},
			latestBoundaryCrash,
		})
		wantCrashOnly := ComputeDiagnosticFingerprint("/canvas/proj-1", "", []logsdto.ClientDiagnosticEvent{
			latestBoundaryCrash,
		})
		want404Only := ComputeDiagnosticFingerprint("/canvas/proj-1", "", []logsdto.ClientDiagnosticEvent{
			old404,
		})
		if got != wantCrashOnly {
			t.Fatalf("fingerprint = %q, want latest ErrorBoundary crash fingerprint %q (not old 404 %q)", got, wantCrashOnly, want404Only)
		}
		if got == want404Only {
			t.Fatalf("fingerprint was hijacked by earlier 404: %q", got)
		}
	})

	t.Run("画布单节点ErrorBoundary崩溃同样高于早期404且多个崩溃取最新", func(t *testing.T) {
		olderCrash := logsdto.ClientDiagnosticEvent{
			ID:       "ev-crash-1",
			Level:    "error",
			Category: "runtime",
			Code:     "window_error",
			Message:  "Older runtime error",
		}
		newerNodeBoundary := logsdto.ClientDiagnosticEvent{
			ID:       "ev-crash-2",
			Level:    "error",
			Category: "canvas",
			Code:     "node_render_error",
			Message:  "Node renderer threw RangeError",
		}
		trailing404 := logsdto.ClientDiagnosticEvent{
			ID:         "ev-trailing-404",
			Level:      "error",
			Category:   "request",
			Code:       "HTTP_404",
			HTTPStatus: 404,
			Message:    "Trailing secondary 404",
		}

		got := ComputeDiagnosticFingerprint("/canvas/proj-2", "", []logsdto.ClientDiagnosticEvent{
			olderCrash,
			newerNodeBoundary,
			trailing404,
		})
		want := ComputeDiagnosticFingerprint("/canvas/proj-2", "", []logsdto.ClientDiagnosticEvent{
			newerNodeBoundary,
		})
		if got != want {
			t.Fatalf("fingerprint = %q, want latest crash event %q", got, want)
		}
	})

	t.Run("无崩溃事件时倒序取最新error而非早期404", func(t *testing.T) {
		old404 := logsdto.ClientDiagnosticEvent{
			ID:       "ev-1",
			Level:    "error",
			Category: "request",
			Code:     "HTTP_404",
			Message:  "Old missing resource",
		}
		latest502 := logsdto.ClientDiagnosticEvent{
			ID:       "ev-2",
			Level:    "error",
			Category: "request",
			Code:     "HTTP_502",
			Message:  "Upstream gateway failure",
		}

		got := ComputeDiagnosticFingerprint("/canvas/proj-3", "", []logsdto.ClientDiagnosticEvent{
			old404,
			latest502,
		})
		want := ComputeDiagnosticFingerprint("/canvas/proj-3", "", []logsdto.ClientDiagnosticEvent{
			latest502,
		})
		if got != want {
			t.Fatalf("fingerprint = %q, want latest error %q", got, want)
		}
	})

	t.Run("空summary时回退采用最新崩溃事件首行而非最旧事件", func(t *testing.T) {
		rec := BuildClientDiagnosticReport("u1", "alice", logsdto.CreateClientDiagnosticReportRequest{
			Route: "/canvas/proj-4",
			Events: []logsdto.ClientDiagnosticEvent{
				{ID: "e1", Level: "error", Category: "request", Code: "HTTP_404", Message: "Old 404 message"},
				{ID: "e2", Level: "error", Category: "runtime", Code: "react_render_error", Message: "White screen crash\nstack line 2"},
			},
		}, time.Now().UTC())
		if rec.Summary != "White screen crash" {
			t.Fatalf("summary = %q, want %q", rec.Summary, "White screen crash")
		}
	})
}

func TestMarshalBoundedDiagnosticPayloadRetainsLatestTailOn64KiBOverflow(t *testing.T) {
	t.Run("二阶段纯error超64KiB时丢弃头部最早事件并保留尾部最新事件", func(t *testing.T) {
		const total = 100
		events := make([]logsdto.ClientDiagnosticEvent, 0, total)
		for i := 0; i < total; i++ {
			events = append(events, logsdto.ClientDiagnosticEvent{
				ID:       fmt.Sprintf("err-%03d", i),
				Level:    "error",
				Category: "runtime",
				Code:     "react_render_error",
				Message:  fmt.Sprintf("Crash #%03d", i),
				Detail:   strings.Repeat("Z", 1200),
			})
		}

		rec := BuildClientDiagnosticReport("u1", "alice", logsdto.CreateClientDiagnosticReportRequest{
			Route:   "/canvas/p-overflow",
			Context: map[string]any{"release": "v5.2.0"},
			Events:  events,
		}, time.Now().UTC())
		if len(rec.PayloadJSON) > MaxClientDiagnosticPayloadBytes {
			t.Fatalf("payload_json len = %d > %d", len(rec.PayloadJSON), MaxClientDiagnosticPayloadBytes)
		}

		decoded := DecodeClientDiagnosticPayload(rec.PayloadJSON)
		kept := len(decoded.Events)
		if kept == 0 || kept >= total {
			t.Fatalf("expected partial tail truncation, got kept=%d out of %d", kept, total)
		}
		if decoded.Events[0].ID == "err-000" {
			t.Fatalf("oldest head event err-000 should have been dropped, got first=%q", decoded.Events[0].ID)
		}
		wantStart := total - kept
		if decoded.Events[0].ID != fmt.Sprintf("err-%03d", wantStart) {
			t.Fatalf("first retained event = %q, want %q", decoded.Events[0].ID, fmt.Sprintf("err-%03d", wantStart))
		}
		if decoded.Events[kept-1].ID != fmt.Sprintf("err-%03d", total-1) {
			t.Fatalf("last retained event = %q, want %q", decoded.Events[kept-1].ID, fmt.Sprintf("err-%03d", total-1))
		}
	})

	t.Run("三阶段超大context触发兜底裁剪时同样保留尾部最新事件", func(t *testing.T) {
		bigCtx := make(map[string]any, 60)
		for i := 0; i < 60; i++ {
			items := make([]any, 0, 10)
			for j := 0; j < 10; j++ {
				items = append(items, strings.Repeat("C", 450))
			}
			bigCtx[fmt.Sprintf("k_%02d", i)] = items
		}
		const total = 80
		events := make([]logsdto.ClientDiagnosticEvent, 0, total)
		for i := 0; i < total; i++ {
			events = append(events, logsdto.ClientDiagnosticEvent{
				ID:       fmt.Sprintf("tail-%03d", i),
				Level:    "error",
				Category: "runtime",
				Code:     "window_error",
				Message:  fmt.Sprintf("Window error #%03d", i),
				Detail:   strings.Repeat("E", 1200),
			})
		}

		raw := marshalBoundedDiagnosticPayload(bigCtx, events)
		if len(raw) > MaxClientDiagnosticPayloadBytes {
			t.Fatalf("fallback payload len = %d > %d", len(raw), MaxClientDiagnosticPayloadBytes)
		}
		decoded := DecodeClientDiagnosticPayload(raw)
		if truncated, ok := decoded.Context["truncated"].(bool); !ok || !truncated {
			t.Fatalf("expected fallback truncated context, got %+v", decoded.Context)
		}
		kept := len(decoded.Events)
		if kept == 0 || kept >= total {
			t.Fatalf("expected partial tail events under fallback context, got kept=%d", kept)
		}
		if decoded.Events[0].ID == "tail-000" {
			t.Fatalf("oldest event tail-000 must be dropped, got first=%q", decoded.Events[0].ID)
		}
		if decoded.Events[kept-1].ID != fmt.Sprintf("tail-%03d", total-1) {
			t.Fatalf("newest event must be preserved, got last=%q want %q", decoded.Events[kept-1].ID, fmt.Sprintf("tail-%03d", total-1))
		}
	})
}
