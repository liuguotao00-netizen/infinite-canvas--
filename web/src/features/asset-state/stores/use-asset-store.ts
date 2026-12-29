import { create } from "zustand";
import { persist, type PersistStorage, type StorageValue } from "zustand/middleware";
import { nanoid } from "nanoid";

import { collectGenerationLogStorageKeys, listGenerationLogStorageKeys } from "@/shared/lib/generation-history-store";
import { parseAssetRecord } from "@/shared/lib/asset-record";

import { parseAssetStorageDocumentRecovering, rebaseAssetSnapshot, serializeAssetStorageDocument, type AssetStorageDocument } from "@/features/asset-state/lib/asset-storage-revision";
import { ASSET_DOCUMENT_RECOVERY_EVENT } from "@/shared/lib/storage-events";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope, isUserScopedPersistenceSuppressed } from "@/shared/lib/user-scope";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { flushGenerationAssetStorageLocks, insertOrReturnGenerationAsset, withGenerationAssetStorageLock } from "@/shared/lib/generation-asset-repository";
import { cleanupUnusedMedia, resolveMediaUrl } from "@/shared/media/file-storage";
import { cleanupUnusedImages, resolveImageUrl, uploadImage } from "@/shared/media/image-storage";
import { useAgentSkillStore, loadLocalAgentSkills } from "@/shared/stores/use-agent-skill-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { getCanvasAssetReferences } from "@/shared/lib/canvas-projects-provider";
import type { AssetStatePort } from "@/shared/types/state-ports";
import { registerProtectedMediaKeyProvider } from "@/shared/media/media-key-protection";
import { generationAssetId } from "@/shared/lib/generation-asset-id";
import type { Asset, AssetKind, AssetStatus, AudioAsset, ImageAsset, NewAsset, VideoAsset } from "@/shared/types/asset";
export type { Asset, AssetKind, AssetStatus, AudioAsset, ImageAsset, VideoAsset };



type AssetStore = {
    assets: Asset[];
    accountAssetsReady: boolean;
    persistenceStatus: "idle" | "saving" | "error";
    persistenceError: string;
    retryPersistence: () => Promise<void>;
    addAsset: (asset: NewAsset) => string;
    addGenerationAsset: (effectKey: string, asset: NewAsset, signal?: AbortSignal) => Promise<string>;
    updateAsset: (id: string, patch: Partial<Omit<Asset, "id" | "createdAt">>) => void;
    removeAsset: (id: string) => Promise<void>;
    removeAssets: (ids: string[]) => Promise<void>;
    stopAccountAssetSync: () => void;
    cleanupImages: (extra?: unknown, storageKeys?: ReadonlyMap<string, string>, ownerToken?: string) => void;
};

const ASSET_STORE_KEY = "mfncanvas:asset_store";

type PersistedAssetState = Pick<AssetStore, "assets">;
type ObservedAssetPersist = { assets: Asset[]; revision: number; tombstones: Record<string, number> };
type AssetPersistIntent = {
    deletedIds?: Iterable<string>;
    evictedIds?: Iterable<string>;
    clearTombstoneIds?: Iterable<string>;
};
type QueuedAssetPersist = {
    name: string;
    scope: string;
    baseAssets: Asset[];
    baseRevision: number;
    assets: Asset[];
    deletedIds: Set<string>;
    evictedIds: Set<string>;
    clearTombstoneIds: Set<string>;
    token: number;
};


let suppressAssetStorePersistence = 0;
let activeAssetPersistIntent: AssetPersistIntent | null = null;
const assetMemoryStates = new Map<string, PersistedAssetState>();
const observedAssetPersists = new Map<string, ObservedAssetPersist>();
const inFlightAssetPersists = new Map<string, QueuedAssetPersist>();
const queuedAssetPersists = new Map<string, QueuedAssetPersist>();
const assetPersistTokens = new Map<string, number>();
const assetOperations = new Set<Promise<unknown>>();
const generationAssetFailures = new Map<string, unknown>();
const generationAssetDefaults = new Map<string, Map<string, Asset>>();
let cleanupImagesTimer: number | null = null;

