import type { CanvasProject } from "@/shared/types/canvas";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import { ApiError, apiDelete, apiGet, apiPatch, apiPost, apiPut, compactApiParams, parseApiEnvelope, requestResponse } from "@/shared/api/client";

type AssetRevision = { id: string; updatedAt: string };

type RemoteUserDataSnapshot = {
    projects: CanvasProject[];
    assetRevisions?: AssetRevision[];
};

export type AssetFolder = {
    id: string;
    name: string;
    position: number;
    createdAt: string;
    updatedAt: string;
};

type RemoteAssetPage = {
    assets: Asset[];
    kindCounts: Record<string, number>;
    categoryCounts: Record<string, number>;
    folderCounts: Record<string, number>;
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
};

export type CanvasLibrarySummary = Pick<CanvasProject, "id" | "title" | "revision" | "createdAt" | "updatedAt"> & {
    nodeCount: number;
    thumbnailUrl?: string;
    previewNodes: CanvasProject["nodes"];
};

type CanvasLibraryPage = {
    projects: CanvasLibrarySummary[];
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
};

export type CanvasEditProof = { nodeId: string; sessionId: string; token: string };
type CanvasEditLease = { nodeId: string; sessionId: string; expiresAt: string; token?: string };
type CanvasAgentActivity = { runId: string; status: string; cleanupPending: boolean };
export type CanvasSyncStatus = {
    revision: number;
    exists?: boolean;
    serverTime: string;
    leases: CanvasEditLease[];
    agent?: CanvasAgentActivity | null;
};

export type CanvasOperation =
    | { type: "replace"; project: CanvasProject }
    | { type: "create_canvas"; id: string; patch?: Record<string, unknown> }
    | { type: "create_node"; node: CanvasNodeData }
    | { type: "patch_node"; id: string; patch: Record<string, unknown>; before?: Record<string, unknown> }
    | { type: "remove_node"; id: string; expected?: CanvasNodeData }
    | { type: "create_connection"; connection: CanvasConnection }
    | { type: "update_connection"; id: string; connection: CanvasConnection; expected: CanvasConnection }
    | { type: "remove_connection"; id: string; expected?: CanvasConnection }
    | {
          type: "set_field";
          field:
              | "title"
              | "chatSessions"
              | "activeChatId"
              | "agentConfig"
              | "backgroundMode"
              | "connectionStyle"
              | "showImageInfo"
              | "sidePanel"
              | "agentPanel"
              | "autoTitlePending"
              | "pendingAgentRequest"
              | "viewport";
          value: unknown;
          beforeValue: unknown;
      };

export type CanvasOperationsRequest = {
    mutationId: string;
    /** 客户端本次操作基于的画布版本；服务端必须与当前 revision 一致。 */
    baseRevision?: number;
    operations: CanvasOperation[];
    editProofs?: CanvasEditProof[];
};

export type CanvasOperationsResult = {
    revision: number;
    mutationId?: string;
    updatedAt?: string;
    createdAt?: string;
    project?: CanvasProject & { revision: number };
    merged?: boolean;
    repaired?: boolean;
    replayed?: boolean;
};

function normalizeRemoteCanvasProject(project: CanvasProject): CanvasProject {
    if (project.chatSessions === undefined) return { ...project, chatSessions: [] };
    if (!Array.isArray(project.chatSessions)) throw new Error("画布会话数据格式无效，请重新读取或修复画布");
    return project;
}

export async function getRemoteUserDataSnapshot() {
    return apiGet<RemoteUserDataSnapshot>("/api/v1/user-data/snapshot");
}

export async function getCanvasSyncStatus(canvasId: string, signal?: AbortSignal) {
    return apiGet<CanvasSyncStatus>(`/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/sync-status`, undefined, signal);
}

export async function changeCanvasEditLease(canvasId: string, proof: CanvasEditProof, action: "acquire" | "renew" | "release") {
    return apiPost<{ serverTime: string; lease?: CanvasEditLease; token?: string; released?: boolean }>(
        `/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/edit-lease`,
        { ...proof, action },
    );
}

export async function applyRemoteCanvasOperations(canvasId: string, body: CanvasOperationsRequest) {
    return apiPatch<CanvasOperationsResult>(`/api/v1/canvas-projects/${encodeURIComponent(canvasId)}/operations`, body);
}

