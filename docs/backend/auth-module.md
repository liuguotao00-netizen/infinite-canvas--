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
| `internal/modules/auth/model/` | `user_sessions`、`sms_send_records`、`login_logs`、`risk_events` 的数据库持久化表实体（禁止跨模块导入） |
| `internal/modules/auth/dto/` | 会话、短信、验证码、登录/风控日志的纯对外/跨模块契约 DTO（零 `gorm:` tag） |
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
  - **并发刷新**（多 Tab 携带同一旧 refresh）：旧 token 在 `RefreshRotationGrace`（8s，见 `service/auth_errors.go`）内重放，或 CAS 竞争失败 → 返回 409 `refresh_in_progress`（`retryable=true`），**不吊销会话、不清除 Cookie**；前端用 `navigator.locks` 跨 Tab 串行，并带最新 Cookie 重试。超过宽限窗的旧 token 重放才判定盗用：吊销会话、清 Cookie 并返回 401。
  - **基础设施失败**（数据库/Redis/网络）→ 返回 5xx 且**不清除 Cookie**，前端保留会话供重试，不把 DB 故障误判为登出。
- `POST /api/auth/logout`：先解析 access token 与 refresh Cookie 得到需要撤销的会话；撤销基础设施失败返回 5xx 并保留两枚 Cookie（用户可重试）；凭证不存在/已失效时清两枚 Cookie 并返回 200（幂等）。
- `ClearAuthCookies` 与设置 Cookie 使用相同 `Path`/`HttpOnly`/`SameSite`/`Secure` 属性（`Secure` 按生产环境、TLS 请求或 `https://` 的 `PUBLIC_BASE_URL` 判定）；旧 Cookie 不会因属性不一致而无法清除。
- `GET /api/auth/me`：只读当前会话，不补写 Cookie；未登录返回访客视图（仅公开信息）。前端在 `/me` 为 guest 或 401 时单飞调用一次 `/api/auth/refresh` 恢复（401→guest；5xx/网络→离线错误态且保留本地缓存）；自动刷新排除表仅包含登录/注册/短信/密码重置/refresh/token 等不可刷新端点，`/auth/me`、`/auth/sessions`、`password/setup`、`phone/bind`、`account/delete` 允许 401 后刷新重试。
- 前端 JS 不读取/写入任何 token；显式登出由用户 store 等待服务端 `/api/auth/logout` 成功后再切换本地 UI，失败时展示错误并保留登录态供重试。
- 会话写操作使用条件更新（`WHERE id=? AND refresh_token_hash=?` CAS）与事务，保证并发 refresh 仅一个成功；轮换时同事务写入 `previous_refresh_hash`/`rotated_at` 与设备信息（`device_id`/`ip`/`user_agent`）。

### 登录防护、手机号登录与短信限频

- **用户名 / 手机号+密码登录与防爆破**：`POST /api/auth/login` 与 `POST /api/admin/login` 同时支持用户名与 11 位大陆手机号（允许可选 `+86` 前缀与空格/连字符，不把含字母的用户名误剥离成手机号）+ 密码登录；识别为手机号时优先按规范化手机号查找，未命中再回落按用户名查找以兼容历史纯数字用户名。登录失败同时按输入标识（规范化手机号或用户名）、命中账号的 `username` 与 `IP` 维度计数（`login:fail:user:<key>` 与 `login:fail:ip:<ip>`），防止跨标识绕过锁定；登录成功**只清除账号维度**，IP 维度按 TTL 自然衰减；生产环境 Redis 故障走 fail-closed。账号不存在或未设置密码时执行恒定耗时均衡（`EqualizePasswordFailure`）防止账号枚举；登录日志与风控事件中的手机号统一脱敏。
- **改密限流与状态接口脱敏**：`POST /api/auth/password/setup` 挂独立按用户维度限流（`auth_password_setup`：每用户每分钟 10 次），防止已登录态下旧密码暴力尝试；`GET /api/auth/sms/status` 面向匿名客户端按 `requestId` 查询短信发送状态（受 `auth_public` 限流保护），严禁回显第三方短信厂商原始错误，失败仅返回固定脱敏提示「短信发送失败，请稍后重试」，防止信息泄漏与枚举。
- **短信限频与手机号加密**：短信发送限频唯一入口为 `service.ReserveSmsSend`：用 Lua 脚本原子完成冷却抢占（`SET NX`）与手机/IP/全站的小时、日配额检查，配额 Key 按自然小时/日分桶、仅首次创建设置 TTL；抢占发生在图形码与场景校验之后，后续失败通过 `SmsReservation.Release` 回滚。`sms_send_records` 表不保存明文手机号，仅持久化脱敏号 `phone_masked` 与 AES-GCM 密文 `phone_cipher`（DTO 标记 `json:"-"` 不对外输出）。
- **验证码场景隔离（`VerificationScene` / `SmsScene`）**：全部 6 个场景（`login`、`register`、`reset`、`bind`、`rebind_old`、`delete_account`）相互隔离、互不通用。其中 `rebind_old`（换绑校验原手机）与 `delete_account`（注销确认）为**仅限已登录用户向已绑定手机发送**的专用场景，只能经 `/api/auth/sms/send-bound` 发送，公开发送与验码换票入口一律拒绝；短信模板通过 `TemplateScene()` 复用 `reset` 模板。换绑手机成功后同事务吊销除当前会话外的其他会话；注销成功后清除认证 Cookie。

