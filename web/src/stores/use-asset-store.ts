"use client";

import { create } from "zustand";
import { persist, type PersistStorage, type StorageValue } from "zustand/middleware";
import { nanoid } from "nanoid";

import { collectGenerationLogStorageKeys, listGenerationLogStorageKeys } from "@/lib/asset-storage-refs";
import { parseAssetRecord } from "@/lib/asset-record";
import type { AssetGenerationInfo } from "@/lib/asset-generation";
import { parseAssetStorageDocumentRecovering, rebaseAssetSnapshot, serializeAssetStorageDocument, type AssetStorageDocument } from "@/lib/asset-storage-revision";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import { flushGenerationAssetStorageLocks, insertOrReturnGenerationAsset, withGenerationAssetStorageLock } from "@/services/generation-asset-repository";
import { cleanupUnusedMedia, resolveMediaUrl } from "@/services/file-storage";
import { cleanupUnusedImages, resolveImageUrl, uploadImage } from "@/services/image-storage";
import { useUserStore } from "@/stores/use-user-store";

export type { AssetCategory } from "@/lib/asset-category";

export type AssetKind = "text" | "image" | "video" | "audio";
export type AssetStatus = "draft" | "review" | "confirmed" | "archived";
export type TextAsset = AssetBase<"text"> & { data: { content: string } };
export type ImageAsset = AssetBase<"image"> & { data: { dataUrl: string; storageKey?: string; width: number; height: number; bytes: number; mimeType: string } };
export type VideoAsset = AssetBase<"video"> & { data: { url: string; storageKey?: string; width: number; height: number; durationMs?: number; bytes: number; mimeType: string } };
export type AudioAsset = AssetBase<"audio"> & { data: { url: string; storageKey?: string; bytes?: number; mimeType: string; durationMs?: number } };
export type Asset = TextAsset | ImageAsset | VideoAsset | AudioAsset;
export type NewAsset =
    | Omit<TextAsset, "id" | "createdAt" | "updatedAt">
    | Omit<ImageAsset, "id" | "createdAt" | "updatedAt">
    | Omit<VideoAsset, "id" | "createdAt" | "updatedAt">
    | Omit<AudioAsset, "id" | "createdAt" | "updatedAt">;

type AssetBase<T extends AssetKind> = {
    id: string;
    kind: T;
    title: string;
    coverUrl: string;
    tags: string[];
    folderId?: string;
    category?: string;
    status?: AssetStatus;
    source?: string;
    note?: string;
    generation?: AssetGenerationInfo;
    createdAt: string;
    updatedAt: string;
    metadata?: Record<string, unknown>;
};

type AssetStore = {
    assets: Asset[];
    accountAssetsReady: boolean;
    addAsset: (asset: NewAsset) => string;
    addGenerationAsset: (effectKey: string, asset: NewAsset, signal?: AbortSignal) => Promise<string>;
    updateAsset: (id: string, patch: Partial<Omit<Asset, "id" | "createdAt">>) => void;
    removeAsset: (id: string) => Promise<void>;
    removeAssets: (ids: string[]) => Promise<void>;
    stopAccountAssetSync: () => void;
    cleanupImages: (extra?: unknown, storageKeys?: ReadonlyMap<string, string>, ownerToken?: string) => void;
};

export const ASSET_STORE_KEY = "mfncanvas:asset_store";

type PersistedAssetState = Pick<AssetStore, "assets">;
type ObservedAssetPersist = { assets: Asset[]; revision: number };
type QueuedAssetPersist = { name: string; scope: string; baseAssets: Asset[]; baseRevision: number; assets: Asset[]; token: number };

