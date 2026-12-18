import type { CanvasStorageDocument } from "@/lib/canvas/canvas-storage-revision";
import type { PluginInstallation } from "@/lib/plugins/plugin-types";
import type { Asset, NewAsset } from "@/types/asset";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasProject, CanvasProjectSaveStatus } from "@/types/canvas";

export type CanvasGenerationPersistenceAttempt = {
    previousNodes?: CanvasNodeData[];
    nodes?: CanvasNodeData[];
    previousConnections?: CanvasConnection[];
    connections?: CanvasConnection[];
    previousChatSessions?: CanvasAssistantSession[];
    chatSessions?: CanvasAssistantSession[];
    previousActiveChatId?: string | null;
    activeChatId?: string | null;
};

export type CanvasStorageLockOptions = {
    requireCrossRealmLock?: boolean;
};

/**
 * services 层不直接依赖 zustand store；由 stores 在模块加载时注册适配器，
 * services 只面向这里的窄接口读写状态。
 */
export type CanvasStoreBridge = {
    getProjects(): CanvasProject[];
    setProjects(projects: CanvasProject[]): void;
    updateProjects(updater: (projects: CanvasProject[]) => CanvasProject[]): void;
    setSaveStatus(id: string, status: CanvasProjectSaveStatus, detail?: string): void;
    subscribe(listener: (projects: CanvasProject[]) => void): () => void;
    flushPersistence(): Promise<void>;
    withPersistenceLock<T>(scope: string, operation: () => Promise<T>, options?: CanvasStorageLockOptions): Promise<T>;
    getActiveScope(): string;
    canvasStoreStorageRevision(scope: string): number;
    readCanvasStorageDocument(scope: string): Promise<CanvasStorageDocument>;
    writeCanvasStorageDocument(scope: string, document: CanvasStorageDocument): Promise<void>;
    commitPendingCanvasStorePersistenceLocked(scope: string): Promise<CanvasStorageDocument | undefined>;
    pendingCanvasStorePersistence(scope: string): boolean;
    rebasePendingCanvasStorePersistenceAfterGenerationCommitLocked(scope: string, committed: CanvasStorageDocument): void;
    withCanvasStorePersistenceSuppressed<T>(operation: () => T): T;
    registerCanvasGenerationPersistenceAttempt(
        scope: string,
        projectId: string,
        effectKey: string,
        attempt: CanvasGenerationPersistenceAttempt,
    ): () => void;
    reconcileCanvasGenerationFailure(scope: string, durableProjects: CanvasProject[]): void;
    recordCanvasStorageDocument(scope: string, document: CanvasStorageDocument): void;
};

export type AssetStoreBridge = {
    getAssets(): Asset[];
    setAssets(assets: Asset[]): void;
    updateAssets(updater: (assets: Asset[]) => Asset[]): void;
    addAsset(asset: NewAsset): string;
    addGenerationAsset(effectKey: string, asset: NewAsset, signal?: AbortSignal): Promise<string>;
    updateAsset(id: string, patch: Partial<Omit<Asset, "id" | "createdAt">>): void;
    removeAssets(ids: string[]): Promise<void>;
    applyRemoteRevisions(revisions: Array<{ id: string; updatedAt: string }>): Promise<void>;
    setAccountAssetsReady(ready: boolean): void;
    subscribe(listener: (assets: Asset[]) => void): () => void;
    readTombstones(scope: string): Promise<Record<string, number>>;
};

export type PluginStoreBridge = {
    getInstallations(): PluginInstallation[];
    isEffectivelyEnabled(pluginId: string): boolean;
};

let canvasBridge: CanvasStoreBridge | null = null;
let assetBridge: AssetStoreBridge | null = null;
let pluginBridge: PluginStoreBridge | null = null;

export function registerCanvasStoreBridge(bridge: CanvasStoreBridge) {
    canvasBridge = bridge;
}

export function registerAssetStoreBridge(bridge: AssetStoreBridge) {
    assetBridge = bridge;
}

export function registerPluginStoreBridge(bridge: PluginStoreBridge) {
    pluginBridge = bridge;
}

export function getCanvasStoreBridge() {
    if (!canvasBridge) throw new Error("画布状态尚未初始化");
    return canvasBridge;
}

export function getAssetStoreBridge() {
    if (!assetBridge) throw new Error("素材状态尚未初始化");
    return assetBridge;
}

export function getPluginStoreBridge() {
    if (!pluginBridge) throw new Error("插件状态尚未初始化");
    return pluginBridge;
}
