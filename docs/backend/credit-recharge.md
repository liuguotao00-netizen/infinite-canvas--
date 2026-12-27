# 算力充值、支付与对账

## 能力概览

- **余额**：个人三池（通用 / 图 / 视频）合计展示；持久化在 `credit_accounts` 与 `credit_ledger_entries`。余额读取错误必须显式返回，不得伪装为 0。
- **套餐**：管理后台「算力套餐」独立页，支持上架/下架与库存型商品原子预留（下单锁商品扣减 `stock_remaining`，关单/超时释放，履约成功转已售；不再按已支付订单重算库存）；会员卡不允许删除。
- **支付**：官方插件 **支付宝电脑网站支付**（`alipay-page-pay`，跳转收银台）与 **微信 Native**（`wechat-native`），异步通知入账；流水类型含 `payment_topup` 等。
- **用户**：`/recharge`（需登录）、`/account/billing`（算力明细 + 充值记录）。

## 配置（单一来源）

支付配置字段以 Go 支付插件配置规格及插件包 `manifest.Configuration.Fields` 为唯一来源：`internal/modules/payment/service/gateway/config_fields.go`（与插件包 `Descriptor` 由 `payment-plugins/contract_test.go` 对账），管理端表单直接按插件 manifest 声明字段渲染。管理后台「支付渠道」（`GET /api/admin/payment-providers`、`PUT /api/admin/payment-providers/:id/config`）保存前必须通过渠道 `ValidateConfig`，凭据加密存储于 `payment_provider_configs`，管理端读取只返回脱敏/存在标记；密钥留空保存表示沿用旧值。

字段统一如下（无兼容别名）：

1. **`siteOrigin`**（必填，url）：服务器公网地址（如 `https://canvas.example.com`，无尾斜杠），用于拼接支付异步通知地址（回调路由为 `/api/payments/notify/:providerId/:configId`）。旧字段名 `publicBaseUrl` 已删除。
2. **支付宝**（`alipay-page-pay`）：`siteOrigin`、`appId`、**`sellerId`（必填，支付宝商户 PID）**、`merchantPrivateKey`、`alipayPublicKey`、`gateway`（默认 `https://openapi.alipay.com/gateway.do`）、`sandbox`、`returnUrl`；通用 `settlementCurrency`、`methods`。`sellerId` 缺失会被配置校验拒绝。
3. **微信支付**（`wechat-native`）：`siteOrigin`、`appId`、`mchId`、`merchantSerialNo`、`merchantPrivateKey`、`apiV3Key`、`wechatPayPublicKeyId`、`wechatPayPublicKey`；通用 `settlementCurrency`、`methods`。
4. **插件动态表单与支付方式字段（含易支付 `payTypes`）**：管理端支付配置表单按插件 `manifest.Configuration.Fields` 动态渲染；`MethodsFromConfig` 优先读取插件 Descriptor 声明的 `MethodsField`（例如易支付的 `payTypes`），未声明时默认回落 `methods`，同时兼容 JSON 对象数组、字符串数组与逗号分隔字符串（如 `"alipay,wxpay,qqpay,usdt"`），自动匹配插件声明的支付方式目录。

- **插件版本不匹配**：配置快照记录的插件版本/摘要与当前加载插件不一致时，管理端支付渠道视图与已启用渠道列表返回 `requiresReconfigure=true`，提示「需要重新配置」并禁止直接用旧配置下单；重新保存配置后写入当前版本。
- **在途订单钉住版本**：订单创建时固化 `provider_id`/`plugin_id`/`plugin_version`/`provider_config_id`/`provider_config_version`/`config_version`。查单、关单、刷新收银台、对账补发、过期关单与异步通知回调均严格核对配置行版本与当前加载插件的 `plugin_id + plugin_version`，任一不一致返回 409 `conflict`，绝不静默切换到升级后的新插件履约旧订单（通过生命周期升级检查在旧版本未完成订单清空前阻止插件升级）；对账下载账单前同样要求最新配置快照与当前插件版本一致，否则提示管理员重新保存配置。
- 金额展示/换算统一整数分（`int64`）解析与格式化，拒绝非法小数与溢出；支付平台金额字段不做浮点运算。管理端充值商品售价按商品 `currency` 展示（`CNY` → `¥`、`USD` → `$`），不写死人民币符号。
- 在支付宝开放平台应用需开通 **电脑网站支付** / `alipay.trade.page.pay`（跳转收银台，checkout 为 redirect）。本仓已硬切为 `official-payment-alipay-page`，不再使用当面付 precreate。

