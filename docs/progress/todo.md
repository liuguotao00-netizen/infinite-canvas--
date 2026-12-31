---
title: TODO
description: 当前项目后续值得处理的事项
---

# TODO

本文档记录当前版本交付后仍需跟进的事项（全栈模块化单体硬切后）。

## 已完成与验证基线
- [x] 全栈 64 项审计缺陷（10 P0 + 17 P1 + 23 P2）与 14 项周边深层断层一次性彻底根治（当前基线 **114 张业务表 + 1 张 `schema_meta`**、**49 个** 单源 Agent 工具、**17 个** 后端业务模块、**13 类** 内置画布节点）：强类型隔离 `mfp_` PAT 与交互式会话并闭合 9 处生命周期联动；清零 5 个挂包并拆分不可变 `ExternalToolGateway` 消除 `SetExternalAgentToolPort`；渠道熔断与停 Key 脱离取消信号、打通逻辑模型工作流脱敏投影与 `DirectVoiceStudio` 多 Key 切线、解除角色卡/商品卡保存 409 死锁并补齐 `media-conversion`/`colorGrade` 公开分享；打通外部 `knowledge_search` 与无金丝雀直通批量生成 `generate_media_batch`（严守 `42/42` 文件与 `158/158` 方法）、终结两条 15s 恢复死循环并反转批量激活顺序；四端物理删除远程 Shell 与 `WorkspaceRoots`、落地 5s 宽限窗 + 跨进程 `refresh.lock` 单源刷 Token 与本地 HTTP MCP 五层零信任防线；修复画布 `ColorGrade`/`MediaConversion` 9 处断链、Agent 节点级引用聚合、离线涂鸦 `Mod+Z` 矢量保护、ZIP 音色/涂鸦归档、`Stack` 粘贴/分享/拖拽、硬切清零旧伪 ID、将 `WorkflowCustomFieldsPopover` 上提 `shared` 拉齐全站 5 大生成入口并消除 Vite 混合导入警告；四端全量自动化门禁（主后端 122/122 Go 包 + `-race` + 0 死代码、`mfn-bridge` 三端零 CGO、`mfn-bridge-desktop`、`web` 438/438 测试与 0 警告构建）100% PASS；详见 `docs/progress/pending-test.md` 顶部 1.18 节。
- [x] 外部 Agent 零安装 Remote MCP、ComfyUI 可视化中文化映射、Agent `toolgate` 描述瘦身与 Bridge 全栈硬切瘦身（当前基线 **114 张业务表 + 1 张 `schema_meta`**、**49 个** 单源 Agent 工具、**17 个** 后端业务模块）：新增 `auth` 个人访问令牌 `user_api_tokens`（`mfp_`）与独立于本地连接开关的云端 Streamable HTTP `POST/GET/DELETE /api/mcp`（12 核心+单源网关工具）；`mfn mcp` 统一精简工具面并新增 loopback `--transport http`；管理端上线 ComfyUI/RunningHub 50+ 节点中文化可视化表单映射器、前台目录剥离 `workflowJson`、画布闭合 `fieldValues` 动态参数表单并删除 `comfy-worker` `:8189` 旧代理修复 `media` 回传断层；`agent/toolgate` 新增 `SlimStepTools`（Top 15 工具体积立省 37.6%）；全链路物理删除 `bridge_session_grants`、`roles`/`tags`、13 条冗余/双轨路由、`LocalBridgePort.TryConsumeSessionGrant`、Web 批授权/产物管理面板与桌面端 `TrustScopeTab`/`AdaptersTab`（5 Tab 收敛为 3 视图，探测即就绪）；详见 `docs/progress/pending-test.md` 顶部 1.17 节。
- [x] `mfn-bridge` 一核双模本地连接体系对齐移植与旧本地桥单轨清零（当前基线 **114 张业务表 + 1 张 `schema_meta`**、**49 个** 单源 Agent 工具、**17 个** 后端业务模块、**14 个** 前端业务 Feature）：新增 `internal/modules/bridge` 六层模块（与 `agent` 零互导，经 `bootstrap/agentadapters` 的 `LocalBridgePort` 与 `ExternalAgentToolPort` 双向正交适配，实现免浏览器直连且 100% 零外部工具能力退化）、`settings.FeatureAvailability.localBridgeEnabled`（默认 `false`）总控开关、`mfn-bridge/` 四层零 CGO Go 核心（后续已彻底移除远程 Shell 与 `WorkspaceRoots`、收敛为 5 大确定性本地创作能力，含 `comfy-worker` 子命令、13 类节点与单源平台工具 CLI / `mfn mcp` 及 6 大终端 Agent 一键武装器）、`mfn-bridge-desktop/` 模块化 Tauri 2 桌面客户端与 Web `features/bridge`（`/bridge`、`/bridge/pair`、画布 L4 底栏连接胶囊、`/admin/features` 开关）；彻底物理删除 `canvas-agent/` 目录与前端 36 个旧网页 Codex 双轨文件；详见 `docs/progress/pending-test.md` 顶部 1.14 节。
- [x] 全栈架构根治与双轨清零（Phase 1–6，60 项架构/双轨/跨层耦合缺陷硬切收敛；当前基线 **102 张业务表 + 1 张 `schema_meta`**、**28 项** `audit.TargetType`、**8 个周期 Worker**）：新增独立 `generation_policies` 表（`generation` 模块自治）与 `channel_api_keys.disabled_code` 结构化停用码；彻底斩断 `logs` 跨层 SQL `JOIN` 高层表（查询上移 `admin`、大盘下沉 `analytics` 并修复切线请求算力翻倍）、`channels -> pluginruntime.Center` 反向依赖与前端 `shared -> runtime-bridge` 逆向依赖；统一协议出站鉴权与声明式扩展选项、VLM 识图归口 `generation`、卡库/音色库事务锁序与画布主媒体删防、Agent 单源 `toolgate`/`waiting`/`canvas_viewport`/`media_node_spec` 与强类型副作用、前端 `shared/lib/anchor-cards.ts` 单源与 `node-input-expansion.ts` 多模态展开、调色 `sepia` 缓存键修复与有界 LRU、视频工作台 `/video` 全链路接入 4 项视频扩展参数、外部本地 Agent `/config` 真实验证 Token 与登出清凭据、管理端抽屉瘦身与单源收口；新增 `TestRepositoryRawSQLNoCrossLayerTableJoin`、`agent/application` 禁传 `*Service` 守卫（收紧至 158 方法）与 `shared-no-runtime-bridge` 永久门禁；详见 `docs/progress/pending-test.md` 顶部 1.12 节。
- [x] 全栈彻底根治与生产级技术债清零（Wave 1–7 及阶段 D 终极收口；历史基线演进记录）：专一 PostgreSQL + 极薄 `Dialect` + Goose 原生 `migrations/postgres/00001_init.sql`（历史阶段收口时为 89 表/330 索引；删除无消费方的 `task_logs`/`tools`/`tool_favorites`、空壳表 `logical_model_price_skus` 与 3 张 `generation_execution_*` 拆层表，移除 `canvas_projects.deleted_at` 软删列与 `canvas_media_versions.pending_reason` 列，明确保留 `billing/team` 团队钱包骨架及 `teams`/`team_memberships`/`credit_transfers` 3 张表作为未来扩展项；新增 `canvas_snapshots`、`client_diagnostic_reports`、`agent_canvas_mutations`、`agent_media_batches`、`resource_references`、`canvas_projects` 标量列表列、`plugin_registry_entries`/`plugin_package_blobs` 与 `payment_reconciliation_items` 3 列；SHA-256 指纹预检 + `TestPhysicalSchemaPostgres` 全自动机审）；优雅关停严禁在 `http.Server` 设置 `BaseContext`，改用独立 `sseShutdownCh` 通知活跃 SSE 长流体面退出并保障在途 POST 写请求完成；客户端取消/断连统一由 `httpx.FailError` 映射为 HTTP `499`（`reason=client_canceled`）+ 标准 JSON 信封 + `slog.Warn`；PG 连接池与超时保护 + Redis 自动自愈 + 全仓协程 `RecoverGoroutine`（`mfncanvas_goroutine_panics_total`，共 **46 个** Prometheus 业务指标）+ 统一 `redis_rate` 分布式限流；后端 14 模块严分 `model/`/`dto/`、全仓非测试 Go 文件严格 `< 750` 行并由 `archtest` 永久守卫、`staticcheck -checks U1000` 零死代码、`pluginruntime.Center` 两阶段原子原语移出 PG 事务；管理端 **5 个对称 `GET/POST` 设置子域**（`basic`/`storage`/`payment`/`sms`/`public`）+ 单条渠道 CRUD 409 强保护（被活跃逻辑模型或在途任务占用返回 409 并列出阻塞清单、价档统一软删、失效路线单条标红不清空健康备线）+ 逻辑模型能力边界后端单源纯函数 `LogicalCapabilityBounds` 与 `POST /api/admin/logical-models/capability-preview`；画布加载（`GET` 不在内存改写 DB 原文、无 `deleted_at` 列、`patch_node` 强制完整 `Before` 校验）；审计日志归口 `admin` 模块并由 `archtest` 与前端强对账 `audit.TargetType` 22 项权威枚举；存储模式硬切 `server_s3`、`POST /api/v1/assets/by-resource-keys` 批量回查、`routes.golden` 同步至 **340 条路由**；详见 `docs/progress/pending-test.md` 顶部「全栈彻底根治与生产级终极收口（当前版本）」。
- [x] 计划收口补强：P1-2 切线暂停确认闭环（持久化待确认、前端确认/拒绝、补差/释放、拒绝/过期/取消退款、确认用户行锁序与 PostgreSQL 并发契约）；P0-5 收费审批/会员履约/切线锁序屏障与 D1 PostgreSQL 等待过期/回答竞争测试；G1 PostgreSQL 真实采样性能证据；修复 Dockerfile arm64 构建架构与发布包软链接启动问题并完成隔离 Compose、真实 Bridge 双向回连、重启/停机释放与发布包首次启动实测；详见 `docs/progress/pending-test.md`「计划收口补强：切线暂停确认、双库锁序/性能证据与部署发布包实测」。

