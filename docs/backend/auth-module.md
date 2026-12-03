# 认证与短信模块结构

## 后端（Go）

| 层级 | 文件 | 职责 |
| --- | --- | --- |
| Handler | `handler/auth.go` | 登录、刷新、登出、当前用户 |
| Handler | `handler/auth_sms.go` | 短信发送、短信登录、注册、找回密码 |
| Handler | `handler/auth_security.go` | 账号安全：设密、换绑、注销、会话、绑定手机发码 |
| Handler | `handler/admin_security.go` | 管理端安全/短信日志 |
| Service | `service/auth.go` | Token、管理员初始化、密码哈希 |
| Service | `service/auth_account.go` | 短信发码、登录/注册/找回业务 |
| Service | `service/auth_security.go` | 设密、换绑、注销 |
| Service | `service/session.go` | 双 Token、会话吊销 |
| Service | `service/security.go` | 限流、登录锁定 |
| Service | `service/code_redis.go` | 验证码 Redis |
| Service | `service/settings_auth.go` | 短信配置规范化与密钥保留 |
| Service | `service/settings_sms.go` | 管理端短信设置专用保存 |
| Handler | `handler/settings.go` | `POST /api/admin/settings/sms` |
| Handler | `handler/auth_sms.go` | `POST /api/auth/sms/verify` 验码换票（`smsTicket`） |
| Service | `service/sms_ticket.go` | 多步业务短信凭证：换票 / 校验 / 作废 |
| Service | `service/sms/` | 队列、Worker、厂商 SDK 发送 |

Redis 为必需依赖；短信仅使用 `provider` 指定的一家厂商（无备用切换）。

## 前端（Web）

| 路径 | 职责 |
| --- | --- |
| `app/(user)/login/` | 登录/注册/找回 UI |
| `app/(user)/account/security/` | 账号安全页 |
| `app/(admin)/admin/settings/basic/` | 基础系统设置 |
| `app/(admin)/admin/settings/sms/` | 短信登录专属设置 |
| `components/auth/` | 协议勾选、图形验证码弹窗 |
| `components/admin-settings/` | 后台表单默认值与区块标题 |
| `hooks/use-sms-cooldown.ts` | 短信重发倒计时 |
| `services/api/auth.ts` | 认证 API 类型与请求 |