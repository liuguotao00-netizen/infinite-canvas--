# ADR 0010：Agent 完整记忆的子域边界与分层

## 背景

API 服务端 Agent 需要长期记忆（关于用户 / 工作笔记）、分层长期偏好（用户 / 画布）、历史工作回忆与记忆工具。记忆与 Agent Run、上下文快照、工具条件、消息注入强绑定，但又不应该把存储、HTTP、模型网关和业务规则混到一个包里。

## 决策

- 记忆作为 Agent 模块内的独立子域，不新增顶层业务模块：
  - `agent/model`：记忆/Profile/RunContext 的数据库持久化表实体（`AgentMemoryDocument`、`AgentMemoryRevision`、`AgentProfile`、`AgentRunContext`，带 `gorm:` tag，禁止被其他业务模块导入）。
  - `agent/dto`：记忆/Profile/RunContext 纯契约 API DTO、`MemoryToolPort` 窄接口（零 `gorm:` tag）。
  - `agent/service`：纯领域规则（校验、容量、操作、去重、越权/泄露过滤、快照格式化、Profile 合并）；不依赖 GORM、HTTP 或编排。
  - `agent/repository`：只做 GORM 持久化与事务内查询；不依赖 application/service/handler/tools。
  - `agent/application/memory`：记忆用例服务（文档/修订/审批/撤销、Profile、历史检索、冻结快照、Admin 只读视图）；不得导入父级 `agent/application`、tools、handler、runtime。
  - `agent/application`：唯一编排层，负责 Run 创建时冻结上下文、绑定不可变 `RunLeaseFence` 的 fenced 事务、画布归属校验、工具端口适配与记忆事件映射。
  - `agent/application/tools`：通过 `dto.MemoryToolPort` 调用记忆能力，不直接访问 repository/application。
  - `agent/handler`：只做鉴权主体读取、DTO 编解码与错误映射。
- 模型网关不查询记忆表，只读取已冻结的 `AgentRunContext`，由纯格式化逻辑插入临时数据消息；这些消息不写入 Pi session，也不进入系统提示稳定前缀。
- 记忆写入的领域事务由 `application/memory` 负责；Run 工具结果与 `memory_updated` 事件由父级 fenced 事务写入。run+callId 幂等确保恢复重试不重复写入。
- 前端通过 `shared/api` 与 `shared/components/agent-memory` 复用记忆编辑/偏好编辑器；账户中心、画布与后台页面只组合 shared 组件，避免 feature 互相导入。

## 约束与验证

- `internal/archtest/agent_memory_architecture_test.go` 与 `model_boundary_test.go` 断言上述包依赖方向、禁止反向依赖、禁止跨模块导入 `model/` 与禁止 `dto/` 含 `gorm:` tag。
- 记忆/Profile 属于用户数据：所有用例按登录用户隔离；后台只读用例在应用层校验管理员角色；日志和指标不记录记忆正文。
- 账号注销清理记忆、Profile 与 RunContext；删除画布清理画布级 `agent_profiles` 与对应 RunContext；会话删除清理对应 RunContext，但长期记忆与用户级 Profile 只在用户主动编辑/清空时变化。
