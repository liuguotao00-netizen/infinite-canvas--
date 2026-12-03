# 没烦恼创作 · 千问专用前端（副本）

与仓库 `web/` **相互独立**：`web/` 继续服务独立站；本目录专给千问办公 Host **直开**（Portal Relay / Direct），**不**再嵌进 QWAPP iframe。

## 本机

```bash
# 依赖（首次）
cd web-qwen && pnpm install

# 开发（127.0.0.1:3001）
pnpm dev
```

千问客户端登记见 `../scripts/qwen-local/local-h5.json`，启动：

```bash
../scripts/qwen-local/start-qwen-local.sh
```

入口：`http://127.0.0.1:3000` 已改为 **`http://127.0.0.1:3001/qwen-portal`**。

## 与 `web/` 的关系

| 目录 | 用途 |
|------|------|
| `web/` | 独立站 / 原产品前端 |
| `web-qwen/` | 千问集成前端副本（可单独改免登、MCP、CSP） |

需要同步上游改动时，按文件选择性合并，勿直接覆盖 `.env.local`。
