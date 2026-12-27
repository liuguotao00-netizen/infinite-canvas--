import { apiDelete, apiGet, apiPost, type ApiParams } from "@/shared/api/client";
import type { CanvasGenerationInputSnapshot, CanvasMediaVersionCandidate, CanvasMediaVersionGeneration, CanvasMediaVersionMedia } from "@/shared/types/canvas";

type CanvasMediaVersionReceipt = {
    taskId?: string;
    deliveryId?: string;
    outputIndex?: number;
    resourceId?: string;
    assetId?: string;
    billingOrderId?: string;
};

export type CanvasMediaVersionApiRecord = {
    id: string;
    nodeId: string;
    number: number;
    parentVersionId?: string;
    source: "generate" | "upload";
    createdAt: string;
    media: CanvasMediaVersionMedia;
    candidates?: CanvasMediaVersionCandidate[];
    generation?: CanvasMediaVersionGeneration;
    inputSnapshot?: CanvasGenerationInputSnapshot;
    receipt?: CanvasMediaVersionReceipt;
};

type CanvasMediaVersionPage = {
    items: CanvasMediaVersionApiRecord[];
    total: number;
    page: number;
    pageSize: number;
    hasMore: boolean;
};

type RegisterCanvasMediaVersionInput = {
    id?: string;
    nodeId: string;
    parentVersionId?: string;
    source: "generate" | "upload";
    media: CanvasMediaVersionMedia;
    candidates?: CanvasMediaVersionCandidate[];
    generation?: CanvasMediaVersionGeneration;
    inputSnapshot?: CanvasGenerationInputSnapshot;
    receipt?: CanvasMediaVersionReceipt;
    dedupKey?: string;
};

/** 分页读取画布域持久版本（按版本号倒序），用于超过节点内展示上限后的历史回看。 */
export async function listCanvasMediaVersions(canvasId: string, nodeId: string, page: number, pageSize: number, signal?: AbortSignal) {
    const params: ApiParams = { nodeId, page, pageSize };
    return apiGet<CanvasMediaVersionPage>(`/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/versions`, params, signal);
}

/** 登记不可变版本或分支；同去重键幂等返回原版本。 */
export async function registerCanvasMediaVersion(canvasId: string, input: RegisterCanvasMediaVersionInput, signal?: AbortSignal) {
    return apiPost<CanvasMediaVersionApiRecord>(`/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/versions`, input, signal);
}

/** 删除非当前、无子分支的历史版本；不回收资源文件。 */
export async function deleteCanvasMediaVersion(canvasId: string, versionId: string, signal?: AbortSignal) {
    return apiDelete<{ deleted: boolean }>(`/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/versions/${encodeURIComponent(versionId)}`, signal);
}