- [x] 独立复核修复（B1/C2/B2）：远删清理持久化固定账号 scope/storage/令牌并写前写后复核、外部任务数/视频秒数纳入权限 API 确认预算（未确认自报值不成为可信上限，收紧/重试/换执行身份不放大）、素材身份移除节点 ID 后缀回退并由生成路径写入显式 outputIndex；详见 `docs/progress/pending-test.md`「独立复核修复：切号持久化 scope、外部任务/视频预算确认与素材身份硬切（B1/C2/B2）」。
- [x] 独立复核修复（P0-5/D2/B3）：单/批量画布删除与画布媒体版本删除统一在首个数据库事务前取得账号存储配额锁（含 SQLite/PostgreSQL 条件屏障测试）；D2 会话删除先持久化 `deleting` 意图与作用域指纹、删除事务内锁行复验，首次新会话写入取代旧意图并清理旧版本数据，新会话数据/运行不被旧删除或旧版本重放误删且不继承旧状态（`agent_conversation_deletions` 扩展 `state/scope_fingerprint/updated_at` 与 `deleting` 部分唯一索引，保持十七张 Agent 表）；B3 批量禁用提交后停止/缓存失败只告警并继续后续用户、返回真实已禁用数量且调用方可重试收敛。验证：`gofmt` 无输出、`go build ./...` 退出码 0、`go test -count=1 ./internal/modules/canvas/... ./internal/modules/agent/... ./internal/modules/users/... ./internal/platform/database ./internal/archtest` 退出码 0、bootstrap 本范围定向锁序/画布用例退出码 0（整包 bootstrap 当前受并行工作树 storage 地址校验与 C1/C3 执行计划非本范围用例失败影响，详情见 pending-test）、并发删除竞态用例 `-race` 退出码 0；详见 `docs/progress/pending-test.md` 的独立复核三项缺陷修复条目。
- [x] 本轮 G4 最终收口（文本正文硬切 + 独立 Docker 实测）：`canvas-text-format.ts` 删除“正文为资源 URL 时回退 `prompt`”旧同步兼容分支并按硬切更新测试/文档；核对独立视频分析接口无浏览器消费方，不新增 `canvas-video-analysis.ts`；`agent-runner/Dockerfile` 补 `chown -R app:app /app` 修复只读容器下 `USER app` 读取入口脚本权限。前端 `bun run typecheck` 通过、`canvas-text-format.test.ts` 2/2、`bun run test:run` 225 文件/988 用例、`bun run test:boundaries` 23/23、`bun run check:boundaries` 1213 源文件 0 新增违规/0 循环；隔离 Docker 实测主镜像与 `agent-runner` 构建成功，生产缺失 `AGENT_*` fail-fast、迁移 `up/status`（`current=1 latest=1`）、`/healthz` 与 `/readyz` 200、无 token `/metrics` 401/带 token 200、主镜像无 Node、runner 只读根文件系统 `/healthz` 正常；容器/卷/网络/临时上下文已清理，验证镜像保留。详情见 `docs/progress/pending-test.md` 的「最终收口：文本正文硬切与独立 Docker 实测（G4）」。