function recordAssetStorageDocument(scope: string, document: AssetStorageDocument) {
    observedAssetPersists.set(scope, {
        assets: document.state.assets,
        revision: document.storageRevision,
        tombstones: { ...document.tombstones.assets },
    });
}

function mergePersistIntent(
    target: { deletedIds: Set<string>; evictedIds: Set<string>; clearTombstoneIds: Set<string> },
    intent?: AssetPersistIntent | null,
) {
    if (!intent) return;
    if (intent.deletedIds) {
        for (const rawId of intent.deletedIds) {
            const id = rawId.trim();
            if (!id) continue;
            target.deletedIds.add(id);
            target.evictedIds.delete(id);
            target.clearTombstoneIds.delete(id);
        }
    }
    if (intent.evictedIds) {
        for (const rawId of intent.evictedIds) {
            const id = rawId.trim();
            if (!id || target.deletedIds.has(id)) continue;
            target.evictedIds.add(id);
        }
    }
    if (intent.clearTombstoneIds) {
        for (const rawId of intent.clearTombstoneIds) {
            const id = rawId.trim();
            if (!id) continue;
            target.clearTombstoneIds.add(id);
            target.deletedIds.delete(id);
            target.evictedIds.delete(id);
        }
    }
}

/** 同步读取当前 scope 的唯一权威墓碑镜像（按 observed → inFlight → queued 因果叠加，零异步窗口抖动）。 */
function getObservedAssetTombstones(scope: string): Record<string, number> {
    const observed = observedAssetPersists.get(scope);
    const result: Record<string, number> = { ...(observed?.tombstones ?? {}) };
    const applyPending = (entry: QueuedAssetPersist | undefined, revision: number) => {
        if (!entry) return;
        for (const id of entry.clearTombstoneIds) delete result[id];
        for (const id of entry.deletedIds) result[id] = revision;
    };
    const baseRev = observed?.revision ?? 0;
    applyPending(inFlightAssetPersists.get(scope), baseRev + 1);
    applyPending(queuedAssetPersists.get(scope), baseRev + 2);
    return result;
}

function withAssetPersistIntent<T>(intent: AssetPersistIntent, operation: () => T): T {
    const previous = activeAssetPersistIntent;
    activeAssetPersistIntent = intent;
    try {
        return operation();
    } finally {
        activeAssetPersistIntent = previous;
    }
}

function withAssetStorePersistenceSuppressed<T>(operation: () => T) {
    suppressAssetStorePersistence += 1;
    try {
        return operation();
    } finally {
        suppressAssetStorePersistence -= 1;
    }
}

async function commitPendingAssetStorePersistenceLocked(scope: string) {
    const storage = scopedIndexedDbStorage(scope);
    let committed: AssetStorageDocument | null = null;
    while (true) {
        const queued = queuedAssetPersists.get(scope);
        if (!queued) return committed;
        // 原子接管当前待落盘批次：异步 I/O 期间到达的新写入会独立建立新批次，不污染本次显式意图。
        queuedAssetPersists.delete(scope);
        inFlightAssetPersists.set(scope, queued);
        let rebased: AssetStorageDocument;
        try {
            const recovery = parseAssetStorageDocumentRecovering(await storage.getItem(queued.name), queued.baseAssets);
            rebased = rebaseAssetSnapshot({
                document: recovery.document,
                baseAssets: queued.baseAssets,
                localAssets: queued.assets,
                baseRevision: queued.baseRevision,
                deletedIds: queued.deletedIds,
                evictedIds: queued.evictedIds,
                clearTombstoneIds: queued.clearTombstoneIds,
            });
            await storage.setItem(queued.name, serializeAssetStorageDocument(rebased));
        } catch (error) {
            inFlightAssetPersists.delete(scope);
            // 落盘失败（如 quota exceeded）时按先后顺序还原合并意图，确保 retryPersistence 零丢失。
            const newer = queuedAssetPersists.get(scope);
            if (newer) {
                const restored = {
                    deletedIds: new Set(queued.deletedIds),
                    evictedIds: new Set(queued.evictedIds),
                    clearTombstoneIds: new Set(queued.clearTombstoneIds),
                };
                mergePersistIntent(restored, {
                    deletedIds: newer.deletedIds,
                    evictedIds: newer.evictedIds,
                    clearTombstoneIds: newer.clearTombstoneIds,
                });
                queuedAssetPersists.set(scope, {
                    ...newer,
                    baseAssets: queued.baseAssets,
                    baseRevision: queued.baseRevision,
                    deletedIds: restored.deletedIds,
                    evictedIds: restored.evictedIds,
                    clearTombstoneIds: restored.clearTombstoneIds,
                });
            } else {
                queuedAssetPersists.set(scope, queued);
            }
            throw error;
        }
        committed = rebased;
        recordAssetStorageDocument(scope, rebased);
        inFlightAssetPersists.delete(scope);
        const latest = queuedAssetPersists.get(scope);
        if (!latest) return committed;
        latest.baseAssets = queued.assets;
        latest.baseRevision = rebased.storageRevision;
    }
}

