import type { Asset } from "@/shared/types/asset";
import type { CanvasProject } from "@/shared/types/canvas";
import type {
    CanvasEditProof,
    CanvasOperationsRequest,
    CanvasOperationsResult,
    CanvasSyncStatus,
} from "@/shared/api/user-data";

export type CanvasRemoteAssetPageOptions = {
    page: number;
    pageSize: number;
    kind?: string;
    category?: string;
    folderId?: string;
    uncategorized?: boolean;
    status?: string;
    query?: string;
    signal?: AbortSignal;
};

type CanvasRemoteAssetPage = {
    assets: Asset[];
    kindCounts: Record<string, number>;
    categoryCounts: Record<string, number>;
    folderCounts: Record<string, number>;
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
};

export type CanvasRemoteLeaseResponse = {
    serverTime: string;
    lease?: { nodeId: string; sessionId: string; expiresAt: string };
    token?: string;
    released?: boolean;
};

type CanvasRemoteSnapshot = {
    projects: CanvasProject[];
    assetRevisions?: Array<{ id: string; updatedAt: string }>;
};

export type CanvasRemotePort = {
    getUserDataSnapshot(): Promise<CanvasRemoteSnapshot>;
    getCanvasProject(id: string, knownProject?: CanvasProject): Promise<{ project: CanvasProject; notModified: boolean }>;
    /** 权威云端状态：`exists === false` 表示当前账号下画布不存在或已删除，用于远删核实。 */
    getCanvasSyncStatus?(id: string): Promise<CanvasSyncStatus>;
    applyCanvasOperations(canvasId: string, body: CanvasOperationsRequest): Promise<CanvasOperationsResult>;
    listAssetsPage(options: CanvasRemoteAssetPageOptions): Promise<CanvasRemoteAssetPage>;
    upsertAsset(asset: Asset): Promise<{ asset: { id: string } }>;
    getAssetsByIds(ids: string[]): Promise<{ assets: Asset[] }>;
    getAssetsByResourceKeys?(resourceKeys: string[]): Promise<{ assets: Asset[] }>;
    deleteAssets(ids: string[], options?: { purge?: boolean }): Promise<{ ids: string[] }>;
    deleteCanvasProjects(ids: string[]): Promise<{ deleted: boolean } | undefined>;
    changeCanvasEditLease(canvasId: string, proof: CanvasEditProof, action: "acquire" | "renew" | "release"): Promise<CanvasRemoteLeaseResponse>;
    ensureRemoteResourceReferences<T>(
        payload: T,
        onUploaded?: (localKey: string, remote: { storageKey: string; url: string }) => void,
        options?: { strict?: boolean },
    ): Promise<T>;
    restoreRemoteTextNodeContents<T>(value: T): Promise<T>;
    createMediaReferencePendingError(keys: string[]): Error;
};

type RemoteErrorInfo = {
    status?: number;
    reason?: string;
    data?: unknown;
    message?: string;
};

/** 只依赖错误契约字段分类，不把具体 HTTP 客户端的类引入应用层。 */
export function remoteErrorInfo(error: unknown): RemoteErrorInfo | undefined {
    if (!error || typeof error !== "object") return undefined;
    const candidate = error as { status?: unknown; reason?: unknown; data?: unknown; message?: unknown };
    const status = typeof candidate.status === "number" ? candidate.status : undefined;
    const reason = typeof candidate.reason === "string" ? candidate.reason : undefined;
    if (status === undefined && reason === undefined) return undefined;
    return {
        ...(status !== undefined ? { status } : {}),
        ...(reason !== undefined ? { reason } : {}),
        ...(candidate.data !== undefined ? { data: candidate.data } : {}),
        ...(typeof candidate.message === "string" ? { message: candidate.message } : {}),
    };
}

export function isMediaReferencePendingError(error: unknown): boolean {
    return error instanceof Error && error.name === "CanvasMediaReferencePendingError";
}
