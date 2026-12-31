package kernel

import "net/http"

// 业务信封 code：成功为 0，失败固定为 1；客户端以真实 HTTP 状态与顶层 reason 判断失败原因。
const (
	CodeOK = 0

	CodeInvalidArgument     = 400
	CodeUnauthorized        = 401
	CodeForbidden           = 403
	CodeNotFound            = 404
	CodeConflict            = 409
	CodeTooManyRequests     = 429
	CodeClientClosedRequest = 499
	CodeInternal            = 500
	CodeBadGateway          = 502
	CodeUnavailable         = 503
	CodeTimeout             = 504
)

// ErrorReason 是稳定机器可读原因，前端应判断 reason 而不是解析 msg。
type ErrorReason string

const (
	ReasonInvalidArgument  ErrorReason = "invalid_argument"
	ReasonInvalidPassword  ErrorReason = "invalid_password"
	ReasonPasswordMismatch ErrorReason = "password_mismatch"
	ReasonUnauthorized     ErrorReason = "unauthorized"
	ReasonForbidden        ErrorReason = "forbidden"
	ReasonAccountDisabled  ErrorReason = "account_disabled"
	ReasonNotFound         ErrorReason = "not_found"
	ReasonConflict         ErrorReason = "conflict"
	// ReasonIdempotencyKeyConflict 表示同幂等键被复用于不同请求参数（Stripe 幂等语义）。
	ReasonIdempotencyKeyConflict ErrorReason = "idempotency_key_conflict"
	// ReasonRefreshInProgress 表示同一 refresh token 正被并发轮换，调用方应携带最新 Cookie 重试且不得清除登录态。
	ReasonRefreshInProgress ErrorReason = "refresh_in_progress"

	ReasonCanvasResourcesMissing   ErrorReason = "canvas_resources_missing"
	ReasonCanvasMediaAssetsPending ErrorReason = "canvas_media_assets_pending"
	ReasonCanvasFieldConflict      ErrorReason = "canvas_field_conflict"
	ReasonCanvasObjectMissing      ErrorReason = "canvas_object_missing"
	ReasonCanvasEditLeaseConflict  ErrorReason = "canvas_edit_lease_conflict"
	ReasonCanvasRevisionConflict   ErrorReason = "canvas_revision_conflict"
	ReasonCanvasSnapshotConflict   ErrorReason = "canvas_snapshot_conflict"
	ReasonCanvasMutationIDReused   ErrorReason = "canvas_mutation_id_reused"
	ReasonCanvasAgentBusy          ErrorReason = "canvas_agent_busy"
	ReasonAssetInUse               ErrorReason = "asset_in_use"

	// 独立视频分析会话错误：与助手工具回执无关，仅用于 HTTP 接口错误信封。
	ReasonCanvasVideoSourceUnavailable ErrorReason = "canvas_video_source_unavailable"
	ReasonCanvasVideoAnalysisBusy      ErrorReason = "canvas_video_analysis_busy"
	ReasonCanvasVideoTooLarge          ErrorReason = "canvas_video_too_large"
	ReasonCanvasVideoNoDecoder         ErrorReason = "canvas_video_no_decoder"
	ReasonCanvasVideoExtractionFailed  ErrorReason = "canvas_video_extraction_failed"

	// 账号文件容量不足：前端据此展示扩容入口，与每日上传量等其它额度区分。
	ReasonStorageCapacityExceeded ErrorReason = "storage_capacity_exceeded"
	// 账号超出文件容量且宽限期已过：只允许读取、删除和购买扩容。
	ReasonStorageReadOnly ErrorReason = "storage_read_only"

	ReasonRateLimited              ErrorReason = "rate_limited"
	ReasonDailyUploadExceeded      ErrorReason = "daily_upload_exceeded"
	ReasonUploadSessionLimit       ErrorReason = "upload_session_limit"
	ReasonUploadFileTooLarge       ErrorReason = "upload_file_too_large"
	ReasonUploadFileTypeNotAllowed ErrorReason = "upload_file_type_not_allowed"
	ReasonUploadReservationExpired ErrorReason = "upload_reservation_expired"

	ReasonInsufficientPoolCredits ErrorReason = "insufficient_pool_credits"
	ReasonRedeemInvalid           ErrorReason = "redeem_invalid"
	ReasonRedeemUsed              ErrorReason = "redeem_used"
	ReasonRedeemExpired           ErrorReason = "redeem_expired"
	ReasonRedeemBatchOnce         ErrorReason = "redeem_batch_once"
	ReasonMembershipGroupMissing  ErrorReason = "membership_group_missing"
	ReasonUserGroupInUse          ErrorReason = "user_group_in_use"
	ReasonChannelNotAllowed       ErrorReason = "channel_not_allowed"
	ReasonAgentNotSupported       ErrorReason = "agent_not_supported"
	ReasonAgentBudgetExceeded     ErrorReason = "agent_budget_exceeded"
	ReasonAgentPaymentUnresolved  ErrorReason = "agent_payment_unresolved"
	ReasonOutputIncomplete        ErrorReason = "output_incomplete"
	ReasonStepTimeout             ErrorReason = "step_timeout"
	ReasonContentPolicyViolation  ErrorReason = "content_policy_violation"

	ReasonAssetCountExceeded     ErrorReason = "asset_count_exceeded"
	ReasonCanvasCountExceeded    ErrorReason = "canvas_count_exceeded"
	ReasonStructuredDataExceeded ErrorReason = "structured_data_exceeded"
	ReasonTaskDataExceeded       ErrorReason = "task_data_exceeded"
	ReasonTaskCountExceeded      ErrorReason = "task_count_exceeded"
	ReasonStorageOffloadBudget   ErrorReason = "storage_offload_budget"

	ReasonCSRFFailed           ErrorReason = "csrf_failed"
	ReasonClientCanceled       ErrorReason = "client_canceled"
	ReasonUnavailable          ErrorReason = "unavailable"
	ReasonTimeout              ErrorReason = "timeout"
	ReasonInternal             ErrorReason = "internal"
	ReasonBadGateway           ErrorReason = "bad_gateway"
	ReasonUpstreamDNSFailed    ErrorReason = "upstream_dns_failed"
	ReasonResourceAccessFailed ErrorReason = "resource_access_failed"
)

