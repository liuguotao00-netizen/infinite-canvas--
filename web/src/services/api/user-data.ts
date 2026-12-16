import type { CanvasProject } from "@/app/(user)/canvas/stores/use-canvas-store";
import type { CanvasConnection, CanvasNodeData } from "@/app/(user)/canvas/types";
import type { Asset } from "@/stores/use-asset-store";
import { ApiError, apiDelete, apiGet, apiPatch, apiPost, apiPut, compactApiParams } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";

export type AssetRevision = { id: string; updatedAt: string };

export type RemoteUserDataSnapshot = {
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

export type RemoteAssetPage = {
    assets: Asset[];
    kindCounts: Record<string, number>;
    categoryCounts: Record<string, number>;
    folderCounts: Record<string, number>;
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
};

export type CanvasEditProof = { nodeId: string; sessionId: string; token: string };
export type CanvasEditLease = { nodeId: string; sessionId: string; expiresAt: string; token?: string };
export type CanvasAgentActivity = { runId: string; status: string; cleanupPending: boolean };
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
              | "showImageInfo"
              | "sidePanel"
              | "agentPanel"
              | "autoTitlePending"
              | "pendingAgentRequest";
          value: unknown;
          beforeValue: unknown;
      };

export type CanvasOperationsRequest = {
    mutationId: string;
    baseRevision?: number;
    operations: CanvasOperation[];
    editProofs?: CanvasEditProof[];
};

export type CanvasOperationsResult = {
    revision: number;
    mutationId?: string;
    project: CanvasProject & { revision: number };
    replayed?: boolean;
};

function requireToken() {
    const token = useUserStore.getState().token;
    if (!token) throw new ApiError("请先登录", 401);
    return token;
}

export async function getRemoteUserDataSnapshot(token?: string) {
    return apiGet<RemoteUserDataSnapshot>("/api/v1/user-data/snapshot", undefined, token || requireToken());
}

export async function getCanvasSyncStatus(canvasId: string, signal?: AbortSignal) {
    return apiGet<CanvasSyncStatus>(
        `/api/v1/canvas/projects/${encodeURIComponent(canvasId)}/sync-status`,
        undefined,
        requireToken(),
        signal,
    );
}

export async function changeCanvasEditLease(canvasId: string, proof: CanvasEditProof, action: "acquire" | "renew" | "release") {
    return apiPost<{ serverTime: string; lease?: CanvasEditLease; token?: string; released?: boolean }>(
        `/api/v1/canvas/projects/${encodeURIComponent(canvasId)}/edit-lease`,
        { ...proof, action },
        requireToken(),
    );
}

export async function applyRemoteCanvasOperations(canvasId: string, body: CanvasOperationsRequest) {
    return apiPost<CanvasOperationsResult>(
        `/api/v1/canvas/projects/${encodeURIComponent(canvasId)}/operations`,
        body,
        requireToken(),
    );
}

export function listRemoteAssetsPage(options: { page: number; pageSize: number; kind?: string; category?: string; folderId?: string; uncategorized?: boolean; status?: string; query?: string; signal?: AbortSignal }, token?: string) {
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
        token || requireToken(),
        options.signal,
    );
}

export function listAssetFolders(token?: string) {
    return apiGet<{ folders: AssetFolder[] }>("/api/v1/asset-folders", undefined, token || requireToken());
}

export function createAssetFolder(name: string, token?: string) {
    return apiPost<{ folder: AssetFolder }>("/api/v1/asset-folders", { name }, token || requireToken());
}

export function updateAssetFolder(id: string, name: string, token?: string) {
    return apiPatch<{ folder: AssetFolder }>(`/api/v1/asset-folders/${encodeURIComponent(id)}`, { name }, token || requireToken());
}

export function deleteAssetFolder(id: string, token?: string) {
    return apiDelete<{ id: string }>(`/api/v1/asset-folders/${encodeURIComponent(id)}`, token || requireToken());
}

export function moveRemoteAssetsToFolder(assetIds: string[], folderId = "", token?: string) {
    return apiPatch<{ assetIds: string[]; folderId: string }>("/api/v1/assets/folder", { assetIds, folderId }, token || requireToken());
}

export function upsertRemoteAsset(asset: Asset, token?: string) {
    return apiPut<{ asset: { id: string } }>(`/api/v1/assets/${encodeURIComponent(asset.id)}`, { asset }, token || requireToken());
}

export function getRemoteAssetsByIds(ids: string[], token?: string) {
    return apiPost<{ assets: Asset[] }>("/api/v1/assets/batch", { ids }, token || requireToken());
}

export function deleteRemoteAssets(ids: string[], token?: string) {
    return apiPost<{ ids: string[] }>("/api/v1/assets/batch-delete", { ids }, token || requireToken());
}
