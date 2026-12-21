---
title: 认证与短信模块
description: Cookie 会话 + CSRF 与机器 Bearer 双轨认证、模块边界与前端接入
---

# 认证与短信模块

认证模块位于 `internal/modules/auth/`，采用浏览器 HttpOnly Cookie 会话与机器 Bearer Token 双轨认证：两条轨道严格隔离，互不回退。完整决策见 [ADR 0002](../adr/0002-auth-cookie-bearer.md)。

## 1. 后端结构

| 目录/文件 | 职责 |
| --- | --- |
| `internal/modules/auth/handler/` | 登录、注册、刷新、登出、当前用户、短信、账号安全、机器 Token 端点的 HTTP 入参与统一信封输出 |
| `internal/modules/auth/application/` | 认证用例编排：登录/注册/密码与短信登录、刷新会话、安全设置、短信验证码与多步凭证、会话吊销 |
| `internal/modules/auth/service/` | 领域规则：密码哈希、访问/刷新 Token 签发与轮换、限流/登录锁定、图形验证码、Redis 验证码、短信队列/Worker、短信票据 |
| `internal/modules/auth/sessionhttp/` | `mfncanvas_access` / `mfncanvas_refresh` Cookie 读写与 `Authorization` 解析（唯一实现） |
| `internal/modules/auth/repository/` | `user_sessions`、短信发送记录、登录日志、风控事件等持久化 |
| `internal/modules/auth/dto/` | 会话、短信、验证码、登录/风控日志的 canonical DTO 与持久化实体；`SessionView`/`SmsSendRecord`/`LoginLog`/`RiskEvent` 为唯一契约类型 |
| `internal/transport/middleware/` | `UserAuth` / `OptionalAuth` / `AdminAuth`、`CSRFMiddleware`、存储只读拦截 |
| `internal/platform/observability/` | 请求 ID、访问日志、指标、panic 恢复 |

- Redis 为**必需依赖**：验证码、短信频控、会话吊销与登录锁定均使用 Redis，不提供内存兜底。
- 短信仅使用 `auth.sms.provider` 指定的一家厂商（阿里云或腾讯云，无备用切换）；多步业务使用一次性 `smsTicket`（换票/校验/作废）。
- 设置读取通过 `settings` 模块公开方法（短信配置、注册/法务开关），用户资料通过 `users` 模块窄投影读写，不自带用户表写逻辑。

## 2. Cookie 会话（浏览器）

### Cookie 契约

| Cookie | Path | HttpOnly | SameSite | Secure | Max-Age |
| --- | --- | --- | --- | --- | --- |
| `mfncanvas_access` | `/api` | 是 | `Lax` | 生产环境或 TLS 请求为 `true` | `ACCESS_TOKEN_MINUTES * 60` |
| `mfncanvas_refresh` | `/api/auth` | 是 | `Lax` | 生产环境或 TLS 请求为 `true` | `REFRESH_TOKEN_DAYS * 86400` |

- 登录/注册/短信登录成功：一次写入两枚 Cookie，响应体只返回用户 DTO，**不返回任何 token**。
- `POST /api/auth/refresh`：从 `Path=/api/auth` 的 refresh Cookie 读取令牌，校验并**轮换**两枚 Cookie（旧 refresh 立即失效）。
  - **认证失败**（refresh 缺失/过期/已撤销/重放）→ 清除两枚 Cookie 并返回 401。
  - **基础设施失败**（数据库/Redis/网络）→ 返回 5xx 且**不清除 Cookie**，前端保留会话供重试，不把 DB 故障误判为登出。
- `POST /api/auth/logout`：先解析 access token 与 refresh Cookie 得到需要撤销的会话；撤销基础设施失败返回 5xx 并保留两枚 Cookie（用户可重试）；凭证不存在/已失效时清两枚 Cookie 并返回 200（幂等）。
- `ClearAuthCookies` 与设置 Cookie 使用相同 `Path`/`HttpOnly`/`SameSite`/`Secure` 属性（`Secure` 按生产环境、TLS 请求或 `https://` 的 `PUBLIC_BASE_URL` 判定）；旧 Cookie 不会因属性不一致而无法清除。
- `GET /api/auth/me`：只读当前会话，不补写 Cookie；未登录返回访客视图（仅公开信息）。前端在 `/me` 为 guest 或 401 时单飞调用一次 `/api/auth/refresh` 恢复（401→guest；5xx/网络→离线错误态且保留本地缓存）；自动刷新排除表仅包含登录/注册/短信/密码重置/refresh/token 等不可刷新端点，`/auth/me`、`/auth/sessions`、`password/setup`、`phone/bind`、`account/delete` 允许 401 后刷新重试。
- 前端 JS 不读取/写入任何 token；显式登出由用户 store 等待服务端 `/api/auth/logout` 成功后再切换本地 UI，失败时展示错误并保留登录态供重试。
- 会话写操作使用条件更新（`WHERE id=? AND refresh_token_hash=?` CAS）与事务，保证并发 refresh 仅一个成功、旧 token 重放被拒绝。

