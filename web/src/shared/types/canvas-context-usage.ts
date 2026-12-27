import type { CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS } from "@/shared/constant/canvas";

export type ContextUsageCategoryKey = (typeof CANVAS_AGENT_CONTEXT_USAGE_CATEGORY_KEYS)[number];

export type ContextUsageBreakdownEntry = {
    key: ContextUsageCategoryKey;
    tokens: number;
};

export type ModelInputContextUsageAvailable = {
    schemaVersion: 1;
    scope: "model_input";
    state: "available";
    source: "gateway_estimate" | "provider_input";
    step: number;
    attempt: number;
    tokens: number;
    contextWindow?: number;
    maxOutputTokens?: number;
    inputBudget?: number;
    breakdown?: ContextUsageBreakdownEntry[];
};

export type ModelInputContextUsageInvalidated = {
    schemaVersion: 1;
    scope: "model_input";
    state: "invalidated";
    step: number;
    attempt: number;
    reason: "compacted" | "retry" | "route_changed" | "cancelled" | "submission_failed";
};

export type SessionContextUsageAvailable = {
    schemaVersion: 1;
    scope: "session";
    state: "available";
    source: "pi_estimate";
    tokens: number;
    contextWindow?: number;
};

export type SessionContextUsageInvalidated = {
    schemaVersion: 1;
    scope: "session";
    state: "invalidated";
    reason: "compacted" | "cancelled";
};

export type ContextUsagePayload =
    | ModelInputContextUsageAvailable
    | ModelInputContextUsageInvalidated
    | SessionContextUsageAvailable
    | SessionContextUsageInvalidated;

export type ModelInputContextUsage = ModelInputContextUsageAvailable | ModelInputContextUsageInvalidated;
export type SessionContextUsage = SessionContextUsageAvailable | SessionContextUsageInvalidated;

export type StoredContextUsageRecord<T extends ContextUsagePayload = ContextUsagePayload> = {
    sequence: number;
    payload: T;
};

export type ApiCanvasAgentContextUsageState = {
    modelInput?: StoredContextUsageRecord<ModelInputContextUsage>;
    session?: StoredContextUsageRecord<SessionContextUsage>;
};

/** Codex 本地线程总量（独立链路，不走双范围契约）。 */
export type CanvasAgentContextUsage = { tokens: number; contextWindow?: number | null; threadId?: string };
