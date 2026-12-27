/** 画布与画布 Agent 运行时常量（与纯类型定义 shared/types/* 分离）。 */

export const MAX_CANVAS_AGENT_SKILLS = 5;

export const CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS = [
    "system_prompt",
    "skills",
    "tools",
    "conversation",
    "canvas_context",
    "memory",
    "other",
] as const;
