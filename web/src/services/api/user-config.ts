import type { WorkflowCatalog, WorkflowPublishStatus } from "@/lib/workflow-catalog";
import { apiDelete, apiGet, apiPost } from "@/services/api/request";
import { stripDeprecatedAiConfigFields, type AiConfig } from "@/lib/model-config-pure";

export type UserConfigPayload = {
    modelConfig?: Partial<AiConfig>;
    syncCapabilities?: {
        userData?: boolean;
        workflows?: boolean;
    };
};

export async function fetchUserConfig(token: string) {
    const payload = await apiGet<UserConfigPayload>("/api/v1/user-config", undefined, token);
    if (payload.modelConfig) payload.modelConfig = stripDeprecatedAiConfigFields({ ...payload.modelConfig } as Partial<AiConfig> & Record<string, unknown>) as Partial<AiConfig>;
    return payload;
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

export async function fetchUserStorageUsage(token: string) {
    return apiGet<UserStorageUsage>("/api/v1/storage/usage", undefined, token);
}

export async function syncUserModelConfig(token: string, config: AiConfig) {
    return apiPost<UserConfigPayload>("/api/v1/user-config/model", { config: stripDeprecatedAiConfigFields({ ...config } as AiConfig & Record<string, unknown>) as AiConfig }, token);
}


export type CreativeWorkflowRecord<T = unknown> = {
    id: string;
    ownerUserId?: string;
    ownerDisplayName?: string;
    catalog?: WorkflowCatalog;
    publishStatus?: WorkflowPublishStatus;
    publishNote?: string;
    submittedAt?: string;
    reviewedAt?: string;
    publishedWorkflowId?: string;
    sourceWorkflowId?: string;
    sourcePersonalWorkflowId?: string;
    enabled?: boolean;
    sort?: number;
    name: string;
    category: string;
    description: string;
    data: T;
    createdAt: string;
    updatedAt: string;
    lastRunAt?: string;
    editable: boolean;
};

export async function fetchPublicWorkflows<T>(catalog: Extract<WorkflowCatalog, "official" | "community">) {
    return apiGet<Array<CreativeWorkflowRecord<T>>>("/api/workflows", { catalog });
}

export async function fetchUserWorkflows<T>(token: string, catalog: WorkflowCatalog = "personal") {
    return apiGet<Array<CreativeWorkflowRecord<T>>>("/api/v1/workflows", { catalog }, token);
}

export async function saveUserWorkflow<T>(token: string, workflow: CreativeWorkflowRecord<T>) {
    return apiPost<CreativeWorkflowRecord<T>>("/api/v1/workflows", workflow, token);
}

export async function forkUserWorkflow<T>(token: string, id: string) {
    return apiPost<CreativeWorkflowRecord<T>>(`/api/v1/workflows/${encodeURIComponent(id)}/fork`, {}, token);
}

export async function submitUserWorkflow<T>(token: string, id: string) {
    return apiPost<CreativeWorkflowRecord<T>>(`/api/v1/workflows/${encodeURIComponent(id)}/submit`, {}, token);
}

export async function deleteUserWorkflow(token: string, id: string) {
    return apiDelete<boolean>(`/api/v1/workflows/${encodeURIComponent(id)}`, token);
}

export type WorkflowAgentDraftResponse<T = unknown> = {
    draft: T;
    warnings: string[];
    model: string;
};

export async function draftUserWorkflow<T>(
    token: string,
    payload: {
        prompt: string;
        model?: string;
        channelId?: string;
        channelMode?: "remote" | "local";
        protocol?: string;
        baseUrl?: string;
        apiKey?: string;
        references?: string[];
    },
) {
    return apiPost<WorkflowAgentDraftResponse<T>>("/api/v1/workflows/agent-draft", payload, token);
}