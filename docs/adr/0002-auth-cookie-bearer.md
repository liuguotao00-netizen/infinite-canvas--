# ADR 0002：Cookie 会话与机器 Bearer 双轨认证

## 背景
浏览器 SPA 与机器客户端需要不同的认证边界，同时必须避免 CSRF、token 泄漏和认证方式回退。站点登录态不能依赖前端 JS 保存的 token。

## 决策
- 浏览器使用两枚 HttpOnly Cookie，前端 JS 不接触 token：
  - `mfncanvas_access`：`HttpOnly`、`Path=/api`、`SameSite=Lax`、生产环境或 TLS/HTTPS 请求 `Secure=true`、`Max-Age=ACCESS_TOKEN_MINUTES * 60`。
  - `mfncanvas_refresh`：`HttpOnly`、`Path=/api/auth`、`SameSite=Lax`、生产环境或 TLS/HTTPS 请求 `Secure=true`、`Max-Age=REFRESH_TOKEN_DAYS * 86400`。
- 登录/注册/短信登录成功一次写入两枚 Cookie，响应体只返回用户 DTO，不返回 token；`POST /api/auth/refresh` 在事务内使用 refresh 哈希 CAS（`WHERE id=? AND refresh_token_hash=?`）轮换会话并同事务写入 `previous_refresh_hash` / `rotated_at` 与设备信息、重写两枚 Cookie。
  - **8 秒并发刷新宽限窗（`RefreshRotationGrace = 8s`）**：多标签页并发携带同一旧 refresh 时，若旧 refresh 命中 `previous_refresh_hash` 且仍在 8 秒轮换宽限窗内（或并发 CAS 竞争失败），服务端返回 HTTP `409` + 顶层 `reason=refresh_in_progress`（`retryable=true`），**不吊销会话、不清除 Cookie**，前端结合 `navigator.locks` 跨 Tab 串行后携带最新 Cookie 重试；超过 8 秒宽限窗的旧 refresh 重放才判定为疑似盗用，立即吊销会话、清除两枚 Cookie 并返回 401。
  - **错误分类**：仅认证凭证失败（缺失/过期/已撤销/窗外重放）清除两枚 Cookie 并返回 401；数据库/Redis/网络等基础设施失败返回 5xx 且**保留 Cookie** 供重试。
- **账号生命周期与会话撤销保护**：
  - 所有可能减少活跃管理员数量的写路径（降级、停用/禁用、删除、管理员自助注销、批量禁用）共用 `users` 管理员保护锁（PostgreSQL 事务级 advisory lock），并发至少保留一名活跃管理员，且禁止管理员禁用/降级/删除自己。
  - 普通资料编辑保留现有会话；仅修改密码、换绑手机（吊销其他会话）、停用/禁用与管理员降级才吊销会话。删除/注销与停用在单事务内完成校验、取消非终态 Agent Run（或清理 Agent 持久化数据）、撤销会话、账号变更与审计，提交后再异步清理会话缓存与停止运行进程；入口账号状态读取失败必须 fail-closed，停用后禁止任何模型步、工具写入、审批或新建收费任务/预占。
- `POST /api/auth/logout` 幂等清理：先解析 access token/refresh Cookie 得到需要撤销的会话；撤销基础设施失败返回 5xx 并保留 Cookie；凭证不存在/已失效时清除两枚 Cookie 并返回 200。`ClearAuthCookies` 与设置 Cookie 使用相同 `Path`/`HttpOnly`/`SameSite`/`Secure`（`Secure` 按生产环境/TLS/`https://` 的 `PUBLIC_BASE_URL` 判定）。`GET /api/auth/me` 只读不补写 Cookie。
- 机器客户端使用独立 `/api/auth/token`、`/api/auth/token/refresh`、`/api/auth/token/revoke` 接口：响应 `{accessToken, refreshToken, expiresIn, user}`，永不设置 Cookie，拒绝仅 Cookie 认证（401）。
- 认证优先级唯一实现（`internal/modules/auth/sessionhttp` 与 `internal/transport/middleware`）：
  - 请求带 `Authorization` 时只走 Bearer 解析，必须是合法的 `Bearer <token>`（token 非空且无空白；多值头/非法 scheme 一律 401），失败绝不回退 Cookie。
  - 只有完全缺失 `Authorization` 时才读取 `mfncanvas_access` Cookie；Bearer 请求不读取 access/refresh Cookie。
- CSRF 改为 **Gin 原生中间件**（`middleware.CSRFMiddleware`），失败写统一 403 信封（`reason=csrf_failed`）并 `c.Abort()` 终止 Gin 链，不再用 `gin.WrapH` 仅写响应继续执行 handler：
  - 作用于 Cookie 认证的非安全方法（`POST/PUT/PATCH/DELETE`）与会写 Cookie 的认证端点（即使请求尚未携带 Cookie）：`/api/auth/login`、`/api/auth/register`、`/api/auth/sms/login`、`/api/auth/sms/send`、`/api/auth/sms/verify`、`/api/auth/sms/send-bound`、`/api/auth/password/reset`、`/api/auth/refresh`、`/api/auth/logout`、`/api/admin/login`。
  - 以 Go 标准库 `http.CrossOriginProtection` 为主，外层保留“`Origin`/`Referer` 均缺失拒绝、不接受 `Origin: null`、跨源拒绝（403 `reason=csrf_failed`）”严格契约；`Origin`/`Referer` 的 scheme+host+port 必须与 `PUBLIC_BASE_URL` 或请求 host 一致；合法精确 Bearer 机器请求跳过 CSRF，`/api/auth/token*` 不写 Cookie 不参与 CSRF；非法 `Authorization` 不能用来绕过。
- 前端不保存 token，并实现会话状态机 `unknown → refreshing → authenticated | guest | offlineError`：`/auth/me` 返回 guest 或 401 时单飞调用一次 `/api/auth/refresh`（401→guest；5xx/网络→`offlineError` 保留本地缓存）；自动刷新排除表仅包含登录/注册/短信/密码重置/refresh/token，`/auth/me`、`/auth/sessions`、`password/setup`、`phone/bind`、`account/delete` 允许 401 刷新重试；显式登出等待服务端撤销成功后切换 UI，失败展示错误并保留登录态供重试。
- WebSocket 握手使用 Cookie 认证时必须携带同源 `Origin`（拒绝空 Origin）；长连接在心跳/事件循环中复查会话未撤销且用户未禁用，失效则关闭连接。
- `AdminAuth` 在认证基础上校验管理员角色；管理端接口统一挂载在 `AdminAuth` 分组。

## 结果
Cookie 名称、属性、refresh 轮换 CAS、错误分类、登出幂等、Bearer/Cookie 隔离、CSRF 中止、WebSocket Origin/会话复验与会话恢复状态机由认证模块与中间件测试覆盖；前端不再读写浏览器 token，也不再保留 localStorage token 回退。相关模块结构见 [认证与短信模块](../backend/auth-module.md)。
