package taskstate

import (
	"errors"
	"fmt"
	"testing"
)

func TestClassifySubmissionAndRefund(t *testing.T) {
	tests := []struct {
		name      string
		status    TaskStatus
		dispatch  string
		requestID string
		want      Submission
		refund    bool
		confirmed bool
		refundC   bool
	}{
		{"排队空状态", TaskStatusQueued, "", "", SubmissionNotSubmitted, true, true, true},
		{"排队pending", TaskStatusQueued, DispatchPending, "", SubmissionNotSubmitted, true, true, true},
		{"排队sending", TaskStatusQueued, DispatchSending, "", SubmissionUnknown, false, true, true},
		{"排队unknown", TaskStatusQueued, DispatchUnknown, "", SubmissionUnknown, false, true, true},
		{"排队accepted", TaskStatusQueued, DispatchAccepted, "", SubmissionSubmitted, false, true, true},
		{"运行中无上游ID", TaskStatusRunning, DispatchPending, "", SubmissionUnknown, false, true, true},
		{"运行中sending", TaskStatusRunning, DispatchSending, "", SubmissionUnknown, false, true, true},
		{"有上游ID", TaskStatusRunning, DispatchPending, "up-1", SubmissionSubmitted, false, true, true},
		{"空白上游ID视为空", TaskStatusQueued, "pending", "  ", SubmissionNotSubmitted, true, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ClassifySubmission(tc.status, tc.dispatch, tc.requestID)
			if got != tc.want {
				t.Fatalf("class=%s want %s", got, tc.want)
			}
			if DirectRefundAllowed(got, false) != tc.refund {
				t.Fatalf("refund(unconfirmed)=%v want %v", !tc.refund, tc.refund)
			}
			if DirectRefundAllowed(got, tc.confirmed) != tc.refundC {
				t.Fatalf("refund(confirmed) want %v", tc.refundC)
			}
		})
	}
}

// HTTP 状态分类唯一规则：408/409/423/425/499 与 5xx/未知状态为不确定态，不得自动退款或重复提交；
// 只有其余 4xx 业务拒绝（含 429 限流）才视为明确未受理。
func TestIsDefinitiveRejectionStatus(t *testing.T) {
	tests := []struct {
		status int
		want   bool
	}{
		{200, false},
		{400, true},
		{401, true},
		{403, true},
		{404, true},
		{408, false},
		{409, false},
		{423, false},
		{425, false},
		{429, true},
		{499, false},
		{500, false},
		{502, false},
		{503, false},
		{0, false},
	}
	for _, tc := range tests {
		if got := IsDefinitiveRejectionStatus(tc.status); got != tc.want {
			t.Fatalf("status=%d got=%v want=%v", tc.status, got, tc.want)
		}
	}
}

type testUpstreamStatusErr int

func (e testUpstreamStatusErr) Error() string           { return fmt.Sprintf("http %d", int(e)) }
func (e testUpstreamStatusErr) UpstreamHTTPStatus() int { return int(e) }

func TestIsDefinitiveUnsubmittedError(t *testing.T) {
	if IsDefinitiveUnsubmittedError(nil) {
		t.Fatal("nil must be false")
	}
	if IsDefinitiveUnsubmittedError(errors.New("plain network error")) {
		t.Fatal("plain error without UpstreamHTTPStatusError must be false")
	}
	for _, code := range []int{400, 401, 403, 404, 422, 429} {
		err := fmt.Errorf("create failed: %w", testUpstreamStatusErr(code))
		if !IsDefinitiveUnsubmittedError(err) {
			t.Fatalf("wrapped %d must be definitive unsubmitted error", code)
		}
	}
	for _, code := range []int{408, 409, 423, 425, 499, 500, 502, 503, 504} {
		err := fmt.Errorf("create failed: %w", testUpstreamStatusErr(code))
		if IsDefinitiveUnsubmittedError(err) {
			t.Fatalf("wrapped %d must NOT be definitive unsubmitted error", code)
		}
	}
}