// StatusForReason 是领域 reason 到 HTTP 状态的唯一映射，避免各模块自行维护状态码表。
func StatusForReason(reason ErrorReason) int {
	switch reason {
	case ReasonInvalidArgument, ReasonInvalidPassword, ReasonPasswordMismatch,
		ReasonRedeemInvalid, ReasonRedeemUsed, ReasonRedeemExpired, ReasonRedeemBatchOnce,
		ReasonMembershipGroupMissing, ReasonUserGroupInUse, ReasonAgentNotSupported,
		ReasonContentPolicyViolation:
		return CodeInvalidArgument
	case ReasonUnauthorized:
		return CodeUnauthorized
	case ReasonInsufficientPoolCredits, ReasonAgentBudgetExceeded:
		return http.StatusPaymentRequired
	case ReasonForbidden, ReasonAccountDisabled, ReasonStorageCapacityExceeded, ReasonStorageReadOnly,
		ReasonChannelNotAllowed, ReasonUploadFileTypeNotAllowed, ReasonCSRFFailed,
		ReasonAssetCountExceeded, ReasonCanvasCountExceeded,
		ReasonStructuredDataExceeded, ReasonTaskDataExceeded, ReasonTaskCountExceeded:
		return CodeForbidden
	case ReasonNotFound:
		return CodeNotFound
	case ReasonConflict, ReasonIdempotencyKeyConflict, ReasonRefreshInProgress,
		ReasonCanvasResourcesMissing, ReasonCanvasMediaAssetsPending,
		ReasonCanvasFieldConflict, ReasonCanvasObjectMissing, ReasonCanvasEditLeaseConflict,
		ReasonCanvasRevisionConflict, ReasonCanvasSnapshotConflict, ReasonCanvasMutationIDReused, ReasonCanvasAgentBusy, ReasonAssetInUse,
		ReasonAgentPaymentUnresolved, ReasonUploadReservationExpired:
		return CodeConflict
	case ReasonCanvasVideoTooLarge, ReasonUploadFileTooLarge:
		return http.StatusRequestEntityTooLarge
	case ReasonCanvasVideoNoDecoder, ReasonCanvasVideoExtractionFailed:
		return http.StatusUnprocessableEntity
	case ReasonCanvasVideoSourceUnavailable:
		return http.StatusFailedDependency
	case ReasonRateLimited, ReasonDailyUploadExceeded, ReasonUploadSessionLimit, ReasonCanvasVideoAnalysisBusy:
		return CodeTooManyRequests
	case ReasonClientCanceled:
		return CodeClientClosedRequest
	case ReasonInternal, ReasonResourceAccessFailed:
		return CodeInternal
	case ReasonBadGateway, ReasonOutputIncomplete, ReasonUpstreamDNSFailed:
		return CodeBadGateway
	case ReasonUnavailable, ReasonStorageOffloadBudget:
		return CodeUnavailable
	case ReasonTimeout, ReasonStepTimeout:
		return CodeTimeout
	default:
		return CodeInvalidArgument
	}
}

// NewBusinessError 按 reason 的规范 HTTP 状态构造业务错误，作为替代旧 Code() string 领域错误的唯一入口。
func NewBusinessError(reason ErrorReason, message string) *AppError {
	return &AppError{Status: StatusForReason(reason), Reason: reason, Message: message}
}

// NewBusinessErrorWithCause 构造保留内部错误链的业务错误；对外仍只暴露 Message，Cause 供 errors.Is/日志诊断。
func NewBusinessErrorWithCause(reason ErrorReason, message string, cause error) *AppError {
	err := NewBusinessError(reason, message)
	err.Cause = cause
	return err
}

func ReasonForStatus(status int) ErrorReason {
	switch status {
	case CodeInvalidArgument:
		return ReasonInvalidArgument
	case CodeUnauthorized:
		return ReasonUnauthorized
	case CodeForbidden:
		return ReasonForbidden
	case CodeNotFound:
		return ReasonNotFound
	case CodeConflict:
		return ReasonConflict
	case CodeTooManyRequests:
		return ReasonRateLimited
	case CodeClientClosedRequest:
		return ReasonClientCanceled
	case CodeBadGateway:
		return ReasonBadGateway
	case CodeUnavailable:
		return ReasonUnavailable
	case CodeTimeout:
		return ReasonTimeout
	default:
		if status >= 500 {
			return ReasonInternal
		}
		return ReasonInvalidArgument
	}
}
