# 算力充值与支付宝

## 能力概览

- **CreditLot**：按套餐有效期分桶，消费时先到期先扣，永久桶最后。
- **套餐**：管理后台「算力套餐」独立页，仅支持上架/下架，不提供删除。
- **支付**：支付宝当面付预下单（扫码），异步通知入账；流水类型 `recharge_package` / `recharge_bonus`。
- **用户**：`/recharge`（需登录）、`/account/billing`（算力明细 + 充值记录）。

## 配置

系统设置 → **支付设置**：

1. **站点对外 URL**（HTTPS，无尾斜杠），用于 `https://{siteOrigin}/api/payment/alipay/notify`。
2. 支付宝 AppId、应用私钥、支付宝公钥；沙箱开关与线上一致切换 `sandbox`。

在支付宝开放平台应用需开通 **当面付** / `alipay.trade.precreate`。

## 联调

1. 后台创建并上架套餐。
2. 用户登录访问 `/recharge`，创建订单后扫码（沙箱买家账号）。
3. 公网需可访问 notify；本地可用内网穿透。
4. 支付成功后检查算力余额、账单流水与管理端「充值订单」。

## 用户侧

- `/recharge`、`/account/billing` 需登录。
- API 返回「算力点不足」时，前端会提示并引导跳转充值页。