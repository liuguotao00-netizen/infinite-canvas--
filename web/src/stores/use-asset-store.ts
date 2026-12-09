"use client";

import { create } from "zustand";

import { nanoid } from "nanoid";
import { collectGenerationLogStorageKeys, listGenerationLogStorageKeys } from "@/lib/asset-storage-refs";
import { localForageStorage } from "@/lib/localforage-storage";
import { cleanupUnusedImages, resolveImageUrl, uploadImage } from "@/services/image-storage";
import { cleanupUnusedMedia, resolveMediaUrl } from "@/services/file-storage";
import { deleteUserAssetRows, fetchUserAssets, saveUserAssetRow } from "@/services/api/user-config";
import { useUserStore } from "@/stores/use-user-store";

export type AssetKind = "text" | "image" | "video" | "audio";
export type TextAsset = AssetBase<"text"> & { data: { content: string } };
export type ImageAsset = AssetBase<"image"> & { data: { dataUrl: string; storageKey?: string; width: number; height: number; bytes: number; mimeType: string } };
export type VideoAsset = AssetBase<"video"> & { data: { url: string; storageKey?: string; width: number; height: number; bytes: number; mimeType: string } };
export type AudioAsset = AssetBase<"audio"> & { data: { url: string; storageKey?: string; bytes?: number; mimeType: string; durationMs?: number } };
export type Asset = TextAsset | ImageAsset | VideoAsset | AudioAsset;

type AssetBase<T extends AssetKind> = {
    id: string;
    kind: T;
    title: string;
    coverUrl: string;
    tags: string[];
    category?: string;
    source?: string;
    createdAt: string;
    updatedAt: string;
    metadata?: Record<string, unknown>;
};

type AssetStore = {
    assets: Asset[];
    accountAssetsReady: boolean;
    addAsset: (asset: Omit<Asset, "id" | "createdAt" | "updatedAt">) => string;
    updateAsset: (id: string, patch: Partial<Omit<Asset, "id" | "createdAt">>) => void;
    removeAsset: (id: string) => void;
    hydrateAccountAssets: (token: string) => Promise<void>;
    rebindAccountAssetToken: (token: string) => void;
    syncAccountAssets: (token: string) => Promise<void>;
    stopAccountAssetSync: () => void;
    cleanupImages: (extra?: unknown, storageKeys?: ReadonlyMap<string, string>, ownerToken?: string) => void;
};

const LEGACY_ASSET_STORE_KEY = "mfncanvas:asset_store";
let activeAssetSyncToken = "";
let isHydratingAccountAssets = false;
let syncTimer: number | null = null;

function assetFromRowPayload(payload: string, fallback: { id: string; kind: string; title: string; coverUrl?: string; category?: string; tags?: string[]; createdAt: string; updatedAt: string }): Asset | null {
    try {
        const parsed = JSON.parse(payload) as Asset;
        if (parsed && typeof parsed === "object" && parsed.kind) return parsed;
    } catch {
        /* ignore */
    }
    if (fallback.kind === "text") {
        return {
            id: fallback.id,
            kind: "text",
            title: fallback.title,
            coverUrl: fallback.coverUrl || "",
            tags: fallback.tags || [],
            category: fallback.category,
            createdAt: fallback.createdAt,
            updatedAt: fallback.updatedAt,
            data: { content: payload },
        };
    }
    return null;
}

async function resolveStoredAsset(asset: Asset): Promise<Asset> {
    if (asset.kind === "video" && asset.data.storageKey) return { ...asset, data: { ...asset.data, url: await resolveMediaUrl(asset.data.storageKey, asset.data.url) } };
    if (asset.kind === "audio" && asset.data.storageKey) return { ...asset, data: { ...asset.data, url: await resolveMediaUrl(asset.data.storageKey, asset.data.url) } };
    if (asset.kind !== "image") return asset;
    if (asset.data.storageKey)
        return {
            ...asset,
            coverUrl: asset.coverUrl.startsWith("blob:") ? await resolveImageUrl(asset.data.storageKey, asset.coverUrl) : asset.coverUrl,
            data: { ...asset.data, dataUrl: await resolveImageUrl(asset.data.storageKey, asset.data.dataUrl) },
        };
    if (!asset.data.dataUrl.startsWith("data:image/")) return asset;
    const image = await uploadImage(asset.data.dataUrl);
    return { ...asset, coverUrl: asset.coverUrl.startsWith("data:image/") ? image.url : asset.coverUrl, data: { ...asset.data, dataUrl: image.url, storageKey: image.storageKey, bytes: image.bytes, mimeType: image.mimeType } };
}