async function writeQueuedAssetPersist(scope: string) {
    await withGenerationAssetStorageLock(scope, () => commitPendingAssetStorePersistenceLocked(scope));
}

async function quarantineCorruptAssetDocument(name: string, raw: string, cause: unknown) {
    const scope = getActiveUserScope();
    const backupKey = `${name}:recovery`;
    const storage = scopedIndexedDbStorage(scope);
    const error = cause instanceof Error ? cause.message : String(cause);
    try {
        const previous = await storage.getItem(backupKey);
        let backups: Array<{ raw: string; savedAt: string; error: string }> = [];
        if (previous) {
            try {
                const parsed: unknown = JSON.parse(previous);
                if (Array.isArray(parsed)) backups = parsed.filter((item) => item && typeof item === "object" && typeof (item as { raw?: unknown }).raw === "string");
            } catch {
                backups = [];
            }
        }
        await storage.setItem(backupKey, JSON.stringify([...backups.slice(-2), { raw, savedAt: new Date().toISOString(), error }]));
    } catch (backupError) {
        console.warn("素材恢复备份写入失败", { scope, name, backupError });
    }
    if (typeof window !== "undefined") {
        window.dispatchEvent(new CustomEvent(ASSET_DOCUMENT_RECOVERY_EVENT, { detail: { name, error } }));
    }
}

async function readPersistedAssetDocumentForScope(scope: string) {
    return parseAssetStorageDocumentRecovering(await scopedIndexedDbStorage(scope).getItem(ASSET_STORE_KEY)).document;
}

function setPersistenceState(patch: Partial<Pick<AssetStore, "persistenceStatus" | "persistenceError">>) {
    withAssetStorePersistenceSuppressed(() => useAssetStore.setState(patch));
}

function trackAssetOperation<T>(operation: Promise<T>) {
    assetOperations.add(operation);
    const cleanup = () => assetOperations.delete(operation);
    void operation.then(cleanup, cleanup);
    return operation;
}