- [x] 最终 G3 全量文档核对与收尾（当前最终工作树，仅文档与模板注释）：同步十七张 Agent 表（含 `agent_turn_budgets`/`agent_conversation_deletions`）与 `agent_session_permissions.max_credits_microcredits`、统一 `billingrules` 数量/成本/终态结算口径与账单金额字段（`charge_limit_set`/`uncapped_amount_microcredits` 等）、外部首笔正预算须用户经权限 API 确认、`maxSteps=0` 默认 50/最大 9999、画布软删除 7 天保留与回收边界、主镜像 FFmpeg 运行时与配置校验、联合写入锁序及 `sending/unknown` 派发恢复、D2 会话版本幂等/清理台账、D3 原生工具纠偏/Pi 跨进程恢复与 E3 有效输入统一；修正 `todo`/`pending-test` 中“主镜像无 FFmpeg”、工作区构建被并行导出阻断、`archtest` 基线失败等过期描述，收敛 `CHANGELOG` Unreleased 为版本级归纳，历史失败快照标注已收口。验证：`go test -count=1 ./internal/transport/router`（ok 1.830s）、`go test -count=1 ./internal/archtest`（ok 16.923s）、`go test -count=1 ./internal/modules/agent/application/tools`（ok 0.813s，工具 schema 无漂移）、`cd web && bun run typecheck` 通过、`bun run check:boundaries`（1227 源文件 0 新增违规/0 循环）、`bun run build` 通过（✓ built in 37.42s）、`git diff --check` 无输出、Markdown 相对链接/图片目标缺失 0。
- [x] 本轮 G3 最终核对（仅文档与提示词校验）：`go test -count=1 ./internal/transport/router`（ok 0.714s）、`go test -count=1 ./internal/archtest`（ok 6.361s）、`go test -count=1 ./internal/modules/agent/application/tools`（ok 0.396s，33 工具 schema 与 `core.md`/`core.ts` 无漂移）通过；B4 定向清理测试 `internal/modules/users/application -run TestCleanupExpiredArchivedAssets`（ok 0.801s）、`internal/modules/storage/service -run 'TestStaleUnreadyCleanup|TestDeleteStorageObject|TestResourceDeletionFailure|TestReleaseUnreferenced|TestUpload'`（ok 1.733s）、`internal/modules/storage/service -run TestOffloadCASFailure`（ok 2.410s）通过；`cd web && bun run typecheck`（`tsc --noEmit`）通过；Markdown 相对链接/图片目标缺失 0；`git diff --check` 无输出。详情见 `docs/progress/pending-test.md` 的 A1、B4、G3 条目。
- [x] 逐批后端与前端门禁（历史逐批结果见 `docs/progress/pending-test.md`）：`gofmt`、`go build ./...`、`go vet ./...`、`go test -p 2 -count=1 ./...`、关键并发 `go test -race`；前端 `bun run typecheck`、`bun run test:run`（最新逐批 225 文件/985 用例）、`bun run test:boundaries`（23/23）、`bun run check:boundaries`（1213 源文件 0 新增违规/0 循环）、`bun run build`。本轮 G3 未修改业务代码。
- [x] 真实 PostgreSQL 迁移与物理校验：迁移生命周期、破坏性回滚守卫、旧库 SHA-256 指纹预检拒绝、`TestPhysicalSchemaPostgres`（93 张业务表 / 343 个索引全自动物理比对）、支付渠道流水部分唯一索引与并发测试通过（已彻底移除 SQLite）；托管 CI 远程 job 仍待提交后实跑。
- [x] 隔离 E2E 与重启链路：隔离真实后端 Playwright 最新整套通过（含租约竞争/双标签/恢复场景）；等待调用跨进程重启由 `scripts/agent-restart-e2e.sh` 覆盖。
- [x] Docker/Render/发布包：主镜像与 `agent-runner` 隔离构建、生产缺 Agent 配置 fail-fast、迁移 `up/status`、探针、`/metrics` 鉴权、主镜像无 Node（运行阶段内置 FFmpeg）与真实小视频取帧 smoke 已实测（临时容器/卷/网络/镜像/上下文均已清理）；Render 与发布包目标机首启、托管 CI 远程 job 仍列在待环境确认。
- [x] 验收缺口收口（历史阶段 G2 预检与 G1 重复样本基准已归档，当前最新基线已升级为原生 `migrations/postgres/00001_init.sql` + SHA-256 指纹 + 真实 PG 93 张业务表 / 343 个索引物理自动校验）：详见 `docs/progress/pending-test.md`。
- [x] 插件包锁 129 归档一致；画布生成合同 `go generate` 无漂移；Comfy Bridge 独立模块测试通过；33 个工具 schema 与 `core.md`/`core.ts` 生成无漂移。

