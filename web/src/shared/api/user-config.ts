import type { CreativeWorkflowRecord } from "@/shared/types/workflow";
export type { CreativeWorkflowRecord } from "@/shared/types/workflow";
import type { WorkflowCatalog } from "@/shared/lib/workflow-catalog";
import { apiDelete, apiGet, apiPost } from "@/shared/api/client";
import type { AiConfig } from "@/shared/lib/model-config-pure";

type UserConfigPayload = {
    modelConfig?: Partial<AiConfig>;
    syncCapabilities?: {
        userData?: boolean;
        workflows?: boolean;
    };
};

export async function fetchUserConfig() {
    return apiGet<UserConfigPayload>("/api/v1/user-config");
}

export type UserStorageUsage = {
    file: {
        used: number;
        base: number;
        granted: number;
        total: number;
        unlimited?: boolean;
        overLimit?: boolean;
        readOnly?: boolean;
        overLimitSince?: string;
        readOnlyAt?: string;
    };
    daily: { used: number; limit: number };
    structured: {
        used: number;
        limit: number;
        canvasCount: number;
        canvasLimit: number;
        assetCount: number;
        assetLimit: number;
    };
    task: { bytes: number; bytesLimit: number; count: number; countLimit: number };
    membership?: {
        active: boolean;
        baseGroup: string;
        effectiveGroup: string;
        endsAt: string;
        badgeLabel: string;
        badgeStyle: string;
    };
    credits?: Record<string, number>;
    recycleBinRetentionDays?: number;
};

export async function fetchUserStorageUsage() {
    return apiGet<UserStorageUsage>("/api/v1/storage/usage", undefined);
}

export async function syncUserModelConfig(config: AiConfig) {
    return apiPost<UserConfigPayload>("/api/v1/user-config/model", { config });
}



export async function fetchPublicWorkflows<T>(catalog: Extract<WorkflowCatalog, "official" | "community">) {
    return apiGet<Array<CreativeWorkflowRecord<T>>>("/api/workflows", { catalog });
}

export async function fetchUserWorkflows<T>(catalog: WorkflowCatalog = "personal") {
    return apiGet<Array<CreativeWorkflowRecord<T>>>("/api/v1/workflows", { catalog });
}

export async function saveUserWorkflow<T>(workflow: CreativeWorkflowRecord<T>) {
    return apiPost<CreativeWorkflowRecord<T>>("/api/v1/workflows", workflow);
}

export async function forkUserWorkflow<T>(id: string) {
    return apiPost<CreativeWorkflowRecord<T>>(`/api/v1/workflows/${encodeURIComponent(id)}/fork`, {});
}

export async function submitUserWorkflow<T>(id: string) {
    return apiPost<CreativeWorkflowRecord<T>>(`/api/v1/workflows/${encodeURIComponent(id)}/submit`, {});
}

export async function deleteUserWorkflow(id: string) {
    return apiDelete<boolean>(`/api/v1/workflows/${encodeURIComponent(id)}`);
}

export type WorkflowAgentDraftResponse<T = unknown> = {
    draft?: T;
    warnings: string[];
    model: string;
    draftId?: string;
    status?: string;
    completedAt?: string;
    expiresAt?: string;
    billingStatus?: string;
};

export type WorkflowAgentDraftSummary = {
    draftId: string;
    status: string;
    model?: string;
    prompt?: string;
    completedAt?: string;
    expiresAt?: string;
    createdAt: string;
};

export async function draftUserWorkflow<T>(
    payload: {
        prompt: string;
        model?: string;
        channelId?: string;
        protocol?: string;
        references?: string[];
        idempotencyKey: string;
    },
) {
    return apiPost<WorkflowAgentDraftResponse<T>>("/api/v1/workflows/agent-draft", payload);
}

export async function fetchWorkflowAgentDrafts() {
    return apiGet<{ items: WorkflowAgentDraftSummary[] }>("/api/v1/workflows/agent-drafts");
}

export async function fetchWorkflowAgentDraft<T>(id: string) {
    return apiGet<WorkflowAgentDraftResponse<T>>(`/api/v1/workflows/agent-drafts/${encodeURIComponent(id)}`);
}