// 管理端系统渠道单条 CRUD 与自定义分组排序 API（彻底替代旧 settings/channels 全量覆写）。
import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from "@/shared/api/client";
import type { CapabilitySpec } from "@/shared/api/logical-models";
import type { VideoDraftCapability } from "@/shared/types/model-contracts";
import type { SaveAdminChannelModelBody } from "./channel-models";
import type { AdminModelChannel, AdminReferenceMediaTransport, ChannelAPIFormat } from "./types/settings";

export type AdminChannelsListPayload = {
    channels: AdminModelChannel[];
};

export type AdminChannelCreateInput = {
    name: string;
    apiFormat: ChannelAPIFormat;
    baseUrl: string;
    apiKey?: string;
    keySelectionMode?: string;
    uploadApiKey?: string;
    timeout?: number;
    enabled?: boolean;
    remark?: string;
    bridgeId?: string;
    mediaTransport?: AdminReferenceMediaTransport;
    sortOrder?: number;
};

export type AdminChannelUpdateInput = {
    expectedUpdatedAt: string;
    name?: string;
    apiFormat?: ChannelAPIFormat;
    baseUrl?: string;
    apiKey?: string;
    clearApiKey?: boolean;
    keySelectionMode?: string;
    uploadApiKey?: string;
    clearUploadApiKey?: boolean;
    timeout?: number;
    enabled?: boolean;
    remark?: string;
    bridgeId?: string;
    mediaTransport?: AdminReferenceMediaTransport;
    sortOrder?: number;
};

export type AdminChannelExportItem = {
    name: string;
    apiFormat: ChannelAPIFormat | string;
    baseUrl: string;
    timeout: number;
    enabled: boolean;
    remark?: string;
    bridgeId?: string;
    mediaTransport?: AdminReferenceMediaTransport;
    sortOrder: number;
    models: SaveAdminChannelModelBody[];
};

export type AdminChannelExportPayload = {
    format: string;
    version: number;
    exportedAt: string;
    channels: AdminChannelExportItem[];
};

export type AdminChannelImportResult = {
    createdChannels: string[];
    updatedChannels: string[];
    savedModels: number;
    warnings?: string[];
    errors: string[];
};

export type LogicalCapabilityPreviewRouteInput = {
    channelModelId: string;
    enabled: boolean;
    priority: number;
    weight: number;
};

export type LogicalCapabilityPreviewRoute = {
    channelModelId: string;
    channelId?: string;
    modelKey?: string;
    displayName?: string;
    enabled: boolean;
    available: boolean;
    billingReady?: boolean;
    broken?: boolean;
    brokenReason?: string;
    capabilitySpec?: CapabilitySpec;
};

export type LogicalCapabilityPreviewRequest = {
    capability: CapabilitySpec["capability"];
    pricePolicy?: string;
    billingMode?: string;
    routes: LogicalCapabilityPreviewRouteInput[];
};

export type LogicalCapabilityPreviewResponse = {
    capability: CapabilitySpec["capability"];
    union: CapabilitySpec;
    intersection: CapabilitySpec;
    activeRouteCount: number;
    totalRouteCount: number;
    routeSpecs: LogicalCapabilityPreviewRoute[];
    warnings?: string[];
    videoDraft?: VideoDraftCapability;
};

export type AdminComfyBridgeSummary = {
    id: string;
    name: string;
    online: boolean;
    enabled: boolean;
    lastSeenAt?: string;
    /** 心跳上报能力快照（含 comfyOnline 表示本机 ComfyUI HTTP 服务是否就绪）。 */
    capabilities?: {
        comfyOnline?: boolean;
        [key: string]: unknown;
    };
};

type AdminComfyBridgeInspectInput = {
    bridgeId: string;
    workflowId?: string;
    workflowJson?: Record<string, unknown>;
    capability?: string;
};

type AdminComfyBridgeInspectResult = {
    workflowJson?: Record<string, unknown>;
    workflowGraph?: Record<string, unknown>;
    fields?: Array<Record<string, unknown>>;
};

type AdminRunningHubInspectInput = {
    channel: {
        id?: string;
        name?: string;
        baseUrl?: string;
        apiKey?: string;
        apiFormat?: string;
    };
    input: {
        baseUrl?: string;
        apiKey?: string;
        kind?: string;
        workflowId: string;
        title?: string;
        capability?: string;
    };
};

type AdminRunningHubInspectResult = {
    kind?: string;
    workflowId?: string;
    title?: string;
    capability?: string;
    workflowJson?: Record<string, unknown>;
    fields?: Array<Record<string, unknown>>;
};

export type AdminComfyBridgeRegistration = {
    bridge: AdminComfyBridgeSummary;
    token: string;
};

export type AdminModelGroupOrderConfig = {
    modelGroupOrder: string[];
    displayGroupOrder: string[];
};