function persistAssetState(name: string, value: StorageValue<AssetStore>) {
    if (suppressAssetStorePersistence || isUserScopedPersistenceSuppressed()) return;
    const scope = getActiveUserScope();
    const nextAssets = value.state.assets.map((asset) => parseAssetRecord(asset));
    const queued = queuedAssetPersists.get(scope);
    const observed = observedAssetPersists.get(scope);
    const baseAssets = assetMemoryStates.get(scope)?.assets ?? observed?.assets ?? [];
    assetMemoryStates.set(scope, { assets: nextAssets });
    const token = (assetPersistTokens.get(scope) ?? 0) + 1;
    assetPersistTokens.set(scope, token);
    const nextEntry: QueuedAssetPersist = {
        name,
        scope,
        baseAssets: queued?.baseAssets ?? baseAssets,
        baseRevision: queued?.baseRevision ?? observed?.revision ?? 0,
        assets: nextAssets,
        deletedIds: queued ? new Set(queued.deletedIds) : new Set<string>(),
        evictedIds: queued ? new Set(queued.evictedIds) : new Set<string>(),
        clearTombstoneIds: queued ? new Set(queued.clearTombstoneIds) : new Set<string>(),
        token,
    };
    mergePersistIntent(nextEntry, activeAssetPersistIntent);
    queuedAssetPersists.set(scope, nextEntry);
    setPersistenceState({ persistenceStatus: "saving", persistenceError: "" });
    const operation = writeQueuedAssetPersist(scope);
    // flushAssetStorePersistence 等待原始 Promise 感知失败；zustand persist 侧吞掉拒绝并只暴露错误状态。
    trackAssetOperation(operation);
    return operation.then(
        () => {
            if (assetPersistTokens.get(scope) === token && !queuedAssetPersists.has(scope)) {
                setPersistenceState({ persistenceStatus: "idle", persistenceError: "" });
            }
            return nextAssets;
        },
        (error) => {
            setPersistenceState({ persistenceStatus: "error", persistenceError: error instanceof Error ? error.message : "本地素材保存失败" });
            return nextAssets;
        },
    );
}

export async function flushAssetStorePersistence() {
    while (true) {
        if (assetOperations.size) {
            await Promise.all([...assetOperations]);
            continue;
        }
        const writes = [...queuedAssetPersists.values()].map(({ scope }) => writeQueuedAssetPersist(scope));
        if (writes.length) {
            await Promise.all(writes);
            continue;
        }
        await flushGenerationAssetStorageLocks();
        if (!assetOperations.size && !queuedAssetPersists.size) break;
    }
    const failure = generationAssetFailures.values().next();
    if (!failure.done) throw failure.value;
}

const assetStorage: PersistStorage<AssetStore> = {
    getItem: async (name) => {
        const scope = getActiveUserScope();
        const value = await scopedIndexedDbStorage(scope).getItem(name);
        if (!value) {
            assetMemoryStates.set(scope, { assets: [] });
            observedAssetPersists.set(scope, { assets: [], revision: 0, tombstones: {} });
            return null;
        }
        let recovery: ReturnType<typeof parseAssetStorageDocumentRecovering>;
        try {
            recovery = parseAssetStorageDocumentRecovering(value);
        } catch (error) {
            // 当前 schema 解析失败：保留 recovery 备份并提示，不静默删除文档。
            console.warn("素材本地文档无法解析，已保留恢复备份", { scope, error });
            if (typeof value === "string" && value) await quarantineCorruptAssetDocument(name, value, error);
            assetMemoryStates.set(scope, { assets: [] });
            observedAssetPersists.set(scope, { assets: [], revision: 0, tombstones: {} });
            return null;
        }
        if (recovery.invalid.length) {
            await quarantineCorruptAssetDocument(name, String(value), new Error(`素材记录校验失败 ${recovery.invalid.length} 条`));
        }
        const assets = await Promise.all(recovery.document.state.assets.map((asset) => normalizePersistedAsset(asset)));
        const hydratedDocument = { ...recovery.document, state: { assets } };
        assetMemoryStates.set(scope, { assets });
        recordAssetStorageDocument(scope, hydratedDocument);
        return hydratedDocument as unknown as StorageValue<AssetStore>;
    },
    setItem: persistAssetState,
    removeItem: (name) => scopedIndexedDbStorage(getActiveUserScope()).removeItem(name),
};

