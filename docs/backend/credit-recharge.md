# 算力充值与支付宝

## 能力概览

- **余额**：个人三池（通用 / 图 / 视频）合计展示；持久化在 `credit_accounts` 与 `credit_ledger_entries`。
- **套餐**：管理后台「算力套餐」独立页，仅支持上架/下架，不提供删除。
- **支付**：官方插件 **支付宝电脑网站支付**（`alipay-page-pay`，跳转收银台），异步通知入账；流水类型含 `payment_topup` 等。
- **用户**：`/recharge`（需登录）、`/account/billing`（算力明细 + 充值记录）。

## 配置

系统设置 → **支付设置**：

1. **站点对外 URL**（HTTPS，无尾斜杠），用于 `https://{siteOrigin}/api/payment/alipay/notify`。
2. 支付宝 AppId、应用私钥、支付宝公钥；沙箱开关与线上一致切换 `sandbox`。

在支付宝开放平台应用需开通 **电脑网站支付** / `alipay.trade.page.pay`（跳转收银台，checkout 为 redirect）。本仓已硬切为 `official-payment-alipay-page`，不再使用当面付 precreate。

## 联调

1. 后台创建并上架套餐。
2. 用户登录访问 `/recharge`，创建订单后跳转支付宝收银台（沙箱买家账号）。
3. 公网需可访问 notify；本地可用内网穿透。
4. 支付成功后检查算力余额、账单流水与管理端「充值订单」。

## 用户侧

- `/recharge`、`/account/billing` 需登录。
- API 返回「算力点不足」时，前端会提示并引导跳转充值页。