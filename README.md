# 没烦恼创作 (mfncanvas)

面向图片、视频、音频的 AI 创作工作台。把画布编排、AI 生成、参考图编辑、对话助手、提示词库和素材管理放在同一个界面里，适合连续迭代视觉方案。

## 核心功能

- 无限画布：多画布项目、节点拖拽缩放、连线、小地图、撤销重做、导入导出
- AI 创作：OpenAI 兼容接口的 Images API、Responses API、图生图、参考图编辑、流式接收、Base64 图片返回
- 生图工作台：多任务并发、历史结果合并、分类管理、失败详情、参考图缩略图、素材复用
- 创作工作流：公开/个人模板、变量表单、单图/多图系列工作流、参考图输入
- 提示词库：按案例整理图片提示词，支持分类同步
- 提示词与素材：提示词库、服务器素材库和“我的素材”可在生图、画布 AI 和工作流中复用
- 3D 导演台与全景图：在独立 3D 场景中布置角色、环境和机位，支持截图与镜头管理
- Agent：围绕选中节点和上游节点分析、规划并生成图片或视频，结果插回画布

## 技术栈

- 前端：Next.js、React、TypeScript、Tailwind CSS、Ant Design、Zustand、TanStack Query
- 后端：Go、Gin、GORM
- 存储：SQLite、本地 IndexedDB、S3 兼容对象存储、Cloudflare R2
- 部署：Docker

## 快速开始

复制并修改环境变量：

```bash
cp .env.example .env
```

本地开发运行（后端默认 8080，前端默认 3000）：

```bash
go run .

# 另开一个终端
cd web
pnpm install
pnpm dev
```

打开 `http://localhost:3000`。默认管理员账号在 `.env` 中配置，首次启动会自动创建。

Docker 部署：

```bash
docker compose up -d --build
```

运行后访问 `http://localhost:3000`。如需拉取提示词，进入 `http://localhost:3000/admin/prompts`。

## 环境变量

见 [.env.example](.env.example)，常用项：

- `ADMIN_USERNAME` / `ADMIN_PASSWORD`：首次启动创建的管理员账号
- `JWT_SECRET`：登录密钥，正式部署请修改
- `STORAGE_DRIVER` / `DATABASE_DSN`：数据库类型与连接串，默认 PostgreSQL
- `PORT`：后端监听端口，默认 8080

## 文档

- [功能介绍](docs/overview/features.md)
- [部署说明](docs/overview/docker.md)
- [画布节点操作手册](docs/canvas/canvas-node-manual.md)
- [画布快捷键](docs/canvas/canvas-shortcuts.md)
- [后端数据库说明](docs/backend/backend-database.md)
- [系统配置数据结构](docs/backend/system-settings.md)
- [接口响应约定](docs/backend/api-response.md)

## 目录结构

```text
.
├── cmd/server           # 后端入口
├── internal/            # Go 业务包（硬切自根目录）
├── config/              # 环境变量与配置
├── router/              # 路由注册
├── handler/             # HTTP 处理器
├── middleware/          # 中间件
├── service/             # 业务逻辑
├── repository/          # 数据访问
├── model/               # 数据模型
├── web/                 # Next.js 前端
├── canvas-agent/        # 本地 Agent 与 Codex 插件
├── docs/                # 项目文档
└── data/                # SQLite 数据库与日志
```