async function normalizePersistedAsset(asset: Asset): Promise<Asset> {
    asset = parseAssetRecord(asset);
    const storageKey = "data" in asset && asset.data && "storageKey" in asset.data ? asset.data.storageKey : undefined;
    const resourceId = resourceIdFromStorageKey(storageKey);
    if (resourceId) {
        const url = resourceFileUrl(resourceId);
        if (asset.kind === "video") return { ...asset, data: { ...asset.data, url } };
        if (asset.kind === "audio") return { ...asset, data: { ...asset.data, url } };
        if (asset.kind === "image") {
            return {
                ...asset,
                coverUrl: asset.coverUrl.startsWith("blob:") || !asset.coverUrl.trim() ? url : asset.coverUrl,
                data: { ...asset.data, dataUrl: url },
            };
        }
    }
    if (asset.kind === "video" && storageKey) return { ...asset, data: { ...asset.data, url: await resolveMediaUrl(storageKey, asset.data.url, asset.data.mimeType || "video/mp4") } };
    if (asset.kind === "audio" && storageKey) return { ...asset, data: { ...asset.data, url: await resolveMediaUrl(storageKey, asset.data.url) } };
    if (asset.kind !== "image") return asset;
    if (storageKey) {
        return {
            ...asset,
            coverUrl: asset.coverUrl.startsWith("blob:") || !asset.coverUrl.trim() ? await resolveImageUrl(storageKey, asset.coverUrl) : asset.coverUrl,
            data: { ...asset.data, dataUrl: await resolveImageUrl(storageKey, asset.data.dataUrl) },
        };
    }
    if (!asset.data.dataUrl.startsWith("data:image/")) return asset;
    const image = await uploadImage(asset.data.dataUrl);
    return {
        ...asset,
        coverUrl: asset.coverUrl.startsWith("data:image/") || !asset.coverUrl.trim() ? image.url : asset.coverUrl,
        data: { ...asset.data, dataUrl: image.url, storageKey: image.storageKey, bytes: image.bytes, mimeType: image.mimeType },
    };
}

/**
 * 应用云端素材版本确认：
 * - 将云端已有最新版本的本地副本作为缓存淘汰（`evictedIds`）移出，绝不写删除墓碑；
 * - 同时以云端存活集合（`clearTombstoneIds`）显式洗净历史误写的脏墓碑，实现零清缓存自愈。
 */
async function applyRemoteAssetRevisions(revisions: Array<{ id: string; updatedAt: string }>) {
    const scope = getActiveUserScope();
    const remoteUpdatedAt = new Map(
        (revisions || [])
            .filter((item) => item?.id)
            .map((item) => [item.id, item.updatedAt || ""]),
    );
    const currentAssets = useAssetStore.getState().assets;
    const next: Asset[] = [];
    const evictedIds = new Set<string>();
    for (const localAsset of currentAssets) {
        const remoteAt = remoteUpdatedAt.get(localAsset.id);
        if (remoteAt === undefined) {
            next.push(localAsset);
            continue;
        }
        const localAt = Date.parse(localAsset.updatedAt || "");
        const remoteAtMs = Date.parse(remoteAt);
        if (!Number.isFinite(remoteAtMs) || (Number.isFinite(localAt) && localAt > remoteAtMs)) {
            next.push(localAsset);
        } else {
            evictedIds.add(localAsset.id);
        }
    }
    const cloudAliveIds = new Set(remoteUpdatedAt.keys());
    const observed = observedAssetPersists.get(scope);
    const needsTombstoneHealing =
        cloudAliveIds.size > 0 && (!observed || Object.keys(observed.tombstones).some((id) => cloudAliveIds.has(id)));
    if (evictedIds.size > 0 || needsTombstoneHealing) {
        withAssetPersistIntent({ evictedIds, clearTombstoneIds: cloudAliveIds }, () => {
            useAssetStore.setState({ assets: next, accountAssetsReady: true });
        });
        await flushAssetStorePersistence();
        return;
    }
    withAssetStorePersistenceSuppressed(() => {
        useAssetStore.setState({ accountAssetsReady: true });
    });
}