## 本轮画布与 Agent 根治方案（A1–G4）落地状态（已完成，待用户测试确认；外部环境验收项见下方）

- [x] A1 工程基线、边界检查与重启/CI 用例（`docs/progress/pending-test.md`：工程基线、边界检查与重启/CI 用例（A1））
- [x] A2 跨模块依赖、状态归属、事务边界与跨端契约（`docs/progress/pending-test.md`：跨模块依赖、状态归属、事务边界与跨端契约（A2））
- [x] B1 冲突重放、远删核实与恢复副本入口（`docs/progress/pending-test.md`：画布本地优先同步：冲突重放、远删核实与恢复副本入口（B1））
- [x] B2 素材身份、登记、换绑与跨账号隔离（`docs/progress/pending-test.md`：画布本地优先同步：统一素材身份、登记、换绑、恢复与跨账号隔离（B2））
- [x] B3 账号删除、停用、并发管理员保护与 Agent 停止顺序（`docs/progress/pending-test.md`：账号删除、停用、并发管理员保护与 Agent 停止顺序（B3））
- [x] B4 归档清理游标、上传与回收竞争、云端对象清理（`docs/progress/pending-test.md`：归档清理、上传与回收竞争、云端对象清理（B4））
- [x] C1 双定价、成本快照与多渠道切线（`docs/progress/pending-test.md`：双定价、成本快照与多渠道切线（C1））
- [x] C2 三档权限、逐笔授权、轮次预算与并发建单（`docs/progress/pending-test.md` 2.34 ...（C2））
- [x] P0-3 金额语义分离、可信外部预算记录、耗尽停止与步数语义（`docs/progress/pending-test.md`「P0-3 金额语义、可信轮次预算、耗尽停止与步数语义」）：外部初始正预算改为用户经权限 API 显式确认并同事务同步，未确认预算即使 ≤200 也不自动付款；人工核对结算/恢复补扣同时受预授权金额与正数消费上限约束；B1/C1/C2/C3 回归测试复核通过。
- [x] P0-5/P0-6 联合写入锁顺序与统一派发状态恢复（`docs/progress/pending-test.md`「P0-5 联合写入锁顺序与 P0-6 统一提交状态恢复」）：配额锁最外层先于事务/建单与画布事务内占用不重入配额锁/终态与支付履约先锁账户再锁任务账单订单；发送前 sending CAS、回执核对恢复、明确未受理才换键重试/切线、未知 uncertain、关停保持 running、旧代次不能写终态；Comfy Bridge 提交中断按幂等键查询 ComfyUI 核对并收敛 `failed + dispatch=unknown` + 账单 `uncertain`，RunningHub/Agent 草稿 408/409/425/429/5xx 统一按结果未知不退款不重发；SQLite 与 PostgreSQL 双库反向时序契约测试通过。
- [x] P1-2 渠道切线价格/授权范围暂停确认与原任务恢复（`docs/progress/pending-test.md`「P1-2 渠道切线价格/授权范围暂停确认与原任务恢复（当前版本）」）：确认未提交上游后复核分组/授权范围/有效期/剩余额度/次数与秒数，需重报时持久化待确认快照暂停调度并经 `POST /api/v1/tasks/:id/route-switch` 确认/拒绝；确认在原任务原子更新线路/输入/协议绑定/尝试/账单预占与成本/授权（只补差额或释放多余、不二次消费），确认切线先锁活跃用户行再预锁算力账户/任务/账单并与账号停用提交严格串行，拒绝/过期/取消按确认未提交失败退款；`unified` 同价同范围保留销售快照与版本只更新成本；8→12 暂停→确认补差→继续原任务、12→8 释放 4 再切回 12 复核预算、并发/重复/旧 pendingId 幂等及双库切线锁序契约测试均有永久测试与前端入口；详见 pending-test 条目。
- [x] P1-3 B2/B3/B4 验收缺口补强：素材精确回查与服务端规范资源身份幂等、注销/管理员删除统一事务顺序与提交后失败降级、未就绪资源稳定游标与共同 owner/quota 锁（详见 `docs/progress/pending-test.md` 对应 B2/B3/B4 条目）
- [x] C3 拆层执行计划报价冻结、认领交付与断线恢复（`docs/progress/pending-test.md`：拆层执行计划报价冻结、认领交付与断线恢复（C3））
- [x] D1 Agent 生命周期、跨轮上下文、事件恢复与普通业务独立性（`docs/progress/pending-test.md`：Agent 生命周期、跨轮上下文、事件恢复与普通业务独立性（D1））
- [x] D2 会话重命名、勾选批量删除与数据保留（`docs/progress/pending-test.md`：会话重命名、勾选批量删除与数据保留（D2））
- [x] D3 原生工具调用与逐调用参数纠偏（`docs/progress/pending-test.md`：原生工具调用与逐调用参数纠偏（D3））
- [x] E1 独立视频分析会话接口（`docs/progress/pending-test.md`：独立视频分析会话接口（E1））
- [x] E2 助手长视频分批分析、细节复查、预算与部分结果（`docs/progress/pending-test.md`：助手长视频分批分析、细节复查、预算与部分结果（E2））
- [x] E3 有效输入、媒体传输与视频工作台模式限制（`docs/progress/pending-test.md`：有效输入、媒体传输与视频工作台模式限制（E3））
- [x] F1 画布编辑删除、历史资源、任务交付保护与依赖重算（`docs/progress/pending-test.md`：画布编辑删除、历史资源、任务交付保护与依赖重算（F1））
- [x] F2 画布媒体版本待处理收敛修复与 7 天保留回收（见 `docs/progress/pending-test.md` 画布媒体版本登记、分支、配额与引用保护闭环（F2））：`promotePendingCanvasMediaVersionsTx` 改为 `(created_at,id)` 稳定游标全量分页、单页无进展继续、有界预算与重启续扫；画布软删除后媒体版本/计数器/无其他引用原件保留 7 天（从首次成功软删除 `deletedAt` 起算一次，重复删除/重启/物理清理不延长，到期前恢复取消），到期后 canvas 按引用清理版本/计数器/所属引用并由 storage 在共享 owner/quota 锁下复核其他画布/素材/任务/历史引用后仅对无引用原件登记现有删除 outbox；已补可控时钟、失败回滚、对象删除重试、并发回收/新增引用、配额释放与前端待处理/失败原因提示测试。
- [x] F3 支付、会员、兑换、调账与后台配置合同核对（含 P1-5 状态机/五单并发恢复准入、过期关单公平队列与 fencing、对账代次 fencing、会员读取 fail-closed、后台价格档/响应格式/币种合同与 HTTP 回读二次保存集成测试；详见 `docs/progress/pending-test.md`：支付、会员、兑换、调账与后台配置合同核对（F3））
- [x] G1 性能成本验证与低风险收敛（`docs/progress/pending-test.md`：性能成本验证与低风险收敛（G1））
- [x] G2 数据库基线预检、生产配置、Compose/Render/发布包与 CI 对齐（`docs/progress/pending-test.md`：数据库基线预检、生产配置、Compose/Render/发布包与 CI 对齐（G2））
- [x] G3 文档一致性核对、索引/命令/环境变量/链接/待测清单收口（`docs/progress/pending-test.md`：文档一致性核对与进度收口（G3））
- [x] G4 最终收口：文本正文旧同步回退硬切、独立视频分析入口核对与 Docker 主/runner 镜像构建及隔离 smoke（`docs/progress/pending-test.md`：最终收口：文本正文硬切与独立 Docker 实测（G4）；剩余外部环境验收见“待环境/人工确认”）
- [x] 验收缺口收口：G2 迁移预检真实元数据（SQLite/PostgreSQL 列类型/空值/默认值、索引列顺序/唯一性/部分索引谓词、复合主键与旧库只读拒绝保留数据）、G1 固定并发/多画布/素材/长会话多图确定性计数与重复样本基准、Docker/Compose/Render/发布包/CI 对齐与隔离 smoke（`docs/progress/pending-test.md`：验收缺口收口：G2 预检真实元数据、G1 重复样本基准与部署演练核对（当前版本））

