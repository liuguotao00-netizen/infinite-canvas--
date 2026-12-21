import PQueue from "p-queue";

type GenerationAssetRecord = {
    id: string;
    metadata?: Record<string, unknown>;
};

type AsyncStorageLock = {
    request<T>(name: string, callback: () => Promise<T>): Promise<T>;
};

const ASSET_STORAGE_LOCK_PREFIX = "mfncanvas:generation-asset-storage-lock:";
const ARTIFACT_COMMIT_LOCK_PREFIX = "mfncanvas:generation-artifact-commit-lock:";
// 用 p-queue（并发 1）替代手写 Promise tail 链；跨标签仍由 navigator.locks 互斥。
const assetStorageQueues = new Map<string, PQueue>();
const artifactCommitQueues = new Map<string, PQueue>();

function queueFor(map: Map<string, PQueue>, key: string) {
    let queue = map.get(key);
    if (!queue) {
        queue = new PQueue({ concurrency: 1 });
        map.set(key, queue);
    }
    return queue;
}

function enqueueLocked<T>(map: Map<string, PQueue>, key: string, operation: () => Promise<T>): Promise<T> {
    const queue = queueFor(map, key);
    const pending = queue.add(operation) as Promise<T>;
    void pending
        .finally(() => {
            if (queue.size === 0 && queue.pending === 0 && map.get(key) === queue) map.delete(key);
        })
        .catch(() => undefined);
    return pending;
}

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("The operation was aborted", "AbortError");
}

function isBlobUrl(value: unknown): value is string {
    return typeof value === "string" && value.startsWith("blob:");
}

function preserveHydratedPreview<TAsset extends GenerationAssetRecord>(persisted: TAsset, hydrated?: TAsset): TAsset {
    if (!hydrated) return persisted;
    const durable = persisted as TAsset & { coverUrl?: unknown; data?: Record<string, unknown> };
    const current = hydrated as TAsset & { coverUrl?: unknown; data?: Record<string, unknown> };
    const durableStorageKey = durable.data?.storageKey;
    if (typeof durableStorageKey !== "string" || durableStorageKey !== current.data?.storageKey) return persisted;
    const hydratedDataUrl = current.data?.dataUrl;
    const hydratedUrl = current.data?.url;
    const nextData = durable.data && (isBlobUrl(hydratedDataUrl) || isBlobUrl(hydratedUrl)) ? { ...durable.data } : durable.data;
    if (nextData && isBlobUrl(hydratedDataUrl)) nextData.dataUrl = hydratedDataUrl;
    if (nextData && isBlobUrl(hydratedUrl)) nextData.url = hydratedUrl;
    const hydratedCoverUrl = current.coverUrl;
    if (!isBlobUrl(hydratedCoverUrl) && nextData === durable.data) return persisted;
    return {
        ...persisted,
        ...(isBlobUrl(hydratedCoverUrl) ? { coverUrl: hydratedCoverUrl } : {}),
        ...(nextData !== durable.data ? { data: nextData } : {}),
    } as TAsset;
}

function runWithBrowserStorageLock<T>(scope: string, operation: () => Promise<T>, requireCrossRealmLock?: boolean) {
    const locks = typeof window !== "undefined" && typeof navigator !== "undefined" ? (navigator.locks as AsyncStorageLock | undefined) : undefined;
    if (locks) return locks.request(`${ASSET_STORAGE_LOCK_PREFIX}${scope}`, operation);
    if (requireCrossRealmLock && typeof window !== "undefined") {
        console.warn("当前页面非安全上下文，生成素材持久化已降级为单标签互斥。");
    }
    return operation();
}

export function withGenerationAssetStorageLock<T>(scope: string, operation: () => Promise<T>, options: { requireCrossRealmLock?: boolean } = {}): Promise<T> {
    return enqueueLocked(assetStorageQueues, scope, () => runWithBrowserStorageLock(scope, operation, options.requireCrossRealmLock));
}

export function withGenerationArtifactCommitLock<T>(scope: string, operation: () => Promise<T>): Promise<T> {
    return enqueueLocked(artifactCommitQueues, scope, () => {
        const locks = typeof window !== "undefined" && typeof navigator !== "undefined" ? (navigator.locks as AsyncStorageLock | undefined) : undefined;
        if (locks) return locks.request(`${ARTIFACT_COMMIT_LOCK_PREFIX}${scope}`, operation);
        return operation();
    });
}

export async function flushGenerationAssetStorageLocks() {
    while (assetStorageQueues.size || artifactCommitQueues.size) {
        const pending = [
            ...[...assetStorageQueues.values()].filter((queue) => queue.size > 0 || queue.pending > 0).map((queue) => queue.onIdle()),
            ...[...artifactCommitQueues.values()].filter((queue) => queue.size > 0 || queue.pending > 0).map((queue) => queue.onIdle()),
        ];
        if (!pending.length) break;
        await Promise.all(pending);
    }
}

export async function insertOrReturnGenerationAsset<TAsset extends GenerationAssetRecord>(dependencies: {
    storageScope: string;
    effectKey: string;
    assetId: string;
    createAsset: () => TAsset;
    updateAssets: (updater: (assets: TAsset[]) => TAsset[]) => void;
    readAssets: () => TAsset[];
    readPersistedAssets: () => Promise<TAsset[]>;
    isAssetDeleted?: () => boolean;
    persistAssets: (assets: TAsset[]) => Promise<void>;
    requireCrossRealmLock?: boolean;
    signal?: AbortSignal;
}): Promise<string> {
    return withGenerationAssetStorageLock(
        dependencies.storageScope,
        async () => {
            throwIfAborted(dependencies.signal);
            const persistedAssets = await dependencies.readPersistedAssets();
            throwIfAborted(dependencies.signal);
            if (dependencies.isAssetDeleted?.()) throw new Error("生成素材已被用户删除");
            const existing = persistedAssets.find((asset) => asset.metadata?.generationEffectKey === dependencies.effectKey);
            if (existing) {
                const hydratedExisting = dependencies.readAssets().find((asset) => asset.id === existing.id && asset.metadata?.generationEffectKey === dependencies.effectKey);
                dependencies.updateAssets(() => persistedAssets.map((asset) => (asset.id === existing.id ? preserveHydratedPreview(asset, hydratedExisting) : asset)));
                return existing.id;
            }
            if (persistedAssets.some((asset) => asset.id === dependencies.assetId)) throw new Error("生成素材幂等键冲突");
            const assets = [dependencies.createAsset(), ...persistedAssets];
            throwIfAborted(dependencies.signal);
            dependencies.updateAssets(() => assets);
            throwIfAborted(dependencies.signal);
            await dependencies.persistAssets(assets);
            throwIfAborted(dependencies.signal);
            return dependencies.assetId;
        },
        { requireCrossRealmLock: dependencies.requireCrossRealmLock },
    );
}
