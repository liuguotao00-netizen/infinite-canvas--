import { apiGet, apiPatch, apiPost, apiPut } from "@/shared/api/client";

export type AgentMemoryMode = "auto" | "review" | "off";
export type AgentMemorySection = "user" | "notes";

export type AgentMemoryEntry = {
    id: string;
    section: AgentMemorySection;
    text: string;
    source?: string;
    originRunId?: string;
    createdAt?: string;
    updatedAt?: string;
};

export type AgentMemoryDocument = {
    entries: AgentMemoryEntry[];
    revision: number;
    hash?: string;
    charCount: number;
    capacity: number;
    mode: AgentMemoryMode;
    pendingCount: number;
    updatedAt?: string;
};

export type AgentMemoryEntryInput = {
    id?: string;
    section: AgentMemorySection;
    text: string;
};

export type AgentMemoryChange = {
    kind: "add" | "replace" | "remove" | string;
    id: string;
    section: AgentMemorySection | string;
    before?: string;
    after?: string;
};

export type AgentMemoryRevision = {
    id: string;
    baseRevision: number;
    revision: number;
    actor: "agent" | "user" | "restore" | string;
    runId?: string;
    status: "applied" | "pending" | "rejected" | string;
    summary?: string;
    changes: AgentMemoryChange[];
    createdAt: string;
    decidedAt?: string;
    restoredAt?: string;
    canUndo: boolean;
};

export const AGENT_MEMORY_SECTION_LABELS: Record<string, string> = {
    user: "关于用户",
    notes: "工作笔记",
};

export const AGENT_MEMORY_MODE_LABELS: Record<AgentMemoryMode, string> = {
    auto: "自动记忆",
    review: "写入前确认",
    off: "关闭记忆",
};

export function agentMemoryQueryKey(userId: string) {
    return ["agent-memory", userId] as const;
}

export function agentMemoryRevisionsQueryKey(userId: string, status?: string) {
    return ["agent-memory", userId, "revisions", status || "all"] as const;
}

export function fetchAgentMemory(signal?: AbortSignal) {
    return apiGet<AgentMemoryDocument>("/api/v1/agent/memory", undefined, signal);
}

export function saveAgentMemory(payload: { expectedRevision: number; entries: AgentMemoryEntryInput[] }) {
    return apiPut<AgentMemoryDocument>("/api/v1/agent/memory", payload);
}

export function updateAgentMemoryMode(mode: AgentMemoryMode) {
    return apiPatch<AgentMemoryDocument>("/api/v1/agent/memory/settings", { mode });
}

export function fetchAgentMemoryRevisions(params?: { status?: string; limit?: number }, signal?: AbortSignal) {
    const query = new URLSearchParams();
    if (params?.status) query.set("status", params.status);
    if (params?.limit) query.set("limit", String(params.limit));
    const suffix = query.toString() ? `?${query.toString()}` : "";
    return apiGet<{ revisions: AgentMemoryRevision[] }>(`/api/v1/agent/memory/revisions${suffix}`, undefined, signal);
}

export function undoAgentMemoryRevision(revisionId: string) {
    return apiPost<AgentMemoryDocument>(`/api/v1/agent/memory/revisions/${encodeURIComponent(revisionId)}/undo`, {});
}

export function decideAgentMemoryRevision(revisionId: string, decision: "approve" | "reject") {
    return apiPost<AgentMemoryDocument>(`/api/v1/agent/memory/revisions/${encodeURIComponent(revisionId)}/decide`, { decision });
}
