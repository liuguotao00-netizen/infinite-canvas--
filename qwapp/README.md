# QWAPP 占位包

千问**业务前端在 `../web-qwen/`**，由 Host 直开 Portal，**不在本包 iframe 嵌套**。

本包仅保留应用 ID / 图标等安装占位；完整画布请：

```bash
cd ../web-qwen && pnpm dev
../scripts/qwen-local/start-qwen-local.sh
# 客户端打开 http://127.0.0.1:3001/qwen-portal
```

```bash
npm install && npm run build
```