## 待环境/人工确认

- [ ] 画布 Agent 固定交互区与 API/Codex 共用的 `ToolCall` 在 320/420/760px 侧栏、短屏、深浅主题、键盘/触控/减少动效及 79↔80↔81 行切换阅读锚点的人工与截图复核待执行（含展开请求/回执长文本、定位、历史撤销及切换会话）。

- [ ] 托管 CI 远程 `postgres-migration` / `e2e` / `docker-smoke` job 尚未触发（本机已执行等价 PostgreSQL 16、E2E、Docker 验证，Docker 实测见 `docs/progress/pending-test.md` 的「最终收口：文本正文硬切与独立 Docker 实测（G4）」）。
- [ ] 真实支付渠道（支付宝/微信沙箱）、真实对象存储（S3/TOS/OSS/COS/七牛）与真实 LLM/工作流上游凭据环境联调；验证支付通知并发/异常处理/对账分页与人工核对补扣/免除。
- [ ] 需要真实种子数据的浏览器 E2E 仍可在后续补充：切号持久化失败/导出、生成幂等重放、草稿 24h 跨端恢复、账单核查/批量审核真实数据页面（目前由单测/集成覆盖）。
- [ ] 生产真实切换/发版未执行，按计划需单独授权；不自动清库或重置浏览器。
- [ ] 画布本地优先同步 B1 的人工浏览器验收：离线改稿遇真实远删后恢复副本导出/另存为新画布、双标签并发合并与切号迟到回包场景（实现与自动化证据见 `docs/progress/pending-test.md`）。
- [ ] 画布素材身份与绑定 B2 的人工浏览器复核：素材库已有素材仅凭资源键重新打开画布后的绑定/不重复登记、签名刷新与拖动不换绑、临时预览不登记及切号后素材隔离（实现与自动化证据见 `docs/progress/pending-test.md`）。
- [ ] Agent 生命周期 D1 的人工浏览器/真实独立 runner 复核：取消失败保持待核对、>1 页过期等待在 PostgreSQL 多实例并发扫描、runner 离线与活动查询失败时的页面提示（自动化证据见 `docs/progress/pending-test.md` Agent 生命周期、跨轮上下文、事件恢复与普通业务独立性）。
- [ ] 会话管理 D2 的人工浏览器/真实 Codex 复核：行内重命名刷新/切画布/双窗口保存失败提示，批量删除部分失败与重试、删除当前会话切换/空白、真实 Codex 线程归档成功/失败及未决收费会话拒绝删除的实际 UI 提示（自动化证据见 `docs/progress/pending-test.md` 会话重命名、勾选批量删除与数据保留（D2））。
- [ ] 画布创作与拆层升级后续收口（见 `docs/progress/pending-test.md` 2.33）：背景修补本地像素算法与配方专门重调编辑 UI、节点内 30 条本地版本投影与服务端权威版本的进一步统一、工作台/工作流显式替换目标 UI、单层失败重试/价变暂停/依赖影响重算/冲突合并的真实浏览器 E2E，以及真实付费上游与人工窄屏/读屏验收。
- [ ] P0-3/P0-5/P0-6 隔离增强复核（见 `docs/progress/pending-test.md` 同名条目与顶部 Wave 0–7 条目）：外部首笔预算用户确认/收紧/失效交互的真实浏览器复核、反向时序与派发回执恢复在目标 PostgreSQL/多实例环境的复跑、真实上游付费联调；自动化与隔离 PostgreSQL 证据已记录。
- [ ] G2/G4 部署入口目标环境复核（见 `docs/progress/pending-test.md` 对应条目）：本机隔离已实测通过主镜像与 `agent-runner` 实际 `docker build`、生产缺失 `AGENT_*` fail-fast、迁移 `up/status`、`/readyz`、健康检查、`/metrics` 401/200、主镜像无 Node（运行阶段内置 FFmpeg）与真实 6 秒视频取帧（已清理）。仍待环境确认：Bridge 固定共享端口双向回连的真实 Agent 运行、Render 私有服务与内网回调、独立发布包构建与目标机 `start-agent-runner.sh` 首次 `npm ci`/跨进程 Agent 运行、托管 CI 远程 `docker-smoke`/`postgres-migration` job。