### 浏览器认证端点

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/auth/captcha` | 图形验证码（Redis 存储） |
| POST | `/api/auth/sms/send` | 发送短信验证码（登录/注册/找回等场景） |
| POST | `/api/auth/sms/verify` | 验码换票（`smsTicket`） |
| POST | `/api/auth/sms/login` | 短信验证码登录（写 Cookie） |
| GET | `/api/auth/sms/status` | 短信登录启用状态 |
| POST | `/api/auth/register` | 注册（受 `allowRegister` 控制，写 Cookie） |
| POST | `/api/auth/login` | 密码登录（写 Cookie） |
| POST | `/api/auth/password/reset` | 短信票据重置密码 |
| POST | `/api/auth/refresh` | 刷新并轮换会话（写 Cookie） |
| POST | `/api/auth/logout` | 撤销会话并清除 Cookie |
| GET | `/api/auth/me` | 当前用户（`OptionalAuth`） |
| POST | `/api/auth/sms/send-bound` | 已登录用户发送绑定手机验证码 |
| POST | `/api/auth/password/setup` | 设置/修改密码 |
| POST | `/api/auth/phone/bind` | 绑定手机号 |
| POST | `/api/auth/account/delete` | 注销账号 |
| GET | `/api/auth/sessions` | 当前用户会话列表 |
| POST | `/api/auth/sessions/revoke-others` | 吊销其他会话 |
| DELETE | `/api/auth/sessions/:id` | 吊销指定会话 |
| POST | `/api/admin/login` | 管理员登录（写 Cookie，校验管理员角色） |

管理端安全与短信日志位于 `/api/admin/sms-logs*`、`/api/admin/security-logs/login`、`/api/admin/security-logs/risk`，挂 `AdminAuth` 分组。任务与内部草稿接口（`/api/v1/tasks*`、`/api/v1/workflows/agent-draft*`）同样只按当前会话用户鉴权与隔离：任务幂等键按账号唯一，隐藏/删除只作用于当前账号任务；`GET /api/v1/workflows/agent-drafts*` 只返回当前登录账号的草稿，未登录返回 401，非本人草稿按不存在处理。

## 3. 机器 Bearer（CLI / 脚本）

| 方法 | 路径 | 请求/响应 |
| --- | --- | --- |
| POST | `/api/auth/token` | 凭据或短信换取：响应 `{accessToken, refreshToken, expiresIn, user}`，永不设置 Cookie |
| POST | `/api/auth/token/refresh` | 请求 body `{refreshToken}`，轮换返回新的 Token 对 |
| POST | `/api/auth/token/revoke` | 撤销 refresh/会话 |

- 机器端点拒绝仅 Cookie 认证（返回 401），避免浏览器侧误用；Bearer 请求不读取 access/refresh Cookie。
- `/api/auth/token*` 永不写 Cookie，因此不参与 CSRF 校验。
- 机器 Token 仅由外部调用方持有，前端不接触、不实现 localStorage 回退。

## 4. 认证与 CSRF 优先级（唯一实现）

1. 请求带 `Authorization` 头时**只走 Bearer**：必须是 `Bearer <token>` 格式（token 非空且不含空白）；多值头、非法 scheme 或空 token 直接返回 401，**绝不回退到 Cookie**。
2. 请求完全不带 `Authorization` 时才读取 `mfncanvas_access` Cookie。
3. CSRF 只作用于 Cookie 认证的非安全方法（`POST/PUT/PATCH/DELETE`）以及会写 Cookie 的认证端点：
   - 由 `middleware.CSRFMiddleware`（Gin 原生实现，失败时 `c.Abort()` 并返回统一 403 信封，不继续执行后续 handler）使用标准库 `http.CrossOriginProtection` 为主，外层保留严格契约：`Origin` / `Referer` 均缺失拒绝、`Origin: null` 拒绝、跨源拒绝，统一 403 + `reason=csrf_failed`。
   - 即使请求尚未携带 Cookie，会写 Cookie 的端点也必须同源校验：`/api/auth/login`、`/api/auth/register`、`/api/auth/sms/login`、`/api/auth/sms/send`、`/api/auth/sms/verify`、`/api/auth/sms/send-bound`、`/api/auth/password/reset`、`/api/auth/refresh`、`/api/auth/logout`、`/api/admin/login`。
   - `Origin`/`Referer` 的 scheme + host + port 必须与 `PUBLIC_BASE_URL` 或当前请求 host 一致；生产环境务必配置 `PUBLIC_BASE_URL`。
   - `/api/auth/token*` 机器端点永不写 Cookie，不参与 Cookie CSRF；合法的精确 `Bearer` 机器请求跳过 CSRF；非法/多值 `Authorization` 不能用来绕过写 Cookie 端点与 Cookie 写请求的同源校验。
4. `OptionalAuth` 仅用于公开只读端点；Bearer 非法同样 401，不静默降级为访客。
5. WebSocket（画布实时）握手校验同源 `Origin`，**拒绝空 Origin**；长连接在心跳/事件循环中复查会话仍有效（未撤销、用户未禁用），失效则主动关闭连接。
6. 默认不信任 `X-Forwarded-For` / `X-Real-IP`；只有配置了 `TRUSTED_PROXIES` 时才由 `httpx.ClientIP` 采信可信代理链。

## 5. 前端结构

| 路径 | 职责 |
| --- | --- |
| `web/src/shared/auth/auth-session.ts` | 会话恢复状态机（`unknown → refreshing → authenticated | guest | offlineError`）：`/api/auth/me`、单飞 refresh、`invalidateLocalSession()`（只清本地状态）；显式服务端撤销由用户 store 的 `clearSession()` 等待 `/api/auth/logout` 成功 |
| `web/src/shared/api/auth.ts` | 认证 API 类型、图形验证码/短信/登录/注册/刷新/会话请求 |
| `web/src/shared/stores/use-user-store.ts` | 仅保存 `user/status/isReady`，不持久化 token/refreshToken；切号时触发账号会话编排并重置 |
| `web/src/features/runtime/services/account-session.ts` | 账号会话协调器：切号前停新操作并 flush 旧 scope、清账号内存缓存/对象 URL、切换 scope/epoch、恢复同步；本地保存失败保留原账号并派发错误事件，登录失效/登出强制隔离旧账号内容 |
| `web/src/app/main.tsx` | 显式构造并安装客户端运行时（`createClientRuntime` / `installClientRuntime` / `bindAccountSession`），不依赖模块副作用注册 |
| `web/src/shared/runtime-bridge.ts` | 只保留具名强类型 `ClientRuntimePorts`（`session`/`canvas`/`assets`/`generation`）、React Provider/hook 与具名函数；无字符串注册表、`call<T>` 或 `registerRuntimeBridge` |
| `web/src/shared/auth/auth-gate.ts` | 登录态判断与登录提示（`isLoggedIn`/`requireGenerationAuth`/`LOGIN_REQUIRED_MESSAGE`） |
| `web/src/features/auth/components/` | `LoginForm`、`RegisterForm`、`SmsLoginForm`、`PasswordResetForm`、`login-view.tsx`（组合表单），以及协议勾选、图形验证码弹窗等公共组件 |
| `web/src/features/auth/hooks/` | `use-sms-cooldown.ts` |
| `web/src/app/(user)/login/page.tsx` | 登录/注册/短信/重置路由壳（仅渲染 `features/auth` 的 `LoginView`） |
| `web/src/app/(user)/account/security/page.tsx` | 账号安全页（设密、换绑、注销、会话管理） |
| `web/src/app/(admin)/admin/security-logs/`、`web/src/app/(admin)/admin/settings/` | 管理端安全日志与系统设置页（统一设置页位于 `features/admin/workspace/settings/`） |

前端请求统一走 `web/src/shared/api/client.ts`（`credentials: "include"`，401 single-flight 刷新），禁止直连 `fetch`/`axios`，禁止读写浏览器 token。应用入口 `web/src/app/main.tsx` 显式构造运行时并安装到共享具名端口后再提供路由；`web/src/features/runtime/index.ts` 只导出组合根构造/绑定函数，不在模块加载时产生注册副作用。

账号切换与保存失败语义：
- 主动切号先停止接受旧会话新操作、按旧账号 scope 排空并持久保存画布/素材；保存失败时不切换账号，保留原账号与本地数据，弹窗提示“切换账号前本地保存失败”，可导出本地数据备份或稍后重试，不把旧内容写入访客或新账号。
- 登录失效（`expired`）或登出（`logout`）立即隔离旧账号内容、清理内存缓存与对象 URL，即使本地持久化失败也不维持旧身份；离线仅停止远端同步并保留本地作品与缓存供重试，不因网络错误清空本地数据。
- 同账号刷新只更新会话投影，不重复 hydrate；并发 401 只触发一次刷新；切号/刷新后旧请求按 scope/epoch 丢弃，不写入新账号。
- 生成操作键（`clientTaskId`/`idempotencyKey`）按账号 scope 持久化在 IndexedDB，切号只清内存映射并保留原 scope 数据；任务隐藏与生成历史删除只作用于当前账号明确选中的可见项。