## 支付通知与履约

- 通知入口 `POST|GET /api/payments/notify/:providerId/:configId`（`POST` 请求体上限 1 MiB，`GET` 限长提取 `RawQuery`）：校验签名、防重放时间窗与事件去重；回调同样核对订单钉住的 `provider_config` 版本、`plugin_id` 与 `plugin_version` 与当前插件完全一致，避免插件升级后静默切换履约逻辑。重复/乱序通知幂等处理。
- 履约使用事务与唯一引用键保证只入账一次；收银台刷新与通知并发到达时，若订单已被通知先履约（零行更新），刷新接口回查订单终态并返回成功/已入账结果，不返回错误。
- 渠道流水号 `provider_trade_no` 受部分唯一索引 `ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''` 物理约束：同一非空流水号最多入账一笔订单（锁内复核 + 唯一约束兜底并发），空流水号允许多笔未支付订单共存；两笔订单并发使用同一流水号时仅一笔成功发权益。
- 关单后收到真实支付（`closed_order_paid`）：在事务内幂等创建 **`payment_anomalies`** 一等记录并更新订单 `last_error/paid_at/provider_trade_no`，不再创建 `closed_paid_anomaly` 伪对账批次。

## 订单期限、活跃订单上限与查单队列

- **五单上限与统一状态机**：单用户活跃未支付订单上限为 5。新建下单入口（`CreatePaymentOrderWithProduct`）统计 `created/pending/closing/create_failed`（**`create_failed` 计入五单未支付上限**以封堵刷单；**仅当渠道/插件返回非临时业务拒绝（`ProviderError` 且 `!Temporary`）确认未建单时**才立即关单并返还库存，超时期限、进程异常、响应无效等 `Temporary=true` 错误或 `ctx` 取消可能已在上游建单，必须保留 `create_failed` 供查单/重试收敛，避免误关单）。恢复/刷新与幂等重放共用同一用户行锁事务规则：锁用户行后复核幂等、订单归属与合法状态转换（仅 `created/create_failed/pending` 可进入/保持 `pending`，终态幂等返回，`closing/closed` 拒绝）；既有 `create_failed` 订单重试激活为 `pending` 时，仅核对当前活跃收银台订单数（`created/pending/closing`，不含 `create_failed`）不超过 5（并发恢复与新建共享最后一个名额，其余 409 `conflict`），确保放行原单重试激活且同时活跃收银台不超过 5 单；已占用名额的活跃状态刷新不重复计数，幂等重放命中已有订单时不重复计入。条件更新写入 `pending` 且不触碰 `expires_at`；并发通知/关单先推进终态时回查真实状态幂等返回。
- **订单期限不可变与双期限复核**：`expires_at` 在下单时固化，刷新收银台不得重算或延长；`checkout_expires_at` 记录渠道收银台期限且不得晚于订单 `expires_at`（渠道返回更长期限时按订单期限截断，返回更短期限时采用渠道值）。幂等重放 `pending` 同时检查 `expires_at` 与较短 `checkout_expires_at`，任一过期均返回 400「订单已过期」且不返回已过期收银台；`create_failed` 走重新查单/收银台按订单期限校验。新建与刷新在调用渠道创建收银台前后都复核到期边界（等待期间订单过期或渠道返回已过期收银台均拒绝落库为 `pending`，新建失败转 `create_failed`，刷新保留原状态与原收银台）；已过期订单刷新返回 400「订单已过期」且不重新发起收银台，刷新绝不延长订单期限。
- **过期 worker 公平队列与恢复 fencing**：后台每 15 秒按公平队列认领到期未支付订单（`created/pending/create_failed`）或僵死超过 2 分钟的 `closing` 单：候选按 `updated_at/expires_at` 升序轮转，上次失败且仍在 2 分钟退避窗口内的订单（`last_error` 非空且 `updated_at` 在窗口内）暂时让出，保证前 32 笔失败时第 33 笔可被处理且不因固定队首饥饿；认领以 `(id, status, updated_at)` 条件更新为 `closing` 防止多 worker 重复认领。关单经钉住 runtime 查单→关单→复查；确认已支付则履约，渠道明确关单则 CAS 关闭并返还库存。认领记录携带原状态（`create_failed/pending/created`）与认领代次 `claim_updated_at`，失败恢复按 `(id, status=closing, updated_at=claim_updated_at)` 条件更新回原状态、写入 `last_error` 并刷新 `updated_at` 进入退避（`create_failed` 不误转 `pending`，旧执行者迟到/被接管后的恢复因代次不匹配被忽略）；僵死 `closing` 接管失败按 `pending` 恢复，重启后仍可继续收敛。
- **查单队列退避与公平**：`ListPaymentOrdersNeedingQuery` 覆盖 `created/pending/create_failed`，按 `last_queried_at`（统一 UTC RFC3339）最久未查优先轮转、30 秒节流；运行时版本不匹配、配置不可用、`ErrOrderNotFound` 等提前失败订单在查单前即记录查询时间，同样进入退避轮转，不会因 `last_queried_at` 为空长期占据队首阻塞其他订单。

