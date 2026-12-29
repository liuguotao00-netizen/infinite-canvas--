import type { CanvasStorageDocument } from "@/shared/types/canvas-storage";
import type { PluginInstallation } from "@/shared/types/plugin-types";
import type { Asset, NewAsset } from "@/shared/types/asset";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasProject, CanvasProjectSaveStatus } from "@/shared/types/canvas";

/**
 * 跨层状态端口（显式注入）：
 * services 层只依赖这里的窄接口，不直接 import zustand store，也不再有全局 bridge 注册表。
 * 组合根（features/runtime）负责把真实 store 适配器注入到各运行时服务。
 */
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

export type CanvasStatePort = {
    getProjects(): CanvasProject[];
    setProjects(projects: CanvasProject[]): void;
    updateProjects(updater: (projects: CanvasProject[]) => CanvasProject[]): void;
    /** 清理指定画布 ID 对应的未物化内存草稿与 history.state 凭证，防止删除后浏览器后退复活。 */
    discardDraftProjects?(ids: string[]): void;
    setSaveStatus(id: string, status: CanvasProjectSaveStatus, detail?: string): void;
    subscribe(listener: (projects: CanvasProject[]) => void): () => void;
    /** 返回指定画布的内容单调版本号（仅非 viewport 内容编辑递增），供同步层 O(1) 判定脏画布。 */
    getProjectLocalVersion?(projectId: string): number;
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

export type AssetStatePort = {
    getAssets(): Asset[];
    updateAssets(updater: (assets: Asset[]) => Asset[]): void;
    addAsset(asset: NewAsset): string;
    addGenerationAsset(effectKey: string, asset: NewAsset, signal?: AbortSignal): Promise<string>;
    updateAsset(id: string, patch: Partial<Omit<Asset, "id" | "createdAt">>): void;
    removeAssets(ids: string[]): Promise<void>;
    applyRemoteRevisions(revisions: Array<{ id: string; updatedAt: string }>): Promise<void>;
    /** 合入云端确认存活的素材记录，并在落盘时显式清除这些 ID 的历史误写墓碑。 */
    hydrateRemoteAssets(items: Asset[], options?: { refresh?: boolean }): void;
    /** 将本地临时素材 ID 替换为云端幂等规范素材（仅移出旧缓存条目，绝不写入删除墓碑）。 */
    adoptCanonicalAsset(oldId: string, canonical: Asset): void;
    setAccountAssetsReady(ready: boolean): void;
    subscribe(listener: (assets: Asset[]) => void): () => void;
    /** 同步读取指定 scope 的唯一权威素材墓碑镜像（随 rehydrate 与每次落盘原子刷新）。 */
    getTombstones(scope: string): Record<string, number>;
    readTombstones(scope: string): Promise<Record<string, number>>;
    /** 等待素材本地持久化确认（素材、画布与 journal 分别确认，不假设跨 Store 原子提交）。 */
    flushPersistence(): Promise<void>;
};

/** 画布媒体绑定服务依赖的素材读写窄端口（不暴露网络、同步或 Store 细节）。 */
export type CanvasMediaAssetPort = Pick<
    AssetStatePort,
    "getAssets" | "addAsset" | "updateAsset" | "getTombstones" | "readTombstones" | "flushPersistence"
>;

export type PluginStatePort = {
    getInstallations(): PluginInstallation[];
    isEffectivelyEnabled(pluginId: string): boolean;
};

export type ClientStatePorts = {
    canvas: CanvasStatePort;
    asset: AssetStatePort;
    plugin: PluginStatePort;
};

/** 素材清理只查询画布是否仍引用素材，不读取整份画布 Store。 */
/** Agent `canvas_changed` 增量事件载荷（端口契约；展示与事件游标由 Agent 工作流维护）。 */
export type CanvasAgentChangeEvent = {
    projectId?: string;
    canvasId?: string;
    mutationId?: string;
    baseRevision?: number;
    revision?: number;
    source?: string;
    operations?: unknown;
};

export type CanvasAssetReferencePort = {
    referencedAssetIds(): Iterable<string>;
    referencedStorageKeys(): Iterable<string>;
};
