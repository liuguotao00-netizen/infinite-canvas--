# ADR 0004：存储资源、上传会话与一致性

## 背景
对象存储写入、资源元数据、上传分片和凭据管理需要保证事务回滚、幂等、权限隔离和安全配置保存。存储 Provider 配置与连接测试状态原本混在 settings JSON 中且用摘要/前端伪校验判断，容易造成状态分裂与凭据泄漏。

## 决策
- **归属**：存储 Provider 配置、连接测试票据、`storage_locations` 位置快照、`resources`、配额、上传会话、离线下沉与删除补偿全部归 `internal/modules/storage`。`settings` 模块不再持有存储 Provider 私有配置（`private.storage` 及 `storage_settings.go` 一并移除）；平台存储配置行改存 storage 模块自有的 `storage_settings` 单行表（主键固定 `platform`，`value_json` 加密）；**公开存储配置唯一来源为 `GET /api/storage/config`**（`mode`/`agentHistoryMB` 等），`settings.Public` 不再投影 `storage`。管理端 `/api/admin/settings/storage`、`/api/admin/storage/*` 由 storage 模块 handler 提供服务，并与 `storage_locations` 同一事务更新、写管理审计。
- **凭据与测试票据**：
  - Provider 凭据仅在服务端边界加解密，`storage_locations.value_json` 只存 `enc:v1:` 密文；`storage_locations` 仅保留 9 列（`id, scope, owner_id, provider, location_digest, value_json, active, created_at, updated_at`），不建 `storage_provider_tests`，不保存测试状态列。
  - 连接测试通过 `platform/storage.Driver` 写入探针 → Range 206 校验 → 删除；成功返回 15 分钟无状态 HMAC `testTicket`（包含规范化 provider digest、密钥摘要、`issuedAt`/`exp`、host），不落库、不自动启用；保存存储设置仅在连接地址/桶/区域/凭据/PathStyle 发生实质变化时才要求校验 `testTicket`。容量测算在行锁事务内仅局部更新 `CapacityBytes`/`CapacityCheckedAt`/`CapacityExceeded` 三个观测字段（未保存草稿只读不落库），默认容量阈值 `0`（不限），超限仅标告警并上报 `mfncanvas_storage_capacity_exceeded` 指标，**绝不自动禁用生产 S3**。删除 `storageConnectionFingerprint`、`testedDigest`、`backfillStorageTestState` 与前端伪校验。
  - 管理端响应只返回脱敏视图与 `hasSecretAccessKey`/`hasSessionToken`；保存时留空密钥沿用旧值。
