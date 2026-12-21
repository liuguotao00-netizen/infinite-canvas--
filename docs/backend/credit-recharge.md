# 算力充值、支付与对账

## 能力概览

- **余额**：个人三池（通用 / 图 / 视频）合计展示；持久化在 `credit_accounts` 与 `credit_ledger_entries`。余额读取错误必须显式返回，不得伪装为 0。
- **套餐**：管理后台「算力套餐」独立页，支持上架/下架与库存型商品原子预留（下单锁商品扣减 `stock_remaining`，关单/超时释放，履约成功转已售；不再按已支付订单重算库存）；会员卡不允许删除。
- **支付**：官方插件 **支付宝电脑网站支付**（`alipay-page-pay`，跳转收银台）与 **微信 Native**（`wechat-native`），异步通知入账；流水类型含 `payment_topup` 等。
- **用户**：`/recharge`（需登录）、`/account/billing`（算力明细 + 充值记录）。

## 配置（单一来源）

支付配置字段以 Go 支付插件配置规格为唯一来源：`internal/modules/payment/service/gateway/config_fields.go`（与插件包 `Descriptor` 由 `payment-plugins/contract_test.go` 对账）。管理后台「支付渠道」（`GET /api/admin/payment-providers`、`PUT /api/admin/payment-providers/:id/config`）保存前必须通过渠道 `ValidateConfig`，凭据加密存储于 `payment_provider_configs`，管理端读取只返回脱敏/存在标记；密钥留空保存表示沿用旧值。

字段统一如下（无兼容别名）：

1. **`siteOrigin`**（必填，url）：服务器公网地址（如 `https://canvas.example.com`，无尾斜杠），用于拼接支付异步通知地址（回调路由为 `/api/payments/notify/:providerId/:configId`）。旧字段名 `publicBaseUrl` 已删除。
2. **支付宝**（`alipay-page-pay`）：`siteOrigin`、`appId`、**`sellerId`（必填，支付宝商户 PID）**、`merchantPrivateKey`、`alipayPublicKey`、`gateway`（默认 `https://openapi.alipay.com/gateway.do`）、`sandbox`、`returnUrl`；通用 `settlementCurrency`、`methods`。`sellerId` 缺失会被配置校验拒绝。
3. **微信支付**（`wechat-native`）：`siteOrigin`、`appId`、`mchId`、`merchantSerialNo`、`merchantPrivateKey`、`apiV3Key`、`wechatPayPublicKeyId`、`wechatPayPublicKey`；通用 `settlementCurrency`、`methods`。

- **插件版本不匹配**：配置快照记录的插件版本/摘要与当前加载插件不一致时，管理端支付渠道视图与已启用渠道列表返回 `requiresReconfigure=true`，提示「需要重新配置」并禁止直接用旧配置下单；重新保存配置后写入当前版本。
- 金额展示/换算统一整数分（`int64`）解析与格式化，拒绝非法小数与溢出；支付平台金额字段不做浮点运算。
- 在支付宝开放平台应用需开通 **电脑网站支付** / `alipay.trade.page.pay`（跳转收银台，checkout 为 redirect）。本仓已硬切为 `official-payment-alipay-page`，不再使用当面付 precreate。

## 支付通知与履约

- 通知入口 `POST /api/payments/notify/:providerId/:configId`：请求体上限 1 MiB（`http.MaxBytesReader`），校验签名、时间窗与事件去重；重复/乱序通知幂等处理。
- 履约使用事务与唯一引用键保证只入账一次；收银台刷新与通知并发到达时，若订单已被通知先履约（零行更新），刷新接口回查订单终态并返回成功/已入账结果，不返回错误。
- 渠道流水号 `provider_trade_no` 受部分唯一索引 `ux_payment_provider_trade_no (provider_trade_no) WHERE provider_trade_no <> ''` 物理约束：同一非空流水号最多入账一笔订单（锁内复核 + 唯一约束兜底并发），空流水号允许多笔未支付订单共存；两笔订单并发使用同一流水号时仅一笔成功发权益。
- 关单后收到真实支付（`closed_order_paid`）：在事务内幂等创建 **`payment_anomalies`** 一等记录并更新订单 `last_error/paid_at/provider_trade_no`，不再创建 `closed_paid_anomaly` 伪对账批次。

## 对账

- 管理端 `POST /api/admin/payment-reconcile/trade-bill` 触发指定渠道/账期日账单对账：
  - 本地已入账订单使用 `(credited_at, id)` 游标分页全量读取（无 200 笔硬限制），与渠道账单双向比对 missing/extra，数量级覆盖 1000+ 笔订单无漏检。
  - `GET /api/admin/payment-reconcile/runs` 分页查询批次；`GET /api/admin/payment-reconcile/:id/items?page=&pageSize=&result=` 返回真实 `total` 与当前页明细（默认 20、最大 100，删除 500 硬截断），与批次状态/统计一致。

## 支付异常（人工处理，不自动退款）

- 管理端接口：
  - `GET /api/admin/payment/anomalies`：按 `status`（`open`/`resolved`/`ignored`）、`providerId`、`orderId`、时间范围分页筛选。
  - `GET /api/admin/payment/anomalies/:id`：详情（含订单号、外部交易号、金额、状态、处理结果与备注）。
  - `POST /api/admin/payment/anomalies/:id/resolve`：仅允许 `open → resolved | ignored`，必须填写备注（`note`），可填 `resolution`（`manual_refund`/`waived`/`other`）与外部退款流水号（`externalRefundNo`）；处理走 CAS、幂等并写审计。
- **明确不实现网关自动原路退款**：现有支付插件没有退款 RPC 契约，异常仅登记人工退款结果/豁免结论；若后续需要自动原路退款，须扩展支付插件协议并单独审计。
- 已完成对账/关单退款的订单不会自动补扣或重复退款；若需补扣由管理员在账单人工复核入口显式操作（见 [ADR 0007](../adr/0007-task-delivery-billing-reconciliation.md)）。

## 支付插件 RPC 运行时

- `RPCProvider` 的可执行文件路径在构造时解析并只读，并发调用无竞争；stdout/stderr 并发读取，统一受 context deadline 与最大输出字节数限制（超限终止子进程）。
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
