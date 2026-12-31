package taskstate

import (
	"errors"
	"strings"
)

// UpstreamHTTPStatusError 是跨模块（generation → billing）识别上游明确 HTTP 响应状态码的零依赖契约：
// 任何封装了上游真实 HTTP 状态码的错误实现该接口后，下游计费模块即可在不反向依赖 generation 的前提下，
// 精确区分“明确 4xx/429 同步拒单未受理（允许直接自动退款与重试）”与“5xx/超时/断连未知状态（必须转 uncertain 待核对）”。
type UpstreamHTTPStatusError interface {
	error
	UpstreamHTTPStatus() int
}

// IsDefinitiveUnsubmittedError 判断给定错误是否属于“上游已返回明确未受理创建请求的 HTTP 状态码”（如 400/401/403/404/422/429）。
func IsDefinitiveUnsubmittedError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr UpstreamHTTPStatusError
	if !errors.As(err, &statusErr) || statusErr == nil {
		return false
	}
	return IsDefinitiveRejectionStatus(statusErr.UpstreamHTTPStatus())
}

// 上游发送阶段（tasks.provider_dispatch_state）。generation dto 的同名常量引用这里，保证唯一来源。
const (
	DispatchPending  = "pending"
	DispatchSending  = "sending"
	DispatchAccepted = "accepted"
	DispatchUnknown  = "unknown"
)

// Submission 是对“任务是否已到达上游”的唯一分类。
type Submission string

const (
	// SubmissionNotSubmitted 确认尚未向上游发出任何请求，可安全直接退款。
	SubmissionNotSubmitted Submission = "not_submitted"
	// SubmissionSubmitted 上游已受理（已拿到上游请求 ID 或 accepted）。
	SubmissionSubmitted Submission = "accepted"
	// SubmissionUnknown 请求可能已在途（sending/unknown、运行中无上游 ID 等），结果未知。
	SubmissionUnknown Submission = "unknown"
)

// ClassifySubmission 是取消、预建恢复、草稿清理、工作流终态与上游取消对账共用的唯一判定：
//   - 有上游请求 ID 或 dispatch=accepted → Submitted；
//   - 仅当任务仍处于 queued 且 dispatch 为空/pending 时 → NotSubmitted；
//   - 其余（sending/unknown、running 但无上游 ID、未知阶段）一律 Unknown。
//
// 传输层错误、5xx、断连不能推出 NotSubmitted，调用方必须保持任务当时的分类。
func ClassifySubmission(previousStatus TaskStatus, dispatchState, providerRequestID string) Submission {
	dispatchState = strings.TrimSpace(dispatchState)
	if strings.TrimSpace(providerRequestID) != "" || dispatchState == DispatchAccepted {
		return SubmissionSubmitted
	}
	if previousStatus == TaskStatusQueued && (dispatchState == "" || dispatchState == DispatchPending) {
		return SubmissionNotSubmitted
	}
	return SubmissionUnknown
}

// IsDefinitiveRejectionStatus 是“上游 HTTP 响应明确未受理创建请求”的唯一状态判定：
//   - 仅 4xx 业务拒绝（含 401/403/404/429 限流拒绝）可确认未受理，允许按失败退款或当次无感切线；
//   - 408（请求超时）、409（冲突/重复提交）、423（锁冲突/资源被占用）、425（过早）、499（网关超时断连）
//     均可能已被上游受理或在途处理，与 5xx、网络断连/超时、响应不可解析等未知状态一样属于不确定态，
//     禁止自动退款或换键重发。
func IsDefinitiveRejectionStatus(statusCode int) bool {
	if statusCode < 400 || statusCode >= 500 {
		return false
	}
	switch statusCode {
	case 408, 409, 423, 425, 499:
		return false
	default:
		return true
	}
}

// DirectRefundAllowed 是“是否允许不经人工核对直接退款”的唯一判定：
// 仅未提交，或上游已明确确认失败（4xx 业务拒绝、上游终态失败）时允许；Unknown/Submitted 无确认失败一律待核对。
func DirectRefundAllowed(class Submission, upstreamConfirmedFailed bool) bool {
	return class == SubmissionNotSubmitted || upstreamConfirmedFailed
}
