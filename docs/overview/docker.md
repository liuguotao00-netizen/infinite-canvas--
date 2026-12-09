---
title: Docker 部署
description: 使用 Docker Compose 部署没烦恼创作
---

# Docker 部署

如果你希望在自己的机器或服务器上运行项目，可以直接使用 Docker Compose。

## 使用发布镜像

```bash
git clone <你的仓库地址>
cd mfncanvas
cp .env.example .env
docker compose up -d
```

启动后访问：

```text
http://localhost:3000
```

默认管理员账号：

```text
用户名：admin
密码：.env 中的 ADMIN_PASSWORD
```

## 本地构建镜像

如果需要基于当前源码构建镜像：

```bash
cp .env.example .env
docker compose -f docker-compose.local.yml up -d --build
```

## 数据目录

`docker-compose.yml` 默认启动 PostgreSQL，数据落在 `./data/postgres`；同时把本地 `./data` 挂载到容器内 `/app/data`，用于提示词数据、上传素材等。

Compose 会覆盖应用连接串为：

```text
STORAGE_DRIVER=postgres
DATABASE_DSN=postgres://postgres:postgres@postgres:5432/infinite_canvas?sslmode=disable
```

若改用 SQLite，需自行设置 `STORAGE_DRIVER=sqlite`，并建议使用绝对路径：

```text
DATABASE_DSN=/app/data/infinite-canvas.db
```