## 会员履约与算力池

- **已付款按冻结快照履约与会员续期**：已付款会员订单严格按订单下单时冻结的快照字段（`membership_days`/`membership_group`/`credits_microcredits`）直接履约，**不再比对可变商品表的 `updated_at`**（避免商品改价或编辑阻断已付款用户发权益）；履约前仅校验目标用户组仍在数据库中存在，若目标用户组已被删除，则在同一事务幂等登记 `payment_anomalies`（`kind=membership_group_missing`）并保留支付流水与已支付时间待财务人工处理、绝不丢单。会员支付在履约事务内先锁用户行，再以已入账会员订单的 `membership_ends_at` 链尾计算本单起止窗口（未到期从链尾续接、已过期从支付时间起算）；并发两笔会员支付回调串行续期，窗口连续不重叠、总时长恰为两单之和。履约只更新 `users.membership_until`，不覆盖基础 `user_group`；到账算力按支付订单唯一引用只入账一次。
- **到期回落与 fail-closed**：有效会员以已入账会员订单 `[membership_starts_at, membership_ends_at)` 窗口为真相，有效期内返回会员组与到期时间；确认无活跃会员后回落为基础 `user_group`，不残留过期会员组。会员订单读取失败（数据库/存储故障）必须显式向上返回错误并 fail-closed，禁止静默回落基础组；`users` 生效用户组解析、渠道权限/计价面板、`billing` 会员状态与模型报价共享该错误传播，不降级为默认组倍率或基础权益。
- **算力池与兑换码**：管理员负向调账使用精确池扣减，目标池（通用/图片/视频）余额不足直接拒绝，绝不串扣其他池；账本记录目标池剩余额度，审计与扣减同事务回滚。兑换码兑换在单事务内先锁用户个人账户再锁卡密行，同一批次 `onePerUser` 并发仅成功一次、同一卡密跨用户并发仅成功一次，账户池增量与流水同事务提交。

## 对账

- 管理端 `POST /api/admin/payment-reconcile/trade-bill` 触发指定渠道/账期日账单对账：
  - 本地已入账订单按 `COALESCE(NULLIF(paid_at, ''), credited_at)` 对齐渠道账期日（跨午夜支付按 `paid_at` 归日），并以 `id` 游标按 **500 条/批**分批全量读取（无 200 笔硬限制），与渠道账单双向比对 missing/extra；`download_trade_bill` 日对账 RPC 输出上限放宽至 **32 MiB**、超时 **2 分钟**（普通支付 RPC 为 2 MiB / 30 秒），保障大账期日对账完整拉取且不 OOM。
  - 同一渠道同一账期日最多存在一个 `running` 批次（部分唯一索引 `idx_payment_reconciliation_running_unique` 兜底）；并发触发返回 409，超过 30 分钟的僵死 `running` 批次在开启新批次时标记为 `failed` 自动接管，历史批次与明细完整保留。完成/失败更新均以当前运行代次（`status=running` 且 `started_at` 匹配）条件更新 fencing：被接管或已被并发完成的旧执行者返回 409 `conflict`，不覆盖新终态、不写入陈旧明细。
  - 补发权益前使用订单钉住的配置/插件版本签名查单确认金额、币种、交易号，版本不一致记为 `credit_failed` 不静默换插件；下载渠道账单前要求最新配置与当前插件版本一致（`requiresReconfigure` 时拒绝对账）。
  - `GET /api/admin/payment-reconcile/runs` 分页查询批次；`GET /api/admin/payment-reconcile/:id/items?page=&pageSize=&result=` 返回真实 `total` 与当前页明细（默认 20、最大 100，删除 500 硬截断），每条明细包含持久化真实字段 `providerTradeNo`、`amountFen`、`currency`，与批次状态/统计一致。

