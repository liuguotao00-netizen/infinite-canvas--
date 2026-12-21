---
title: TODO
description: 当前项目后续值得处理的事项
---

# TODO

本文档记录当前版本交付后仍需跟进的事项（全栈模块化单体硬切后）。

## 已完成的验证（证据见 `docs/progress/pending-test.md`）

- [x] 后端：`gofmt`、`go build ./...`、`go vet ./...`、`go test -p 2 -count=1 ./...` 全部通过；关键并发用例 `go test -race` 通过。
- [x] 前端：`bun run typecheck`、`bun run test:run`（85 文件/255 用例）、`bun run test:boundaries`（18）、`bun run check:boundaries`（862 源文件零违规/零循环）、`bun run build` 全部通过。
- [x] 真实后端 Playwright E2E：本机 `E2E_PORT=3100 E2E_BROWSER_CHANNEL=chrome bash scripts/run-e2e.sh` 通过 17/17（1 个真实后端 smoke + 4 个真实后端契约/页面用例 + 12 个确定性 mock flows）。
- [x] PostgreSQL：本地 PG 18.6 与隔离 `postgres:16` Docker 容器均通过迁移生命周期、破坏性回滚守卫、`TestPhysicalSchemaPostgres`、支付渠道流水部分唯一索引、billing/storage/database 测试；SQLite 迁移生命周期同样通过。
- [x] Docker 与部署配置：镜像构建、独立迁移、非 root `USER app`、默认内部 PORT 3000、`/healthz` 200、`/readyz` 200、无 token `/metrics` 401、Bearer `/metrics` 200 均通过；Compose 配置解析与生产必填 env 拒绝启动已实测。
- [x] 插件包锁 129 归档一致；画布生成契约 `go generate` 无漂移；Comfy Bridge 独立模块测试通过。
- [x] 跨域只读查询与装配边界：仓储跨模块 service 调用清零并由 archtest 守卫；billing/payment/generation/workflows 跨域只读表查询已改为 owner 公开投影/子查询；任务清理资源回收已接入；可观测性指标已注册并采集。

## 待环境/人工确认

- [ ] 托管 CI 远程 `postgres-migration` / `e2e` / `docker-smoke` job 尚未触发（本机已执行等价 PostgreSQL 16、E2E、Docker 验证）。
- [ ] 真实支付渠道（支付宝/微信沙箱）、真实对象存储（S3/TOS/OSS/COS/七牛）与真实 LLM/工作流上游凭据环境联调；验证支付通知并发/异常处理/对账分页与人工核对补扣/免除。
- [ ] 需要真实种子数据的浏览器 E2E 仍可在后续补充：切号持久化失败/导出、生成幂等重放、草稿 24h 跨端恢复、账单核查/批量审核真实数据页面（目前由单测/集成覆盖）。
- [ ] 生产真实切换/发版未执行，按计划需单独授权；不自动清库或重置浏览器。

## 后续可选改进

- [ ] 支付异常若后续需要网关自动原路退款：扩展支付插件 RPC 协议（新增退款方法/签名/幂等与审计），不保留空接口。
- [ ] 协议离线文档资料（原 `internal/shared/protocol/docs` 因无引用已删除）如未来重新需要协议文档展示，恢复明确的文档 API/embed 与测试后再引入，避免“文件存在但无引用”。
- [ ] 随业务增长评估把 `prefix-uuid` ID 列宽统一策略固化为 schema 约定/测试（当前工作树已将 36 长度标识列放宽至 64 以适配 PostgreSQL）。
