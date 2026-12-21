---
title: 千问办公 QWAPP 测试
description: 没烦恼创作嵌入千问办公 Agent Dock 的联调与验收清单
---

# 千问办公 QWAPP 测试

## 环境

| 项 | 要求 |
|----|------|
| Go API | 仓库根目录，默认 `8080` |
| 生产站点 | `https://ai.meifannao.cn`（QWAPP iframe：`/?embed=1`） |
| 本地 Next | 仅改 `SITE_ORIGIN` 且 `frameDomains` 加上本机 origin 后联调：`http://127.0.0.1:3000`，勿用 `localhost` |
| QWAPP 包 | `qwapp/dist/com.meifannao.canvas-1.2.3.qwapp`（`npm run build` 后安装） |
| 千问办公 | `~/.qwenworkcn/qwapps-state/qwapp-enabled.flag` 已开时重启客户端 |

## 安装与桥接

- [ ] 应用 iframe 能打开站点顶栏；`embed=1` 且无右侧内置助手
- [ ] 顶栏进入 `/canvas` 并打开具体项目后，QWAPP View 状态为「画布已打开」
- [ ] 未打开画布时 Dock 调用只读/写工具返回「当前没有打开的画布」
- [ ] `get_canvas_summary` 在 30s 内成功，QWAPP 日志有 `Canvas tool finished`（`operation`: `get_canvas_summary`）
- [ ] `create_text_node` / `generate_image` 在超时时间内完成，日志有对应 `Canvas tool finished`（非仅 `get_generation_config`）

日志路径：`~/.qwenworkcn/app-data/com.meifannao.canvas/logs/`  
会话事件：`~/.qwenworkcn/app-data/com.meifannao.canvas/host/agent.db` → `agent_response_events`

## Agent Dock 工具

- [ ] 「读一下当前画布」→ `get_canvas_summary` 节点/连线摘要合理
- [ ] 「生成一个鹈鹕骑车」类空画布文生图：`generate_image` 只需 `prompt`（`sourceNodeIds` 可省略）
- [ ] `edit_image` 无图片来源时快速失败，不挂死
- [ ] `query_canvas_nodes` 传 `limit` 不误报「不支持参数」

## 自动生成媒体

- [ ] `get_generation_config` 返回 `autoGenerateMedia`（项目 `agentConfig`，默认多为 `false`）
- [ ] **关**：`generate_image` 成功但 `submitted: false`，节点 `idle`，画布可手动点生成
- [ ] **开**（独立站助手面板改开关并保存项目，或项目已存 `autoGenerateMedia: true`）：`generate_image` 后 `submitted: true` 且任务开始

embed 下无助手面板时，自动提交依赖项目已保存配置；验收时先确认开关状态再判断生图预期。

## 独立站回归

- [ ] 浏览器直接打开画布（无 `embed=1`）：右侧助手与 Codex 仍可用
- [ ] 画布 Agent 与 Dock 工具不互相抢占同一套 UI（embed 关助手）

## 已知风险（修桥后复测）

- 工具队列曾「只 dequeue 一次」导致 iframe 未就绪时永久超时 → 现应支持轮询重投
- Host `runtime.tool.invoke timed out` 多为站点未回 `mfn/canvas-result`，与模型配置无关时先查桥与是否停在 `/canvas/[id]`

## 快速命令

```bash
# web
cd web && pnpm dev

# qwapp
cd qwapp && npm ci --ignore-scripts --no-audit --no-fund && npm run build
```

构建 SHA 以 `npm run build` 终端输出为准；重装 `.qwapp` 后需重启千问办公。