let isHydratingAccountAssets = false;
let suppressAssetStorePersistence = 0;
const assetMemoryStates = new Map<string, PersistedAssetState>();
const observedAssetPersists = new Map<string, ObservedAssetPersist>();
const queuedAssetPersists = new Map<string, QueuedAssetPersist>();
const assetPersistTokens = new Map<string, number>();
const assetOperations = new Set<Promise<unknown>>();
const generationAssetFailures = new Map<string, unknown>();
const generationAssetDefaults = new Map<string, Map<string, Asset>>();

export function generationAssetIdSync(effectKey: string) {
    return `generation_${effectKey}`;
}

export async function generationAssetId(effectKey: string) {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(effectKey));
    return `generation_${Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("")}`;
}

function recordAssetStorageDocument(scope: string, document: AssetStorageDocument) {
    observedAssetPersists.set(scope, { assets: document.state.assets, revision: document.storageRevision });
}

export function withAssetStorePersistenceSuppressed<T>(operation: () => T) {
    suppressAssetStorePersistence += 1;
    try {
        return operation();
    } finally {
        suppressAssetStorePersistence -= 1;
    }
}

async function commitPendingAssetStorePersistenceLocked(scope: string) {
    const storage = localForageStorageForScope(scope);
    let committed: AssetStorageDocument | null = null;
    while (true) {
        const queued = queuedAssetPersists.get(scope);
        if (!queued) return committed;
        const recovery = parseAssetStorageDocumentRecovering(await storage.getItem(queued.name), queued.baseAssets);
        const rebased = rebaseAssetSnapshot({ document: recovery.document, baseAssets: queued.baseAssets, localAssets: queued.assets, baseRevision: queued.baseRevision });
        await storage.setItem(queued.name, serializeAssetStorageDocument(rebased));
        committed = rebased;
        recordAssetStorageDocument(scope, rebased);
        const latest = queuedAssetPersists.get(scope);
        if (!latest || latest.token === queued.token) {
            if (latest?.token === queued.token) queuedAssetPersists.delete(scope);
            return committed;
        }
        latest.baseAssets = queued.assets;
        latest.baseRevision = rebased.storageRevision;
    }
}

async function writeQueuedAssetPersist(scope: string) {
    await withGenerationAssetStorageLock(scope, () => commitPendingAssetStorePersistenceLocked(scope));
}

async function readPersistedAssetDocumentForScope(scope: string) {
    return parseAssetStorageDocumentRecovering(await localForageStorageForScope(scope).getItem(ASSET_STORE_KEY)).document;
}

function trackAssetOperation<T>(operation: Promise<T>) {
    assetOperations.add(operation);
    const cleanup = () => assetOperations.delete(operation);
    void operation.then(cleanup, cleanup);
    return operation;
}

function persistAssetState(name: string, value: StorageValue<AssetStore>) {
    const scope = getActiveUserScope();
    const nextAssets = value.state.assets.map((asset) => parseAssetRecord(asset));
    const queued = queuedAssetPersists.get(scope);
    const observed = observedAssetPersists.get(scope);
    const baseAssets = assetMemoryStates.get(scope)?.assets ?? observed?.assets ?? [];
    assetMemoryStates.set(scope, { assets: nextAssets });
    if (suppressAssetStorePersistence) return;
    const token = (assetPersistTokens.get(scope) ?? 0) + 1;
    assetPersistTokens.set(scope, token);
    queuedAssetPersists.set(scope, { name, scope, baseAssets: queued?.baseAssets ?? baseAssets, baseRevision: queued?.baseRevision ?? observed?.revision ?? 0, assets: nextAssets, token });
    if (!isHydratingAccountAssets) {
        void import("@/services/user-data-sync").then(({ scheduleRemoteUserDataSync }) => scheduleRemoteUserDataSync());
    }
    return trackAssetOperation(writeQueuedAssetPersist(scope));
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
        const value = await localForageStorageForScope(scope).getItem(name);
        if (!value) {
            assetMemoryStates.set(scope, { assets: [] });
            observedAssetPersists.set(scope, { assets: [], revision: 0 });
            return null;
        }
        const recovery = parseAssetStorageDocumentRecovering(value);
        const assets = await Promise.all(recovery.document.state.assets.map((asset) => normalizePersistedAsset(asset)));
        const hydratedDocument = { ...recovery.document, state: { assets } };
        assetMemoryStates.set(scope, { assets });
        recordAssetStorageDocument(scope, hydratedDocument);
        return hydratedDocument as unknown as StorageValue<AssetStore>;
    },
    setItem: persistAssetState,
    removeItem: (name) => localForageStorageForScope(getActiveUserScope()).removeItem(name),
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