export function listRemoteCanvasProjectsPage(options: { page: number; pageSize: number; query?: string; sort?: string; signal?: AbortSignal }) {
    return apiGet<CanvasLibraryPage>(
        "/api/v1/canvas-projects",
        compactApiParams({ page: options.page, pageSize: options.pageSize, q: options.query, sort: options.sort }),
        options.signal,
    );
}

export async function getRemoteCanvasProject(id: string, knownProject?: CanvasProject) {
    const url = `/api/v1/canvas-projects/${encodeURIComponent(id)}`;
    // Cookie 会话由 requestResponse 自动携带；仅保留条件请求 ETag。
    const headers: Record<string, string> = {};
    if (knownProject && knownProject.id === id && Number.isSafeInteger(knownProject.revision)) {
        headers["If-None-Match"] = `W/"canvas-${knownProject.revision}"`;
    }
    const response = await requestResponse(url, { headers, timeoutMs: 15_000 });
    if (response.status === 304 && knownProject) {
        return { project: normalizeRemoteCanvasProject(knownProject), notModified: true };
    }
    const payload = await parseApiEnvelope<{ project?: CanvasProject }>(response);
    if (!payload?.project) throw new ApiError("读取画布失败", response.status || 400);
    return { project: normalizeRemoteCanvasProject(payload.project), notModified: false };
}


/**
 * 重命名远端画布：对接后端 `PATCH /api/v1/canvas-projects/:id`（body: { title }，需 Cookie 会话 + CSRF），
 * 后端返回 `{ project: CanvasProject }` 最新投影（RenameCanvasProject 已落库并推进 revision）。
 */
export async function renameRemoteCanvasProject(id: string, title: string) {
    const nextTitle = title.trim();
    if (!nextTitle) throw new ApiError("画布名称不能为空", 400);
    const result = await apiPatch<{ project?: CanvasProject }>(`/api/v1/canvas-projects/${encodeURIComponent(id)}`, { title: nextTitle });
    if (!result?.project) throw new ApiError("重命名画布失败", 400);
    return normalizeRemoteCanvasProject(result.project);
}


export function listRemoteAssetsPage(options: { page: number; pageSize: number; kind?: string; category?: string; folderId?: string; uncategorized?: boolean; status?: string; query?: string; signal?: AbortSignal }) {
    return apiGet<RemoteAssetPage>(
        "/api/v1/assets",
        compactApiParams({
            page: options.page,
            pageSize: options.pageSize,
            kind: options.kind,
            category: options.category,
            folderId: options.folderId,
            uncategorized: options.uncategorized ? 1 : undefined,
            status: options.status,
            q: options.query,
        }),
        options.signal,
    );
}

export function listAssetFolders() {
    return apiGet<{ folders: AssetFolder[] }>("/api/v1/asset-folders");
}

export function createAssetFolder(name: string) {
    return apiPost<{ folder: AssetFolder }>("/api/v1/asset-folders", { name });
}

export function updateAssetFolder(id: string, name: string) {
    return apiPatch<{ folder: AssetFolder }>(`/api/v1/asset-folders/${encodeURIComponent(id)}`, { name });
}

export function deleteAssetFolder(id: string) {
    return apiDelete<{ id: string }>(`/api/v1/asset-folders/${encodeURIComponent(id)}`);
}

export function upsertRemoteAsset(asset: Asset) {
    return apiPut<{ asset: { id: string } }>(`/api/v1/assets/${encodeURIComponent(asset.id)}`, { asset });
}

export function getRemoteAssetsByIds(ids: string[]) {
    return apiPost<{ assets: Asset[] }>("/api/v1/assets/batch", { ids });
}

export function getRemoteAssetsByResourceKeys(resourceKeys: string[]) {
    return apiPost<{ assets: Asset[] }>("/api/v1/assets/by-resource-keys", { resourceKeys });
}

export function deleteRemoteAssets(ids: string[], options?: { purge?: boolean }) {
    return apiPost<{ ids: string[] }>("/api/v1/assets/batch-delete", {
        ids,
        ...(options?.purge ? { purge: true } : {}),
    });
}
