import { apiGet, apiPatch } from "@/shared/api/client";

export type AgentProfileScope = "user" | "canvas";

export type AgentProfileLayer = {
    scope: AgentProfileScope;
    canvasId?: string;
    content: string;
    revision: number;
    hash?: string;
    updatedAt?: string;
};

export type AgentProfileView = {
    revision: string;
    hash: string;
    layers: AgentProfileLayer[];
};

export function agentProfileQueryKey(userId: string, canvasId?: string) {
    return ["agent-profile", userId, canvasId || ""] as const;
}

export function fetchAgentProfile(options: { canvasId?: string } = {}, signal?: AbortSignal) {
    const query = options.canvasId ? `?canvasId=${encodeURIComponent(options.canvasId)}` : "";
    return apiGet<AgentProfileView>(`/api/v1/agent/profile${query}`, undefined, signal);
}

export function saveAgentProfile(input: { scope: AgentProfileScope; canvasId?: string; content: string; expectedRevision: number }) {
    return apiPatch<AgentProfileView>("/api/v1/agent/profile", input);
}