- **存储 SDK 与 STS / Multipart**：`platform/storage.Driver` 统一 `SignedURLOptions` / `ObjectStream` / Multipart / 错误分类；S3、S3 兼容存储与**七牛云 Kodo**全链路统一走 AWS SDK v2（`aws-sdk-go-v2`，已彻底拔除 `github.com/qiniu/go-sdk/v7`），火山 TOS 使用官方 `ve-tos-golang-sdk/v2`（拒绝 `tos-s3-*` 兼容端点），阿里云 OSS 使用官方 `aliyun-oss-go-sdk`，腾讯 COS 使用官方 `cos-go-sdk-v5`；删除手写 HMAC-SHA1 OSS 签名与旧 `aws-sdk-go` v1。阿里云 OSS、腾讯云 COS（及 S3/TOS）支持 STS 临时凭据（`SessionToken`）。云 SDK 客户端必须注入统一 `platform/outbound` 的 HTTP Client/Transport（遵守超时/重定向/私网策略并支持 ctx 取消），S3 缺少 Pool 返回配置错误而非静默使用默认客户端。
- **安全配置**：校验厂商/预设白名单、Endpoint 根 URL，拒绝 userinfo/query/fragment；HTTP Endpoint 仅允许 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS`（`host[:port]` 白名单）；MCP 出站使用独立的 `MCP_ALLOWED_PRIVATE_HOSTS`，互不影响；`PathPrefix` 默认 `mfncanvas`；上传分片/本地存储/临时目录统一从 `DATA_DIR` 派生。所有出站请求、对象存储读取、代理与重定向逐跳校验统一走 `internal/platform/outbound`：本地解析全部 DNS 地址并按策略校验、使用已校验 IP 连接（保留 SNI/Host）、支持默认端口/IPv6/`host:port` 与多 IP 失败切换；代理 DNS 策略与直连一致，TUN fake-IP 需显式私网白名单。
- **一致性模型**：
  - 写入：先写对象存储（或本机临时文件）→ DB 事务创建 `resources` 并置 `ready`；DB 失败则删除对象或入 `resource_deletion_jobs` 清理。并发同 `uploadKey` 幂等使用 `OnConflict DoNothing` 后查询，不在失败事务（PostgreSQL 事务中止）内继续查询；重复上传返回同一资源。
  - 删除：DB 事务标记 `status=deleted` 并写 `resource_deletion_jobs`（outbox），worker 使用独立 `context.WithTimeout`（不绑定原请求 ctx）删除对象，失败按退避计算 `next_retry_at` 重试；对象存储成功但 DB 失败的补偿同队列。
  - 离线上传：`resource_offload_jobs` 以幂等键、`origin_instance_id`（标记落盘来源实例，多实例仅认领本机任务）与状态机 `pending/processing/done/failed/cancelled` 驱动，至多一次生效；本地原件/播放副本按延迟清理时间回收。
  - 上传会话、无状态 S3 Multipart 与大视频流式化：`upload_reservations` 含 `reserved_bytes`/`status`（`active`/`consumed`/`released`）/`expires_at`/`consumed_at`/`resource_id` 以及 **4 列 S3 Multipart 状态**（`storage_location_id`/`object_key`/`multipart_upload_id`/`parts_json`）；上传会话或生成结果保存在同一事务锁用户存储状态并检查 `used + active_reserved + size <= quota`，写入预留后按完成/失败/过期结算或释放，避免并发总配额超卖。云存储分片上传全链路走无状态对象存储 Multipart（多实例无粘性），本地回落模式流式合并分片且采用临时文件 + rename；大视频全链路走受控临时文件流式化避免 OOM；同一 `uploadId` 幂等返回同一资源，**缺片/合并失败/云存储失败/DB 消费失败保留分片可重试**，过期预留由清理 worker 回收并中止云端未完成分片。
  - 字节统计统一由数据库方言 `OctetLengthExpr`（PostgreSQL `OCTET_LENGTH(col)`）计算，不保留 GORM hooks/回填脚本。
  - 结构化资源反向引用表：`resource_references(resource_id, owner_type, owner_id, user_id, created_at)` 随日志/任务/素材/工作流写入维护，替代前导 `%` LIKE 扫大表；存储模式枚举已硬切为 `server_s3`（移除 `server_sqlite_s3`）。
  - 画布立即物理硬删、媒体版本强归属与素材强删断链修复：`CreateCanvasMediaVersion` 强制要求父 `canvas_projects`、目标节点与父版本均已存在且归属当前用户（否则直接返回 404/409 拒写且绝不落库、不扣配额，已彻底移除 `pending_reason` 列与 `canvas_version_pending`）。画布单删与批量删除已硬切为**立即物理硬删**（无 7 天软删保留）：在账号配额锁 → owner 事务锁 → 画布行锁单事务内完成租约/Agent 活动校验与级联清理、物理删除画布与版本/计数器/反向引用，并由 `storage.ReleaseUnreferencedResourcesTx` 在同一事务复核其他画布/素材/任务/历史/候选引用后只对无引用原件立即软删 `resources` 并投递 `resource_deletion_jobs` outbox，提交后立即失效账号存储用量缓存释放配额。素材支持 `purge=true` 二次确认强删（跳过画布/历史引用拦截，仍保护官方素材、跨用户资源与在途任务，秒级释放配额），画布加载与保存时自动检测并修复已强删的断链媒体引用。
- **访问控制**：资源访问统一经访问策略（`shared/assets`：Purpose/Variant/Delivery）、归属校验、Range/播放回退与签名 URL；本地入口 `/api/resources/:id/file` 必须登录并校验归属（管理员跨用户读取写审计），公开接口 `/api/public/resources/:id/file` 验签，公开分享媒体走 token + 投影白名单；`/api/v1/resources/access` 批量解析；`resources.public_url` 与 `PublicURL` 兜底删除，读取只按 `storage_setting_id` 快照解析。
- **`/api/proxy-image`**：必须登录；经统一 outbound 防 SSRF/重定向逐跳校验；仅允许 http/https 栅格图片并按内容嗅探（拒绝 SVG/HTML/未知类型），限制响应体大小与超时，输出 `nosniff` 与 `Content-Disposition`，不透传上游 `Content-Type` 或任意响应头。

## 结果
`resources`、`storage_locations`、上传/补偿队列表共享显式事务与幂等约束；测试覆盖密钥保留、票据不落库、回滚、并发 complete、删除 outbox 重试与访问策略。表结构见 [数据库说明](../backend/backend-database.md)，配置字段见 [系统配置数据结构](../backend/system-settings.md)。

