import type {
    ApiCanvasAgentContextUsageState,
    CanvasAgentContextUsage,
    ContextUsageBreakdownEntry,
    ContextUsageCategoryKey,
} from "@/shared/types/canvas";

type ContextUsageSegment = {
    key?: ContextUsageCategoryKey | "codex" | "session";
    label: string;
    tokens: number;
    tint: string;
};

type CanvasAgentContextUsageDisplay = {
    mode: "none" | "model_input" | "session" | "codex" | "invalidated";
    tokens?: number;
    limit?: number;
    segments: ContextUsageSegment[];
    note?: string;
    statusText?: string;
};

/** 七类上下文的中文名称、色板与固定顺序唯一来源；Composer 与弹层共用。 */
export const CONTEXT_USAGE_CATEGORY_META: ReadonlyArray<{ key: ContextUsageCategoryKey; label: string; tint: string }> = [
    { key: "system_prompt", label: "系统提示词", tint: "bg-violet-500/70" },
    { key: "skills", label: "技能", tint: "bg-sky-500/70" },
    { key: "tools", label: "工具定义", tint: "bg-emerald-500/70" },
    { key: "conversation", label: "对话与工具结果", tint: "bg-amber-500/70" },
    { key: "canvas_context", label: "画布与引用素材", tint: "bg-blue-500/70" },
    { key: "memory", label: "长期记忆与偏好", tint: "bg-pink-500/70" },
    { key: "other", label: "其他", tint: "bg-muted-foreground/60" },
];

function segmentsFromBreakdown(breakdown: ContextUsageBreakdownEntry[] | undefined): ContextUsageSegment[] {
    if (!breakdown?.length) return [];
    const byKey = new Map(breakdown.map((entry) => [entry.key, entry.tokens]));
    return CONTEXT_USAGE_CATEGORY_META
        .map((meta) => ({ key: meta.key, label: meta.label, tokens: byKey.get(meta.key) ?? 0, tint: meta.tint }))
        .filter((segment) => segment.tokens > 0);
}

export function buildApiContextUsageDisplay(state?: ApiCanvasAgentContextUsageState): CanvasAgentContextUsageDisplay {
    const model = state?.modelInput;
    const session = state?.session;
    if (model?.payload.scope === "model_input") {
        const payload = model.payload;
        if (payload.state === "available") {
            const segments = segmentsFromBreakdown(payload.breakdown);
            const hasBreakdown = segments.length > 0;
            const note = payload.source === "provider_input"
                ? "总量为模型上报，分类为估算"
                : "分类为估算";
            return {
                mode: "model_input",
                tokens: payload.tokens,
                ...(payload.inputBudget !== undefined ? { limit: payload.inputBudget } : {}),
                segments,
                note,
                ...(!hasBreakdown ? { statusText: "分类暂不可用" } : {}),
            };
        }
        if (session?.payload.scope === "session" && session.payload.state === "available") {
            return buildSessionDisplay(session.payload.tokens, session.payload.contextWindow, "Pi 会话估算（模型输入等待重新统计）");
        }
        return { mode: "invalidated", segments: [], statusText: "等待重新统计" };
    }
    if (session?.payload.scope === "session") {
        if (session.payload.state === "available") {
            return buildSessionDisplay(session.payload.tokens, session.payload.contextWindow, "Pi 会话估算");
        }
        return { mode: "invalidated", segments: [], statusText: "等待重新统计" };
    }
    return { mode: "none", segments: [], statusText: "暂未获取用量" };
}

function buildSessionDisplay(tokens: number, contextWindow: number | undefined, note: string): CanvasAgentContextUsageDisplay {
    return {
        mode: "session",
        tokens,
        ...(contextWindow !== undefined ? { limit: contextWindow } : {}),
        segments: tokens > 0 ? [{ key: "session", label: "Pi 会话估算", tokens, tint: "bg-blue-500/70" }] : [],
        note,
    };
}

export function buildCodexContextUsageDisplay(usage?: CanvasAgentContextUsage): CanvasAgentContextUsageDisplay {
    if (!usage) return { mode: "none", segments: [], statusText: "暂未获取用量" };
    const window = typeof usage.contextWindow === "number" && Number.isFinite(usage.contextWindow) && usage.contextWindow > 0
        ? usage.contextWindow
        : undefined;
    return {
        mode: "codex",
        tokens: usage.tokens,
        ...(window !== undefined ? { limit: window } : {}),
        segments: usage.tokens > 0 ? [{ key: "codex", label: "当前会话", tokens: usage.tokens, tint: "bg-blue-500/70" }] : [],
        note: "当前会话总量",
    };
}

export function contextUsagePercent(display: CanvasAgentContextUsageDisplay): number | undefined {
    if (display.tokens === undefined || display.limit === undefined || display.limit <= 0) return undefined;
    const ratio = display.tokens / display.limit;
    return Math.min(100, Math.max(0, Math.round(ratio * 100)));
}
