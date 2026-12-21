# 没烦恼创作文档索引

## 项目介绍

- [快速开始](overview/quick-start.md)
- [功能介绍](overview/features.md)
- [Docker / Compose / Render / 发布包部署](overview/docker.md)
- [第三方 GitHub 提示词仓库](overview/third-party-prompt-repositories.md)

## 操作手册

- [画布节点操作手册](canvas/canvas-node-manual.md)
- [画布快捷键](canvas/canvas-shortcuts.md)

## 开发文档

- [本地开发与重置流程](backend/local-development.md)
- [接口响应约定](backend/api-response.md)
- [认证与短信模块](backend/auth-module.md)
- [系统配置数据结构](backend/system-settings.md)
- [数据库说明（SQLite + PostgreSQL / 版本化迁移）](backend/backend-database.md)
- [画布数据结构](backend/canvas-data-structure.md)
- [充值说明](backend/credit-recharge.md)
- [Canvas Agent 与 Codex 插件](../canvas-agent/README.md)

## 架构决策记录（ADR）

- [ADR 0001：模块化单体与依赖 DAG](adr/0001-modular-monolith-dag.md)
- [ADR 0002：Cookie 会话与机器 Bearer 双轨认证](adr/0002-auth-cookie-bearer.md)
- [ADR 0003：版本化数据库迁移](adr/0003-versioned-migrations.md)
- [ADR 0004：存储资源、上传会话与一致性](adr/0004-storage-consistency.md)
- [ADR 0005：运行时生命周期、依赖注入与可观测性](adr/0005-runtime-lifecycle-observability.md)
- [ADR 0006：工作流任务两阶段提交与预建补偿](adr/0006-workflow-task-two-phase-commit.md)
- [ADR 0007：任务结果交付与计费待核对、幂等及单事务边界](adr/0007-task-delivery-billing-reconciliation.md)
- [ADR 0008：前端本地优先同步与待同步可见性](adr/0008-frontend-local-first-sync.md)

## 项目进度

- [待测试](progress/pending-test.md)
- [TODO](progress/todo.md)

## 赞助支持

- [打赏支持](support/donate.md)

## 说明

- 站点登录态只由 HttpOnly Cookie（`mfncanvas_access` / `mfncanvas_refresh`）承载，前端不保存 token；写请求执行 CSRF 同源校验（Gin 原生中间件失败 `Abort`，403 `csrf_failed`）；机器调用使用 `/api/auth/token*` 签发的 Bearer Token，两条轨道严格隔离；刷新/登出按认证失败与基础设施失败分类处理。
- 未登录使用游客本地 scope 浏览/保存个人数据；登录后本地优先保存、按账号 scope 同步到云端（pending/outbox/tombstone，冲突保留恢复副本并可见待同步）；AI 创作须登录并使用系统渠道；本地/自定义渠道已下线，渠道凭据只在服务端加密保存。
- 任务结果交付与计费分离：成功先交付结果并固化 `settlement_evidence_json`，结算业务失败置账单 `uncertain` 等人工核对；自动退款严格排除已交付/恢复/结果保存失败任务；支付异常写 `payment_anomalies` 人工处理，不自动原路退款（见 ADR 0007）。
- 数据库仅支持 SQLite 与 PostgreSQL，无数据库外键，schema 以 `cmd/migrate` 的 `00001_init.go` 基线为准（未发布前可直接修改，发布冻结后只能追加新版本）；迁移使用 PostgreSQL session lock / SQLite flock 与破坏性 down 保护；不兼容旧库/旧浏览器缓存，按 [本地开发](backend/local-development.md) 五步流程重置。
- 部署端口统一为 `3000`（本地后端默认 `8080`、Vite 开发服务器 `3000`）；探针为根路由 `/healthz`、`/readyz`、`/metrics`（生产需 `METRICS_TOKEN` Bearer 鉴权）；生产模式强制校验管理员强密码与各密钥。
