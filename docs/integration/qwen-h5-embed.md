# 千问办公集成（双前端，不嵌套）

## 原则

| 目录 | 用途 |
|------|------|
| `web/` | **独立站**前端（原产品，端口 3000） |
| `web-qwen/` | **千问专用**前端副本（Host 直开，端口 3001） |
| `qwapp/` | 安装包占位（**不再** iframe 嵌远程页） |

千问侧按官方 H5 方式：`--standard-web-app-config` 登记后，客户端**直接打开** `web-qwen` 的 Portal URL（见 Kit `web-sdk-demo/README.md`），不做 QWAPP 套壳嵌套。

## 本机联调

```bash
# 后端（共用）
cd /Users/macmini/Desktop/开源/infinite-canvas--
go run .

# 千问前端副本
cd web-qwen && pnpm install && pnpm dev   # http://127.0.0.1:3001

# （可选）独立站仍用 web/
# cd web && pnpm dev                     # http://127.0.0.1:3000

# 登记并启动千问
./scripts/qwen-local/start-qwen-local.sh
```

入口（客户端内打开）：`http://127.0.0.1:3001/qwen-portal`  
登记：[`scripts/qwen-local/local-h5.json`](../../scripts/qwen-local/local-h5.json)

## 线上

部署 **`web-qwen` 构建产物**（或同构配置）到千问入口域名后：

| 角色 | URL |
|------|-----|
| Portal | `https://ai.meifannao.cn/qwen-portal` |
| 业务画布 | `https://ai.meifannao.cn/canvas` |

构建时设 `NEXT_PUBLIC_QWEN_PORTAL_ORIGIN=https://ai.meifannao.cn`。开放平台登记同一 Portal。

独立站继续用 `web/` 原流水线，互不覆盖。

## 算力 / MCP

- `web-qwen` 内 `qw.registerTool` 注册 `canvas.*`
- 单价在开放平台控制台配置
- 千问免登用户跳过自有积分扣减

## 免登

业务页：`qw.connect({ portalOrigin })` → `qw.auth.getAuthorizationCode` → `POST /api/auth/qwen/exchange`（见[开放平台文档](https://docs.open.qwenwork.cn/zh/qwen-apps/authorization)）。

## CSP

`web-qwen` 的 `frame-ancestors` 允许千问宿主。可用 `QWEN_FRAME_ANCESTORS` 追加。
