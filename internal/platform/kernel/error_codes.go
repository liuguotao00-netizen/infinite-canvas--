package kernel

// 业务信封 code：成功为 0，失败固定为 1；客户端以真实 HTTP 状态与顶层 reason 判断失败原因。
const (
	CodeOK = 0

	CodeInvalidArgument = 400
	CodeUnauthorized    = 401
	CodeForbidden       = 403
	CodeNotFound        = 404
	CodeConflict        = 409
	CodeTooManyRequests = 429
	CodeInternal        = 500
	CodeBadGateway      = 502
	CodeUnavailable     = 503
	CodeTimeout         = 504
)

// ErrorReason 是稳定机器可读原因，前端应判断 reason 而不是解析 msg。
type ErrorReason string

const (
	ReasonInvalidArgument ErrorReason = "invalid_argument"
	ReasonUnauthorized    ErrorReason = "unauthorized"
	ReasonForbidden       ErrorReason = "forbidden"
	ReasonNotFound        ErrorReason = "not_found"
	ReasonConflict        ErrorReason = "conflict"
	// ReasonIdempotencyKeyConflict 表示同幂等键被复用于不同请求参数（Stripe 幂等语义）。
	ReasonIdempotencyKeyConflict ErrorReason = "idempotency_key_conflict"

	ReasonCanvasResourcesMissing   ErrorReason = "canvas_resources_missing"
	ReasonCanvasMediaAssetsPending ErrorReason = "canvas_media_assets_pending"
	ReasonCanvasFieldConflict      ErrorReason = "canvas_field_conflict"
	ReasonCanvasObjectMissing      ErrorReason = "canvas_object_missing"
	ReasonCanvasEditLeaseConflict  ErrorReason = "canvas_edit_lease_conflict"
	ReasonCanvasRevisionConflict   ErrorReason = "canvas_revision_conflict"
	ReasonCanvasMutationIDReused   ErrorReason = "canvas_mutation_id_reused"

	ReasonQuotaExceeded ErrorReason = "quota_exceeded"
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

	ReasonAssetCountExceeded         ErrorReason = "asset_count_exceeded"
	ReasonCanvasCountExceeded        ErrorReason = "canvas_count_exceeded"
	ReasonStructuredCapacityExceeded ErrorReason = "structured_capacity_exceeded"
	ReasonStructuredDataExceeded     ErrorReason = "structured_data_exceeded"
	ReasonTaskDataExceeded           ErrorReason = "task_data_exceeded"
	ReasonTaskCountExceeded          ErrorReason = "task_count_exceeded"
	ReasonStorageOffloadBudget       ErrorReason = "storage_offload_budget"

	ReasonCSRFFailed           ErrorReason = "csrf_failed"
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
	case ReasonUnauthorized:
		return CodeUnauthorized
	case ReasonForbidden, ReasonQuotaExceeded, ReasonStorageCapacityExceeded, ReasonStorageReadOnly,
		ReasonChannelNotAllowed, ReasonUploadFileTypeNotAllowed, ReasonCSRFFailed:
		return CodeForbidden
	case ReasonNotFound:
		return CodeNotFound
	case ReasonConflict, ReasonIdempotencyKeyConflict, ReasonCanvasResourcesMissing,
		ReasonCanvasFieldConflict, ReasonCanvasObjectMissing, ReasonCanvasEditLeaseConflict,
		ReasonCanvasRevisionConflict, ReasonCanvasMutationIDReused:
		return CodeConflict
	case ReasonRateLimited, ReasonDailyUploadExceeded, ReasonUploadSessionLimit:
		return CodeTooManyRequests
	case ReasonInsufficientPoolCredits:
		return 402
	case ReasonBadGateway:
		return CodeBadGateway
	case ReasonUnavailable, ReasonStorageOffloadBudget:
		return CodeUnavailable
	case ReasonTimeout:
		return CodeTimeout
	case ReasonInternal, ReasonResourceAccessFailed:
		return CodeInternal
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