/** 合入云端确认存活的素材并显式清除历史误写墓碑。 */
function hydrateRemoteAssetsIntoStore(items: Asset[], options: { refresh?: boolean } = {}) {
    const parsed = items.filter((item): item is Asset => Boolean(item?.id)).map((item) => parseAssetRecord(item));
    if (!parsed.length) return;
    const clearTombstoneIds = new Set(parsed.map((item) => item.id));
    const currentAssets = useAssetStore.getState().assets;
    const current = new Map(currentAssets.map((asset) => [asset.id, asset]));
    for (const asset of parsed) {
        if (options.refresh || !current.has(asset.id)) current.set(asset.id, asset);
    }
    withAssetPersistIntent({ clearTombstoneIds }, () => {
        useAssetStore.setState({ assets: [...current.values()] });
    });
}

/** 将本地临时素材 ID 替换为云端幂等规范素材：旧 ID 走非删除淘汰，绝不写墓碑。 */
function adoptCanonicalAssetInStore(oldId: string, canonical: Asset) {
    const normalizedOldId = oldId.trim();
    const parsedCanonical = parseAssetRecord(canonical);
    const next: Asset[] = [];
    let replaced = false;
    for (const item of useAssetStore.getState().assets) {
        if (item.id === normalizedOldId || item.id === parsedCanonical.id) {
            if (!replaced) {
                next.push(parsedCanonical);
                replaced = true;
            }
            continue;
        }
        next.push(item);
    }
    if (!replaced) next.unshift(parsedCanonical);
    const evictedIds = normalizedOldId && normalizedOldId !== parsedCanonical.id ? [normalizedOldId] : [];
    withAssetPersistIntent({ evictedIds, clearTombstoneIds: [parsedCanonical.id] }, () => {
        useAssetStore.setState({ assets: next });
    });
}

