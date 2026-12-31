package ratelimit

import "github.com/go-redis/redis_rate/v10"

// 以下为各高危入口的默认限流档位定义；使用纯函数返回不可变值，避免包级可变全局状态。

// RuleAuthCaptcha 图形验证码拉取：按 IP 每分钟 30 次。
func RuleAuthCaptcha() Rule {
	return Rule{Name: "auth_captcha", Dimension: DimensionIP, Limit: redis_rate.PerMinute(30)}
}

// RuleAuthPublic 登录/注册/短信发送/重置密码/管理登录等认证写操作：按 IP 每分钟 20 次。
func RuleAuthPublic() Rule {
	return Rule{Name: "auth_public", Dimension: DimensionIP, Limit: redis_rate.PerMinute(20)}
}

// RuleAuthRefresh 令牌刷新（Cookie/Bearer refresh）：与认证写操作隔离的独立限流桶，按 IP 每分钟 60 次。
func RuleAuthRefresh() Rule {
	return Rule{Name: "auth_refresh", Dimension: DimensionIP, Limit: redis_rate.PerMinute(60)}
}

// RuleAuthSmsStatus 短信登录状态只读查询：与认证写操作隔离的独立限流桶，按 IP 每分钟 60 次。
func RuleAuthSmsStatus() Rule {
	return Rule{Name: "auth_sms_status", Dimension: DimensionIP, Limit: redis_rate.PerMinute(60)}
}

// RuleAuthPasswordSetup 已登录用户首次设置/修改登录密码：按用户每分钟 10 次，防止密码暴力尝试。
func RuleAuthPasswordSetup() Rule {
	return Rule{Name: "auth_password_setup", Dimension: DimensionUser, Limit: redis_rate.PerMinute(10)}
}

// RuleAuthAccountDelete 已登录用户注销账号：按用户每分钟 10 次，防止密码/验证码暴力尝试。
func RuleAuthAccountDelete() Rule {
	return Rule{Name: "auth_account_delete", Dimension: DimensionUser, Limit: redis_rate.PerMinute(10)}
}

// RuleAuthProfileUpdate 已登录用户修改个人资料（如昵称）：按用户每分钟 20 次。
func RuleAuthProfileUpdate() Rule {
	return Rule{Name: "auth_profile_update", Dimension: DimensionUser, Limit: redis_rate.PerMinute(20)}
}

// RuleAuthPhoneBind 已登录用户绑定/换绑手机号：按用户每分钟 10 次，防止验证码与手机号暴力尝试。
func RuleAuthPhoneBind() Rule {
	return Rule{Name: "auth_phone_bind", Dimension: DimensionUser, Limit: redis_rate.PerMinute(10)}
}

// RuleAuthSmsSendBound 已登录用户向已绑定手机发送验证码：按用户每分钟 10 次，与公共认证桶隔离。
func RuleAuthSmsSendBound() Rule {
	return Rule{Name: "auth_sms_send_bound", Dimension: DimensionUser, Limit: redis_rate.PerMinute(10)}
}

// RuleAdminLogin 管理端登录：独立限流桶，按 IP 每分钟 15 次，与 C 端公共认证桶隔离。
func RuleAdminLogin() Rule {
	return Rule{Name: "admin_login", Dimension: DimensionIP, Limit: redis_rate.PerMinute(15)}
}

// RulePaymentNotify 第三方支付异步回调：按 IP 每分钟 120 次（兼容网关同出口突发且防打爆）。
func RulePaymentNotify() Rule {
	return Rule{Name: "payment_notify", Dimension: DimensionIP, Limit: redis_rate.PerMinute(120)}
}

// RuleRedeem 兑换码核销：按用户每分钟 10 次，防止暴力枚举。
func RuleRedeem() Rule {
	return Rule{Name: "redeem", Dimension: DimensionUser, Limit: redis_rate.PerMinute(10)}
}

// RuleMediaProxy 远程图片与视频内容代理：按用户每分钟 120 次。
func RuleMediaProxy() Rule {
	return Rule{Name: "media_proxy", Dimension: DimensionUser, Limit: redis_rate.PerMinute(120)}
}

// RuleUpload 单文件上传与分片会话创建/完成：按用户每分钟 60 次。
func RuleUpload() Rule {
	return Rule{Name: "upload", Dimension: DimensionUser, Limit: redis_rate.PerMinute(60)}
}

// RuleUploadChunk 分片数据上传：按用户每分钟 300 次，支持大文件连续分片传输。
func RuleUploadChunk() Rule {
	return Rule{Name: "upload_chunk", Dimension: DimensionUser, Limit: redis_rate.PerMinute(300)}
}

// RuleAITaskCreate AI 任务/Agent Run/工作流提交等高成本建单入口：按用户每分钟 60 次。
func RuleAITaskCreate() Rule {
	return Rule{Name: "ai_task_create", Dimension: DimensionUser, Limit: redis_rate.PerMinute(60)}
}

// RuleWorkflowInspect 第三方工作流（如 RunningHub）远程探测：按用户每分钟 20 次，防止滥用外网探测。
func RuleWorkflowInspect() Rule {
	return Rule{Name: "workflow_inspect", Dimension: DimensionUser, Limit: redis_rate.PerMinute(20)}
}

// RuleAdminExport 管理端日志与分析 CSV 导出：按管理员每分钟 10 次，防止反复全表扫描导出。
func RuleAdminExport() Rule {
	return Rule{Name: "admin_export", Dimension: DimensionUser, Limit: redis_rate.PerMinute(10)}
}

// RuleClientDiagnosticReport 客户端诊断报告上报：按用户每分钟 5 次，防止前端故障风暴刷爆诊断表。
func RuleClientDiagnosticReport() Rule {
	return Rule{Name: "client_diagnostic_report", Dimension: DimensionUser, Limit: redis_rate.PerMinute(5)}
}

// RuleBridgePairingCreate 本地桥接设备发起配对会话：按 IP 每分钟 10 次，防配对表刷爆。
func RuleBridgePairingCreate() Rule {
	return Rule{Name: "bridge_pairing_create", Dimension: DimensionIP, Limit: redis_rate.PerMinute(10)}
}

// RuleBridgePairingPollRefresh 本地桥接设备配对轮询与刷新令牌：按 IP 每分钟 30 次。
func RuleBridgePairingPollRefresh() Rule {
	return Rule{Name: "bridge_pairing_poll_refresh", Dimension: DimensionIP, Limit: redis_rate.PerMinute(30)}
}

// RuleBridgePairingCode 8 位配对码预览（preview）与确认授权（approve）共桶限流：按 User+IP 每分钟 10 次，防暴力枚举。
func RuleBridgePairingCode() Rule {
	return Rule{Name: "bridge_pairing_code", Dimension: DimensionUserIP, Limit: redis_rate.PerMinute(10)}
}