export const useAssetStore = create<AssetStore>((set, get) => ({
    assets: [],
    accountAssetsReady: false,
    addAsset: (asset) => {
        const now = new Date().toISOString();
        const id = nanoid();
        set((state) => ({ assets: [{ ...asset, id, createdAt: now, updatedAt: now } as Asset, ...state.assets] }));
        scheduleAssetSync(get);
        return id;
    },
    updateAsset: (id, patch) =>
        set((state) => {
            const assets = state.assets.map((asset) => (asset.id === id ? ({ ...asset, ...patch, updatedAt: new Date().toISOString() } as Asset) : asset));
            window.setTimeout(() => scheduleAssetSync(get), 0);
            return { assets };
        }),
    removeAsset: (id) =>
        set((state) => {
            const deletedAsset = state.assets.find((asset) => asset.id === id);
            const assets = state.assets.filter((asset) => asset.id !== id);

            if (deletedAsset && deletedAsset.kind !== "text" && deletedAsset.data.storageKey) {
                const key = deletedAsset.data.storageKey;
                window.setTimeout(async () => {
                    const { useCanvasStore } = await import("@/app/(user)/canvas/stores/use-canvas-store");
                    const usedKeys = new Set<string>();
                    assets.forEach((a) => {
                        if (a.kind !== "text" && a.data.storageKey) usedKeys.add(a.data.storageKey);
                    });
                    const projects = useCanvasStore.getState().projects;
                    const { collectImageStorageKeys } = await import("@/services/image-storage");
                    const { collectMediaStorageKeys } = await import("@/services/file-storage");
                    collectImageStorageKeys(projects, usedKeys);
                    collectMediaStorageKeys(projects, usedKeys);
                    await collectGenerationLogStorageKeys(usedKeys);

                    if (!usedKeys.has(key)) {
                        if (key.startsWith("image:") || key.startsWith("server:")) {
                            const { deleteStoredImages } = await import("@/services/image-storage");
                            await deleteStoredImages([key]);
                        }
                        if (key.startsWith("file:") || key.startsWith("video:") || key.startsWith("server:")) {
                            const { deleteStoredMedia } = await import("@/services/file-storage");
                            await deleteStoredMedia([key]);
                        }
                    }
                }, 0);
            }

            window.setTimeout(() => {
                if (activeAssetSyncToken) {
                    void deleteUserAssetRows(activeAssetSyncToken, [id]).catch(() => {});
                }
                scheduleAssetSync(get);
            }, 0);
            return { assets };
        }),
    hydrateAccountAssets: async (token) => {
        if (!token) return;
        activeAssetSyncToken = token;
        isHydratingAccountAssets = true;
        set({ accountAssetsReady: false });
        void Promise.resolve(localForageStorage.removeItem(LEGACY_ASSET_STORE_KEY)).catch(() => undefined);
        try {
            const remote = await fetchUserAssets(token);
            const remoteAssets = (
                await Promise.all(
                    (remote.items || []).map(async (row) => {
                        const asset = assetFromRowPayload(row.payload, row);
                        if (!asset) return null;
                        if (asset.kind === "image" && asset.data.storageKey?.startsWith("image:")) return resolveStoredAsset(asset);
                        return asset;
                    }),
                )
            ).filter(Boolean) as Asset[];
            set({ assets: remoteAssets });
        } catch {
            set({ assets: [] });
        } finally {
            isHydratingAccountAssets = false;
            set({ accountAssetsReady: true });
        }
    },
    rebindAccountAssetToken: (token) => {
        if (token) activeAssetSyncToken = token;
    },
    syncAccountAssets: async (token) => {
        if (!token || token !== activeAssetSyncToken) return;
        for (const asset of get().assets) {
            await saveUserAssetRow(token, {
                id: asset.id,
                kind: asset.kind,
                title: asset.title,
                coverUrl: asset.coverUrl,
                category: asset.category,
                tags: asset.tags,
                payload: asset,
            });
        }
    },
    stopAccountAssetSync: () => {
        activeAssetSyncToken = "";
        if (syncTimer) window.clearTimeout(syncTimer);
        syncTimer = null;
        set({ assets: [], accountAssetsReady: false });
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
        }, 0);
    },
}));

function scheduleAssetSync(get: () => AssetStore) {
    if (isHydratingAccountAssets || !activeAssetSyncToken || typeof window === "undefined") return;
    if (syncTimer) window.clearTimeout(syncTimer);
    syncTimer = window.setTimeout(() => {
        void get().syncAccountAssets(activeAssetSyncToken).catch(() => {});
    }, 600);
}