export async function applyRemoteAssetRevisions(revisions: Array<{ id: string; updatedAt: string }>) {
    isHydratingAccountAssets = true;
    try {
        const remoteUpdatedAt = new Map(
            (revisions || [])
                .filter((item) => item?.id)
                .map((item) => [item.id, item.updatedAt || ""]),
        );
        const next: Asset[] = [];
        for (const localAsset of useAssetStore.getState().assets) {
            const remoteAt = remoteUpdatedAt.get(localAsset.id);
            if (remoteAt === undefined) {
                next.push(localAsset);
                continue;
            }
            const localAt = Date.parse(localAsset.updatedAt || "");
            const remoteAtMs = Date.parse(remoteAt);
            if (!Number.isFinite(remoteAtMs) || (Number.isFinite(localAt) && localAt > remoteAtMs)) next.push(localAsset);
        }
        useAssetStore.setState({ assets: next, accountAssetsReady: true });
        await flushAssetStorePersistence();
    } finally {
        isHydratingAccountAssets = false;
    }
}

export const useAssetStore = create<AssetStore>()(
    persist(
        (set, get) => ({
            assets: [],
            accountAssetsReady: false,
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
                                await localForageStorageForScope(scope).setItem(ASSET_STORE_KEY, serializeAssetStorageDocument(nextDocument));
                                persistedDocument = nextDocument;
                                recordAssetStorageDocument(scope, nextDocument);
                            },
                        });
                        void import("@/services/user-data-sync").then(({ scheduleRemoteUserDataSync }) => scheduleRemoteUserDataSync());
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
                const removedIds = new Set(ids);
                set((state) => ({ assets: state.assets.filter((asset) => !removedIds.has(asset.id)) }));
                await flushAssetStorePersistence();
            },
            stopAccountAssetSync: () => {
                set({ accountAssetsReady: false });
            },
            cleanupImages: (extra, storageKeys, ownerToken) => {
                window.setTimeout(async () => {
                    const { useCanvasStore } = await import("@/app/(user)/canvas/stores/use-canvas-store");
                    const { loadLocalAgentSkills, useAgentSkillStore } = await import("@/stores/use-agent-skill-store");
                    const logKeys = await listGenerationLogStorageKeys();
                    try {
                        await useAgentSkillStore.getState().loadSkills();
                        const skillStore = useAgentSkillStore.getState();
                        const localSkills = useUserStore.getState().token ? await loadLocalAgentSkills() : [];
                        await cleanupUnusedImages({ assets: get().assets, projects: useCanvasStore.getState().projects, skills: [...skillStore.systemSkills, ...skillStore.userSkills, ...localSkills], extra, logKeys }, storageKeys, ownerToken);
                    } catch (error) {
                        console.error("Error gathering Skill keys in cleanupImages", error);
                    }
                    await cleanupUnusedMedia({ assets: get().assets, projects: useCanvasStore.getState().projects, extra, logKeys });
                    await collectGenerationLogStorageKeys(new Set());
                }, 0);
            },
        }),
        {
            name: ASSET_STORE_KEY,
            storage: assetStorage,
            partialize: (state) => ({ assets: state.assets }) as StorageValue<AssetStore>["state"],
            onRehydrateStorage: () => () => {
                useAssetStore.setState({ accountAssetsReady: !useUserStore.getState().token });
            },
        },
    ),
);