- [ ] A1 重启脚本与真实浏览器复核（见 `docs/progress/pending-test.md` 工程基线、边界检查与重启/CI 用例（A1））：在具备隔离 Redis/端口与构建产物的环境复跑 `bash scripts/agent-restart-e2e.sh`，并用真实浏览器确认版本弹窗/交互查询/未绑定字段不被空数组覆盖；托管 CI 远程 job 待流水线触发。
- [ ] E1/E2 真实 FFmpeg 与真实视觉上游复核（见 `docs/progress/pending-test.md` 独立视频分析会话接口（E1）、助手长视频分批分析、细节复查、预算与部分结果（E2）与「E1/E2/E3 真实 FFmpeg、容器与有效输入收口」）：真实 FFmpeg 解码、长视频末段观察、短区间原帧、静帧去重、复查合并、尾段失败、预算/取消/超时与独立 HTTP 流程已由自动化及主镜像真实视频 smoke 覆盖；仍待真实视觉模型上游、Codex 本地取帧回归与真实浏览器联调；独立 HTTP 契约已验收，无浏览器直连 UI 需求，如未来需要再接入前端入口。
- [ ] C1/C3 真实付费上游与真实 PostgreSQL 并发复核（见 `docs/progress/pending-test.md` 双定价、成本快照与多渠道切线（C1）、拆层执行计划报价冻结、认领交付与断线恢复（C3））：统一/渠道双策略真实账单端到端、拆层断线/锁定补写真实浏览器 E2E 与隔离 PG 并发认领/报价事务竞争。
- [ ] P0-4/C3 拆层重报价确认人工与浏览器复核（见 `docs/progress/pending-test.md` 拆层执行计划报价冻结、认领交付与断线恢复（C3））：真实 channels/billing/generation + SQLite 永久回归测试已固化 1.07/1.27 上限反例、免费/缺价/规划费错误/过期、并发认领、旧代次、取消与绑定竞争、伪造 taskId 与恢复补写；仍待人工与目标环境复核恢复活动计划时所需总额/差额提示与确认/取消交互、真实模型下架时已完成层恢复与剩余步骤暂停提示、隔离 PostgreSQL 并发事务竞争与真实付费上游/浏览器 E2E。

