import type { WorkflowCatalog, WorkflowPublishStatus } from "@/lib/workflow-catalog";
import { apiDelete, apiGet, apiPost } from "@/services/api/request";
import type { AiConfig } from "@/stores/use-config-store";
import type { WorkflowChannelData } from "@/lib/workflow-channel";
import type { ChannelTranslation } from "@/lib/channel-parameter-translation";

export type UserConfigPayload = {
    modelConfig?: Partial<AiConfig> & { workflowChannels?: WorkflowChannelData[]; channelTranslations?: ChannelTranslation[] };
    assetData?: unknown;
    syncCapabilities?: {
        userData?: boolean;
        workflows?: boolean;
        assets?: boolean;
    };
};

export async function fetchUserConfig(token: string) {
    return apiGet<UserConfigPayload>("/api/v1/user-config", undefined, token);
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
};

export async function fetchUserStorageUsage(token: string) {
    return apiGet<UserStorageUsage>("/api/v1/storage/usage", undefined, token);
}

export type UserAssetRow = {
    id: string;
    kind: string;
    title: string;
    coverUrl?: string;
    category?: string;
    tags?: string[];
    payload: string;
    createdAt: string;
    updatedAt: string;
};

export async function fetchUserAssets(token: string, pageSize = 2000) {
    return apiGet<{ items: UserAssetRow[]; total: number }>("/api/v1/assets", { pageSize }, token);
}

export async function saveUserAssetRow(token: string, body: {
    id?: string;
    kind: string;
    title: string;
    coverUrl?: string;
    category?: string;
    tags?: string[];
    payload: unknown;
}) {
    let payload: unknown = body.payload;
    if (typeof payload === "string") {
        try {
            payload = JSON.parse(payload);
        } catch {
            payload = { raw: payload };
        }
    }
    return apiPost<UserAssetRow>("/api/v1/assets", { ...body, payload }, token);
}

export async function deleteUserAssetRows(token: string, ids: string[]) {
    return apiPost<{ deleted: boolean }>("/api/v1/assets/delete", { ids }, token);
}

export async function syncUserModelConfig(token: string, config: AiConfig, workflowChannels?: WorkflowChannelData[], channelTranslations?: ChannelTranslation[]) {
    return apiPost<UserConfigPayload>("/api/v1/user-config/model", { config: { ...config, ...(workflowChannels === undefined ? {} : { workflowChannels }), ...(channelTranslations === undefined ? {} : { channelTranslations }) } }, token);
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