/** GET /api/admin/channels：列出全部未软删系统渠道（脱敏 apiKey，附带 hasApiKey/updatedAt/bridgeId）。 */
export async function listAdminChannels(signal?: AbortSignal) {
    return apiGet<AdminChannelsListPayload>("/api/admin/channels", undefined, signal);
}

/** POST /api/admin/channels：单条新建系统渠道。 */
export async function createAdminChannel(input: AdminChannelCreateInput) {
    return apiPost<AdminModelChannel>("/api/admin/channels", input);
}

/** PATCH /api/admin/channels/:id：基于 expectedUpdatedAt 乐观锁单条更新系统渠道。 */
export async function updateAdminChannel(id: string, input: AdminChannelUpdateInput) {
    return apiPatch<AdminModelChannel>(`/api/admin/channels/${encodeURIComponent(id)}`, input);
}

/** DELETE /api/admin/channels/:id：单条软删渠道并清空加密密钥与本渠道下模型。 */
export async function deleteAdminChannel(id: string) {
    return apiDelete<{ deleted: boolean }>(`/api/admin/channels/${encodeURIComponent(id)}`);
}

/** POST /api/admin/channels/:id/duplicate：深拷贝系统渠道及旗下模型与价档配置（不复制敏感密钥）。 */
export async function duplicateAdminChannel(id: string) {
    return apiPost<AdminModelChannel>(`/api/admin/channels/${encodeURIComponent(id)}/duplicate`, {});
}

/** POST /api/admin/channels/export：无密钥导出系统渠道 JSON。 */
export async function exportAdminChannels(channelIds?: string[]) {
    return apiPost<AdminChannelExportPayload>("/api/admin/channels/export", channelIds?.length ? { channelIds } : {});
}

/** POST /api/admin/channels/import：安全增量导入无密钥渠道 JSON（不删除未提及渠道）。 */
export async function importAdminChannels(payload: AdminChannelExportPayload) {
    return apiPost<AdminChannelImportResult>("/api/admin/channels/import", payload);
}

/** GET /api/admin/channels/model-group-order：读取后台与前台分组排序配置。 */
export async function fetchAdminModelGroupOrder(signal?: AbortSignal) {
    return apiGet<AdminModelGroupOrderConfig>("/api/admin/channels/model-group-order", undefined, signal);
}

/** PUT /api/admin/channels/model-group-order：保存后台分组排序。 */
export async function saveAdminModelGroupOrder(order: string[]) {
    return apiPut<AdminModelGroupOrderConfig>("/api/admin/channels/model-group-order", { order });
}

/** PUT /api/admin/channels/display-group-order：保存前台选模器一级目录排序。 */
export async function saveAdminDisplayGroupOrder(order: string[]) {
    return apiPut<AdminModelGroupOrderConfig>("/api/admin/channels/display-group-order", { order });
}

/** POST /api/admin/logical-models/capability-preview：由后端单源计算逻辑模型能力并集/交集边界与失效线路诊断。 */
export async function previewAdminLogicalModelCapability(req: LogicalCapabilityPreviewRequest, signal?: AbortSignal) {
    return apiPost<LogicalCapabilityPreviewResponse>("/api/admin/logical-models/capability-preview", req, signal);
}

/** GET /api/admin/comfy-bridges：列出系统 Comfy Bridge 列表。 */
export async function listAdminComfyBridges(signal?: AbortSignal) {
    return apiGet<AdminComfyBridgeSummary[]>("/api/admin/comfy-bridges", undefined, signal);
}

/** POST /api/admin/comfy-bridges：注册新的系统 Comfy Bridge 并返回一次性连接 Token。 */
export async function registerAdminComfyBridge(name: string) {
    return apiPost<AdminComfyBridgeRegistration>("/api/admin/comfy-bridges", { name });
}

/** DELETE /api/admin/comfy-bridges/:id：删除系统 Comfy Bridge。 */
export async function deleteAdminComfyBridge(id: string) {
    return apiDelete<{ deleted: boolean }>(`/api/admin/comfy-bridges/${encodeURIComponent(id)}`);
}

/** POST /api/admin/comfy-bridges/inspect：通过系统 Comfy Bridge 探查并解析工作流合同与字段。 */
export async function inspectAdminComfyBridge(input: AdminComfyBridgeInspectInput) {
    return apiPost<AdminComfyBridgeInspectResult>("/api/admin/comfy-bridges/inspect", input);
}

/** POST /api/admin/workflow-providers/runninghub/inspect：管理端探查 RunningHub 工作流/应用字段。 */
export async function inspectAdminRunningHub(payload: AdminRunningHubInspectInput) {
    return apiPost<AdminRunningHubInspectResult>("/api/admin/workflow-providers/runninghub/inspect", payload);
}