## 后续可选改进

- [ ] 独立视频分析接口前端入口（可选）：独立 HTTP 契约已验收，当前无浏览器直连 UI 需求（助手 UI 走服务端 `analyze_video` 工具，前端仅有 `enableVideoAnalysis` 配置）；如未来需要再接入 `web/src/features/canvas/services/api/canvas-video-analysis.ts`，避免新增无消费方的死导出模块。
- [ ] 支付异常若后续需要网关自动原路退款：扩展支付插件 RPC 协议（新增退款方法/签名/幂等与审计），不保留空接口。
- [ ] 协议离线文档资料（原 `internal/shared/protocol/docs` 因无引用已删除）如未来重新需要协议文档展示，恢复明确的文档 API/embed 与测试后再引入，避免“文件存在但无引用”。
- [ ] 随业务增长评估把 `prefix-uuid` ID 列宽统一策略固化为 schema 约定/测试（当前工作树已将 36 长度标识列放宽至 64 以适配 PostgreSQL）。

## 前序版本与已收口项（归档）

> 以下保留前序批次摘要；本轮 A1–G2 的最新状态以上方清单与 `docs/progress/pending-test.md` 为准。

- [x] 通用画布执行治理核心实现与验收已落地（见 `docs/progress/pending-test.md` 2.15）：等待调用自动续接、确定性检查点与长上下文、真实计费联合事务故障注入与竞争矩阵、停用/移除 Agent 业务栈验证、双标签与进程重启 E2E、文档/CI 同步。
- [x] 画布 API Agent 面板 assistant-ui 硬切迁移已完成（见 `docs/progress/pending-test.md` 2.20）：ExternalStoreRuntime、Streamdown、思考/工具/虚拟化、官方 ThinkingIndicator/StreamingText/MessageActions/RunActivity/ToolCall Elements、工具批准与工作/审批卡、欢迎建议、会话历史与权限胶囊接入；Codex 不依赖 API Runtime。
- [x] 画布媒体元数据契约、hover 入口、参考图尺寸与审核重试 Phase 1 收口已完成（见 `docs/progress/pending-test.md` 2.21）：共享字段与领域规范化/持久化/同步/历史往返、纯 previewContent 与文本生成入口、九宫格比例覆盖与结果尺寸回读、审核失败提示词指纹禁重试与批次失败子项重试。
- [x] 画布音频 Phase 2 已完成（见 `docs/progress/pending-test.md` 2.22）：Web Audio 波形抽样与缓存、单例音频/视频播放仲裁、波形播放器/裁剪试听统一通道、本机 Demucs/ONNX 人声与伴奏分离任务（进度/取消/重试/模型校验/双节点原子提交）、hover 入口与弹窗/任务卡；待真实 HTTPS 浏览器完成模型下载与真实分离效果人工验收。
- [x] 画布视频 Phase 3 已完成（见 `docs/progress/pending-test.md` 2.23）：视频时间点/多帧提取统一领域规划与单次事务派生、参考片段裁剪上传与待生成节点/连线、增强/深度能力校验与统一生成任务提交/失败恢复、字幕叠加与 SRT 下载、hover/右键入口与弹窗/任务状态组件；后端最小修正 providerOptions 协议命名空间与 videoEditOperation 能力校验；待真实浏览器与真实上游验收。
- [x] 画布图片 Phase 4 已完成（见 `docs/progress/pending-test.md` 2.24）：图内文字识图/编辑列表/图片 edit 新节点链路与能力禁用；完整图层分解领域规划/提取策略/结果组归并、单次 image-tools/Seedream 兼容任务、进度/取消/失败恢复与一次派生撤销，旧手动目标弹窗与解析已移除；待真实浏览器与真实上游付费验收。
- [x] 画布 Agent 七类上下文用量统计与恢复修复已完成（见 `docs/progress/pending-test.md` 2.25）：Generation 用量归一化与执行事实、Go 来源追踪/七类估算/预算/事件顺序与投影 v2、Pi 会话信号、前端严格解析与 ContextBreakdown 展示；硬切新契约，PostgreSQL 并发事件顺序与 Playwright Agent 流程已验证，待真实浏览器视觉/无障碍人工验收与计费口径复核。
- [x] Agent 统一等待交互与一次性作答硬切已完成（见 `docs/progress/pending-test.md` 2.26）：`present_choices` 仅接受 `fields/workVersion`，删除旧 `questions/choices` 事件与前端选择题链路；WorkForm/WaitingCall/审批状态分离；回答强制绑定 `waitingCallId` 同事务消费并恢复原 Run/Codex，广播移到事务提交后；API 与 Codex 共用权威 `work + actions` 交互面板，实时事件触发查询失效。
- [x] 画布 Agent 消息操作、滚动与 ToolApproval 协议硬切已完成（见 `docs/progress/pending-test.md` 2.27）：API 消息操作改走 ActionBarPrimitive 并按原消息精确重试、固定唯一交互区、Run 恢复投影与公开 ToolApproval 协议、小列表官方 Viewport/大列表虚拟化按 80 行切换并交接锚点；Codex 独立组合根共用业务命令与卡片；待真实浏览器多宽度/主题/键盘触控/减少动效与 79↔80↔81 锚点交接人工验收。
- [x] 画布 Agent 时序与交互区修复（见 `docs/progress/pending-test.md` 2.28）：API 连续事件与 Codex 回调共用活动时间线，快照只补事实；已处理回执进入消息历史，撤销复核原作用域、调用及审批版本。真实上游、Codex 本地桥接及多尺寸人工验收待复核。
- [x] 双定价与多渠道切线（C1）已完成（见 `docs/progress/pending-test.md` 双定价、成本快照与多渠道切线）：逻辑模型 `unified`/`channel` 双策略贯通管理端、目录、报价、预占、结算与供应商成本快照；未提交上游的备用线路切线在同一事务核对价格/授权上限/预占差额；待用户按真实环境复核与测试确认。
- [x] 三档权限、逐笔授权、轮次预算与并发建单（C2）已完成（见 `docs/progress/pending-test.md` 2.34）：唯一媒体授权入口与来源记录、零预算回审批、正数硬上限、轮次积分/任务数/视频秒数累计与校验、建单事务锁内复核及公开/受信上下文分离；待用户按真实环境复核与测试确认。
- [x] 助手长视频分批分析、细节复查、预算与部分结果（E2）已完成（见 `docs/progress/pending-test.md` 助手长视频分批分析、细节复查、预算与部分结果（E2）及「E1/E2/E3 真实 FFmpeg、容器与有效输入收口」）：canvas 视频来源（含仅 `storageKey`）与临时会话/取帧、Agent 应用层跨批全片覆盖/静帧去重时间映射/短区间原帧/合法 `reviews` 合并有限复查/视觉能力校验/轮次预算与原 `AgentTurnID`/`MaxCredits`/稳定批次幂等键/部分结果与停止原因/异常释放；真实 FFmpeg 解码与容器运行时已补齐，待真实视觉上游与浏览器环境复核。
- [x] 有效输入、媒体传输与视频工作台模式限制（E3）已完成（见 `docs/progress/pending-test.md` 有效输入、媒体传输与视频工作台模式限制（E3））：文本消息参考媒体单一组装与服务端协议化补全、视频工作台规范输入/交集限额/未参与引用草稿/有效时长报价、画布节点同源过滤与限额、跨端有效输入样例对齐；待真实浏览器与真实上游复核。
- [x] 原生工具调用、逐调用参数纠偏与 Codex 状态写入（D3）已完成（见 `docs/progress/pending-test.md` 原生工具调用与逐调用参数纠偏（D3））：只消费原生工具调用/事件、整步结构检查与零副作用拒绝、混合批次逐调用结构化回执（`callId/reason/taskSubmitted/field/issue/expected/parameters`）、回执持久化与校验回调/重启重放、连续 3 批有界纠偏、Codex 无 `steps` 状态更新与工具事实/`videoDuration`/视觉能力校验；待用户按真实环境复核与测试确认。
- [x] 画布编辑删除、增量历史资源、媒体替换、依赖重算与任务交付保护（F1）已完成（见 `docs/progress/pending-test.md` 画布编辑删除、历史资源、任务交付保护与依赖重算（F1））：键盘/菜单/组批次统一删除并返回实际集合清理 UI 与资源、配置提示词按作者分组撤销、历史超 50 步/清空未来栈/替换媒体/卸载资源复核、媒体替换残留清理与图片工具禁用原因生产接线、重试与重算准入分离及真实回执统计、统一节点引用契约与跨端样例（首尾帧/蒙版/音频/列表/图层/生成绑定/配音绑定/派生来源/分组批次/导演工程/提示词提及与溯源区分，服务端删除保护、前端历史保护与依赖分析共用）、上游新可用结果门控与真实执行器 + msw 任务/账单闭环、失败/取消/停止旧媒体快照恢复、文档锁值严格校验与顺序无关共同删除、已交付结果遇锁定/换源/删除保留回执不覆盖不重扣；待真实浏览器与真实上游复核。
- [x] 性能成本验证与低风险收敛（G1）已完成（见 `docs/progress/pending-test.md` 性能成本验证与低风险收敛（G1））：先 benchmark/计数后修改——租约续期按房间 15 秒合并广播、SQLite 移除 owner/画布行空更新并保留 immediate 串行、sync-status/访问校验/实时心跳改用轻量列投影、素材反向引用守卫保守预筛与零分配匹配、画布保存媒体引用单次 JSON 解析、音频波形 32 条 LRU 缓存与引用计数取消共享；`gofmt`/`go build`/定向 `go vet`/`go test`/关键 `-race`/前端 typecheck 与相关单测/边界检查通过，保留 5 秒续期心跳与同账号 owner 串行锁（原因记录在案）；待真实 PostgreSQL/浏览器人工复核。