export const useAssetStore = create<AssetStore>()(
    persist(
        (set, get) => ({
            assets: [],
            accountAssetsReady: false,
            persistenceStatus: "idle",
            persistenceError: "",
            retryPersistence: async () => {
                // 先等上一轮已失败的残余队列任务全部 settle 并把未提交意图收拢回 queuedAssetPersists，
                // 避免用户点击“重试”时被旧批次残留的 rejected Promise 误判为本次重试失败。
                while (assetOperations.size) {
                    await Promise.allSettled([...assetOperations]);
                }
                await flushAssetStorePersistence().then(
                    () => setPersistenceState({ persistenceStatus: "idle", persistenceError: "" }),
                    (error) => {
                        setPersistenceState({ persistenceStatus: "error", persistenceError: error instanceof Error ? error.message : "本地素材保存失败" });
                        throw error;
                    },
                );
            },
            addAsset: (asset) => {
                const now = new Date().toISOString();
                const id = nanoid();
                const created = parseAssetRecord({ ...asset, id, createdAt: now, updatedAt: now, status: asset.status || "confirmed" });
                set((state) => ({ assets: [created, ...state.assets] }));
                return id;
            },
            addGenerationAsset: (effectKey, asset, signal) => {
                const scope = getActiveUserScope();
                const publicationBase = observedAssetPersists.get(scope) ?? { assets: get().assets, revision: 0 };
                return trackAssetOperation(
                    (async () => {
                        const id = await generationAssetId(effectKey);
                        let persistedDocument: AssetStorageDocument | null = null;
                        const createdId = await insertOrReturnGenerationAsset<Asset>({
                            storageScope: scope,
                            effectKey,
                            assetId: id,
                            createAsset: () => {
                                const now = new Date().toISOString();
                                const created = parseAssetRecord({
                                    ...asset,
                                    id,
                                    createdAt: now,
                                    updatedAt: now,
                                    status: asset.status || "confirmed",
                                    metadata: { ...asset.metadata, generationEffectKey: effectKey },
                                });
                                const defaults = generationAssetDefaults.get(scope) ?? new Map<string, Asset>();
                                defaults.set(id, structuredClone(created));
                                generationAssetDefaults.set(scope, defaults);
                                return created;
                            },
                            updateAssets: (updater) => {
                                withAssetStorePersistenceSuppressed(() => {
                                    set((state) => {
                                        if (!persistedDocument) return { assets: updater(state.assets) };
                                        const liveDocument = rebaseAssetSnapshot({
                                            document: persistedDocument,
                                            baseAssets: publicationBase.assets,
                                            localAssets: state.assets,
                                            baseRevision: publicationBase.revision,
                                        });
                                        const generationAssets = updater(persistedDocument.state.assets);
                                        const published = rebaseAssetSnapshot({
                                            document: liveDocument,
                                            baseAssets: persistedDocument.state.assets,
                                            localAssets: generationAssets,
                                            baseRevision: persistedDocument.storageRevision,
                                        });
                                        return { assets: published.state.assets };
                                    });
                                });
                            },
                            readAssets: () => get().assets,
                            readPersistedAssets: async () => {
                                await commitPendingAssetStorePersistenceLocked(scope);
                                persistedDocument = await readPersistedAssetDocumentForScope(scope);
                                recordAssetStorageDocument(scope, persistedDocument);
                                return persistedDocument.state.assets;
                            },
                            isAssetDeleted: () => Boolean(persistedDocument?.tombstones.assets[id]),
                            requireCrossRealmLock: true,
                            signal,
                            persistAssets: async (assets) => {
                                const durable = persistedDocument ?? (await readPersistedAssetDocumentForScope(scope));
                                const nextDocument: AssetStorageDocument = { ...durable, state: { assets }, storageRevision: durable.storageRevision + 1 };
                                await scopedIndexedDbStorage(scope).setItem(ASSET_STORE_KEY, serializeAssetStorageDocument(nextDocument));
                                persistedDocument = nextDocument;
                                assetMemoryStates.set(scope, { assets });
                                recordAssetStorageDocument(scope, nextDocument);
                            },
                        });
                        return createdId;
                    })().catch((error) => {
                        generationAssetFailures.set(`${scope}\0${effectKey}`, error);
                        throw error;
                    }),
                );
            },
            updateAsset: (id, patch) =>
                set((state) => ({
                    assets: state.assets.map((asset) => (asset.id === id ? parseAssetRecord({ ...asset, ...patch, updatedAt: new Date().toISOString() }) : asset)),
                })),
            removeAsset: async (id) => get().removeAssets([id]),
            removeAssets: async (ids) => {
                const removedIds = new Set(ids.map((id) => id.trim()).filter(Boolean));
                if (!removedIds.size) return;
                // 全仓唯一显式写删除墓碑入口：即便目标 ID 当时未缓存在本地数组，也必须落墓碑防复活。
                withAssetPersistIntent({ deletedIds: removedIds }, () => {
                    set((state) => ({ assets: state.assets.filter((asset) => !removedIds.has(asset.id)) }));
                });
                await flushAssetStorePersistence();
            },
            stopAccountAssetSync: () => {
                if (cleanupImagesTimer !== null) {
                    window.clearTimeout(cleanupImagesTimer);
                    cleanupImagesTimer = null;
                }
                set({ accountAssetsReady: false });
            },
            cleanupImages: (extra, storageKeys) => {
                if (typeof window === "undefined") return;
                let session: ReturnType<typeof captureUserSession>;
                try {
                    session = captureUserSession();
                } catch {
                    return;
                }
                if (cleanupImagesTimer !== null) {
                    window.clearTimeout(cleanupImagesTimer);
                    cleanupImagesTimer = null;
                }
                cleanupImagesTimer = window.setTimeout(() => {
                    cleanupImagesTimer = null;
                    void (async () => {
                        assertCurrentUserSession(session);
                        const logKeys = await listGenerationLogStorageKeys();
                        assertCurrentUserSession(session);
                        try {
                            await useAgentSkillStore.getState().loadSkills();
                            assertCurrentUserSession(session);
                            const skillStore = useAgentSkillStore.getState();
                            const localSkills = (useUserStore.getState().user?.id ?? "") ? await loadLocalAgentSkills() : [];
                            assertCurrentUserSession(session);
                            const canvasRefs = getCanvasAssetReferences();
                            await cleanupUnusedImages(
                                {
                                    assets: get().assets,
                                    canvasAssetIds: [...canvasRefs.referencedAssetIds()],
                                    canvasStorageKeys: [...canvasRefs.referencedStorageKeys()],
                                    skills: [...skillStore.systemSkills, ...skillStore.userSkills, ...localSkills],
                                    extra,
                                    logKeys,
                                },
                                storageKeys,
                            );
                        } catch (error) {
                            if (error instanceof DOMException && error.name === "AbortError") throw error;
                            console.error("Error gathering Skill keys in cleanupImages", error);
                        }
                        assertCurrentUserSession(session);
                        const canvasRefs = getCanvasAssetReferences();
                        await cleanupUnusedMedia({
                            assets: get().assets,
                            canvasAssetIds: [...canvasRefs.referencedAssetIds()],
                            canvasStorageKeys: [...canvasRefs.referencedStorageKeys()],
                            extra,
                            logKeys,
                        });
                        assertCurrentUserSession(session);
                        await collectGenerationLogStorageKeys(new Set());
                    })().catch((error) => {
                        if (error instanceof DOMException && error.name === "AbortError") return;
                        console.warn("清理未使用本地媒体失败", error);
                    });
                }, 0);
            },
        }),
        {
            name: ASSET_STORE_KEY,
            storage: assetStorage,
            partialize: (state) => ({ assets: state.assets }) as StorageValue<AssetStore>["state"],
            onRehydrateStorage: () => () => {
                useAssetStore.setState({ accountAssetsReady: !(useUserStore.getState().user?.id ?? "") });
            },
        },
    ),
);