## 支付异常（人工处理，不自动退款）

- 异常类型涵盖关单后收到真实支付（`closed_order_paid`）与已付款会员目标用户组被删（`membership_group_missing`），均在事务内幂等写入 `payment_anomalies` 一等表（唯一约束 `(order_id, kind)`），并同步上报 `mfncanvas_payment_anomalies_open` Prometheus 指标。
- 管理端接口：
  - `GET /api/admin/payment/anomalies`：按 `status`（`open`/`resolved`/`ignored`）、`providerId`、`orderId`、时间范围分页筛选。
  - `GET /api/admin/payment/anomalies/:id`：详情（含订单号、外部交易号、金额、状态、处理结果与备注）。
  - `POST /api/admin/payment/anomalies/:id/resolve`：仅允许 `open → resolved | ignored`，必须填写备注（`note`），可填 `resolution`（`manual_refund`/`waived`/`other`）与外部退款流水号（`externalRefundNo`）；处理走 CAS、幂等并写审计。
- **明确不实现网关自动原路退款**：现有支付插件没有退款 RPC 契约，异常仅登记人工退款结果/豁免结论；若后续需要自动原路退款，须扩展支付插件协议并单独审计。
- 已完成对账/关单退款的订单不会自动补扣或重复退款；若需补扣由管理员在账单人工复核入口显式操作（见 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md)）。

## 支付插件 RPC 运行时与安全边界

- **生产禁止通过 HTTP 上传可执行支付插件**：生产环境（及未显式开启 `PAYMENT_PLUGIN_DEV_BUILD=true` 时）严禁通过管理端 HTTP 上传含支付能力或可执行载荷的插件包（仅随镜像只读交付；HTTP 上传仅放行声明式协议 JSON 插件且禁止覆盖内置插件）。
- **可执行体平台白名单校验**：`RPCProvider` 的可执行文件路径在构造时解析并只读，并发调用无竞争；每次启动子进程前按宿主机平台严格校验二进制魔数与架构白名单（Linux 必须为匹配 GOARCH 的 **ELF64**、macOS 必须为 **Mach-O**、Windows 必须为 **PE**，拒绝跨平台二进制或脚本）；stdout/stderr 并发读取并受共享有界信号量（默认并发 16）、context deadline 与最大输出字节数限制（普通操作 2 MiB / 30s，日对账 `download_trade_bill` 32 MiB / 2m，超限终止子进程）。
- **临时故障区分（`Temporary`）**：RPC 错误通过 `ProviderError.Temporary` 区分临时基础设施/超时故障与非临时明确业务拒绝，确保下单超时等不确定场景保留 `create_failed` 供查单收敛，避免误关单。
- 生产环境默认禁止运行时 `go build` 支付插件二进制（仅显式开发开关 `PAYMENT_PLUGIN_DEV_BUILD=true` 允许），插件名严格匹配 `[a-z0-9-]+`。
- 支付插件必须注入统一出站 HTTP Client（`outbound`），nil client 触发内部契约 panic（测试覆盖）。

## 联调

1. 后台创建并上架套餐（库存型商品下单预留库存）。
2. 用户登录访问 `/recharge`，创建订单后跳转支付宝收银台（沙箱买家账号）。
3. 公网需可访问 `/api/payments/notify/:providerId/:configId`（由支付插件配置 `siteOrigin` 决定）；本地可用内网穿透。
4. 支付成功后检查算力余额、账单流水与管理端「充值订单」；模拟关单后支付时在管理端「支付异常」中核实并登记处理结果。

## 用户侧

- `/recharge`、`/account/billing` 需登录。
- API 返回「算力点不足」时，前端按顶层 `reason=insufficient_pool_credits` 判断（不解析 `msg`），提示并引导跳转充值页。