### 账号生命周期、自助昵称、停用与删除

- **自助修改展示昵称**：已登录用户可通过 `PATCH /api/auth/profile` 自助修改展示昵称（持久化于 `users.display_name`，允许重名、不修改登录 `username`），写入审计且**保留当前会话**。
- **无手机账号密码注销**：`POST /api/auth/account/delete` 区分两类账号校验：已绑定手机号的账号校验一次性短信验证码（`delete_account` 专用场景）；**未绑定手机号的账号支持直接输入当前密码经 bcrypt 校验注销**（不强迫先绑手机号），并在事务内复核账号手机号与密码哈希未并发变更。
- **会话撤销语义**：管理员保存已有用户时仅修改密码、置为非活跃状态（停用/禁用）或把管理员降级为普通用户才吊销该用户全部会话；普通资料编辑与用户自助修改展示昵称保留会话。保存/改密/改绑/管理员批量禁用路径的账号写入、运行取消、会话撤销与审计在同一事务内提交，缓存失效在提交后执行，缓存清理失败仍显式返回错误；删除/注销事务已提交后，停止运行进程通知与会话缓存清理失败只记录告警并降级（会话权威始终以数据库校验为准），不得把已提交结果报告成未提交。
- **最后活跃管理员保护**：可能减少活跃管理员数量的所有路径（`SaveUser` 降级/禁用、`DeleteUser`、管理员自助 `DeleteAccount`、`AdminBulkDisableUsers`）都在事务内先取 `users` 管理员保护锁（PostgreSQL `pg_advisory_xact_lock` 固定键），再按排除目标后的活跃管理员计数复核；并发降级/禁用/删除至少保留一名活跃管理员。禁止管理员禁用/降级/删除自己；最后一名活跃管理员的自注销也会被拒绝。
- **删除用户/注销账号顺序**：先完成身份、手机号/一次性验证码或当前密码、管理员守卫等校验，再开启事务；管理员删除（`DeleteUser`）与自助注销（`DeleteAccount`）统一事务内顺序：取管理员保护锁 → 复核目标状态、手机号/密码哈希与管理员约束 → 撤销会话 → 删除/禁用账号与释放手机号 → 在同一事务内执行 `PurgeUserInTx` 清理该账号全部 Agent 持久化数据（清理前捕获非终态 Run ID）→ 写入审计（`user.delete`，自助注销附 `selfDelete=true`）。任意校验、清理或审计失败整体回滚，账号、会话与 Agent 数据均保留；原 `http_auth` 中位于校验之前的破坏性 Agent 清理已移除。删除/注销不级联删除资产、任务与账务记录，在途任务仅由任务侧核对原结果，不重新提交。
- **停用/批量禁用顺序**：更新用户为 `ban`、在同一事务内调用 `SuspendUserRunsInTx` 取消该用户全部非终态 Run（关闭等待调用与未执行工具、写入取消事件；不调用任务取消端口、不新建任务）、撤销全部会话并写入审计；事务内取消失败同样回滚账号状态。
- **提交后停止通知与会话缓存**：删除/注销/停用事务提交后，使用不受请求取消影响的短时上下文清会话缓存并按捕获的 Run ID 通知停止本机/远端运行进程与唤醒事件订阅。停止通知或会话缓存清理失败只记录告警并降级（会话活跃始终按数据库复核、正向缓存仅作加速），不回滚也不误报已提交的账号变更；已取消或已删除的 Run 会由心跳续租失败、入口状态复核与 Agent 恢复 worker 重查账号状态后继续收敛。停用账号的 Agent 模型步、工具调用、审批执行、平台提案、等待唤醒/恢复重放与任务建单/预占均复核账号活跃状态，读取账号状态失败必须 fail-closed，不产生模型调用、画布写入、审批或收费副作用。
- **回归测试**：`auth/application/account_lifecycle_test.go`、`users/application/admin_users_test.go`、`agent/application/account_guard_test.go`、`generation/application/account_guard_test.go` 与 `bootstrap/auth_agent_lifecycle_test.go` 覆盖错误验证码/一次性验证码重放/自删/最后管理员并发降级与禁用、自助注销审计失败回滚与审计落库、事务提交后停止通知/会话缓存失败不误报未提交、停用后禁止新副作用、普通资料保留会话等场景。