export const assetStatePort: AssetStatePort = {
    getAssets: () => useAssetStore.getState().assets,
    updateAssets: (updater) => {
        const current = useAssetStore.getState().assets;
        const next = updater(current);
        if (next !== current) useAssetStore.setState({ assets: next });
    },
    addAsset: (asset) => useAssetStore.getState().addAsset(asset),
    addGenerationAsset: (effectKey, asset, signal) => useAssetStore.getState().addGenerationAsset(effectKey, asset, signal),
    updateAsset: (id, patch) => useAssetStore.getState().updateAsset(id, patch),
    removeAssets: (ids) => useAssetStore.getState().removeAssets(ids),
    applyRemoteRevisions: (revisions) => applyRemoteAssetRevisions(revisions),
    hydrateRemoteAssets: (items, options) => hydrateRemoteAssetsIntoStore(items, options),
    adoptCanonicalAsset: (oldId, canonical) => adoptCanonicalAssetInStore(oldId, canonical),
    setAccountAssetsReady: (ready) => useAssetStore.setState({ accountAssetsReady: ready }),
    subscribe: (listener) =>
        useAssetStore.subscribe((state, previous) => {
            if (state.assets !== previous.assets) listener(state.assets);
        }),
    getTombstones: (scope) => getObservedAssetTombstones(scope),
    readTombstones: async (scope) => {
        await flushAssetStorePersistence();
        const document = parseAssetStorageDocumentRecovering(await scopedIndexedDbStorage(scope).getItem(ASSET_STORE_KEY)).document;
        recordAssetStorageDocument(scope, document);
        return { ...document.tombstones.assets };
    },
    flushPersistence: () => flushAssetStorePersistence(),
};

// 素材库通过端口声明受保护的本地媒体 key，删除工具只清理未被引用的 Blob。
registerProtectedMediaKeyProvider("media", () =>
    useAssetStore
        .getState()
        .assets.map((asset) => (asset.kind === "video" || asset.kind === "audio" ? asset.data.storageKey : null))
        .filter((key): key is string => Boolean(key)),
);
registerProtectedMediaKeyProvider("image", () =>
    useAssetStore
        .getState()
        .assets.map((asset) => (asset.kind !== "text" ? asset.data.storageKey : null))
        .filter((key): key is string => Boolean(key)),
);