### 浏览器认证端点

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/auth/captcha` | 图形验证码（Redis 存储） |
| POST | `/api/auth/sms/send` | 发送短信验证码（登录/注册/找回等场景） |
| POST | `/api/auth/sms/verify` | 验码换票（`smsTicket`） |
| POST | `/api/auth/sms/login` | 短信验证码登录（写 Cookie） |
| GET | `/api/auth/sms/status` | 按 `requestId` 查询短信发送状态（严格脱敏防枚举，不回显厂商原始错误） |
| POST | `/api/auth/register` | 注册（受 `allowRegister` 控制，写 Cookie） |
| POST | `/api/auth/login` | 用户名或 11 位大陆手机号 + 密码登录（写 Cookie） |
| POST | `/api/auth/password/reset` | 短信票据重置密码 |
| POST | `/api/auth/refresh` | 刷新并轮换会话（写 Cookie） |
| POST | `/api/auth/logout` | 撤销会话并清除 Cookie |
| GET | `/api/auth/me` | 当前用户（`OptionalAuth`） |
| PATCH | `/api/auth/profile` | 当前用户自助修改展示昵称（`displayName`，允许重名且不改 `username`） |
| POST | `/api/auth/sms/send-bound` | 已登录用户向已绑定手机发送验证码（仅 `rebind_old`/`delete_account` 专用场景） |
| POST | `/api/auth/password/setup` | 设置/修改密码（独立按用户每分钟 10 次限流） |
| POST | `/api/auth/phone/bind` | 绑定/换绑手机号（已绑定须先验 `rebind_old` 验证码） |
| POST | `/api/auth/account/delete` | 注销账号（已绑手机验 `delete_account` 短信验证码；未绑手机校验当前密码） |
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
| `web/src/features/admin/workspace/security-logs/`、`web/src/features/admin/workspace/settings/` | 管理端安全日志与系统设置页（路由直接挂载于 `web/src/app/router.tsx`） |

前端请求统一走 `web/src/shared/api/client.ts`（`credentials: "include"`，401 single-flight 刷新），禁止直连 `fetch`/`axios`，禁止读写浏览器 token。应用入口 `web/src/app/main.tsx` 显式构造运行时并安装到共享具名端口后再提供路由；`web/src/features/runtime/index.ts` 只导出组合根构造/绑定函数，不在模块加载时产生注册副作用。

账号切换与保存失败语义：
- 主动切号先停止接受旧会话新操作、按旧账号 scope 排空并持久保存画布/素材；保存失败时不切换账号，保留原账号与本地数据，弹窗提示“切换账号前本地保存失败”，可导出本地数据备份或稍后重试，不把旧内容写入访客或新账号。
- 登录失效（`expired`）或登出（`logout`）立即隔离旧账号内容、清理内存缓存与对象 URL，即使本地持久化失败也不维持旧身份；离线仅停止远端同步并保留本地作品与缓存供重试，不因网络错误清空本地数据。
- 同账号刷新只更新会话投影，不重复 hydrate；并发 401 只触发一次刷新；切号/刷新后旧请求按 scope/epoch 丢弃，不写入新账号。
- 生成操作键（`clientTaskId`/`idempotencyKey`）按账号 scope 持久化在 IndexedDB，切号只清内存映射并保留原 scope 数据；任务隐藏与生成历史删除只作用于当前账号明确选中的可见项。