import { create } from "zustand";

import {
    createUserKnowledgeEntries,
    createUserKnowledgeSource,
    deleteUserKnowledgeEntry,
    deleteUserKnowledgeSource,
    fetchUserKnowledgeEntries,
    fetchUserKnowledgeSources,
    updateUserKnowledgeEntry,
    updateUserKnowledgeSource,
    type CreateUserKnowledgeEntryPayload,
    type CreateUserKnowledgeSourcePayload,
    type UpdateUserKnowledgeEntryPayload,
    type UpdateUserKnowledgeSourcePayload,
} from "@/shared/api/knowledge";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { useUserStore } from "@/shared/stores/use-user-store";
import type {
    KnowledgeEntryItem,
    KnowledgePreset,
    KnowledgeProjectMountPref,
    KnowledgeSourceItem,
} from "@/shared/types/knowledge";

const PREF_STORAGE_PREFIX = "mfncanvas:knowledge:mount-prefs:v1";

function prefStorageKey(scope = getActiveUserScope()): string {
    return `${PREF_STORAGE_PREFIX}:${scope || "guest"}`;
}

const DEFAULT_MOUNT_PREF: KnowledgeProjectMountPref = {
    autoSystem: true,
    preset: "auto",
    pinnedSourceIds: [],
};

function readMountPrefs(scope = getActiveUserScope()): Record<string, KnowledgeProjectMountPref> {
    if (typeof window === "undefined") return {};
    try {
        const raw = window.localStorage.getItem(prefStorageKey(scope));
        if (!raw) return {};
        const parsed = JSON.parse(raw) as Record<string, Partial<KnowledgeProjectMountPref>>;
        const out: Record<string, KnowledgeProjectMountPref> = {};
        for (const [k, v] of Object.entries(parsed || {})) {
            if (!v || typeof v !== "object") continue;
            out[k] = {
                autoSystem: v.autoSystem !== false,
                preset: isValidPreset(v.preset) ? v.preset : "auto",
                pinnedSourceIds: Array.isArray(v.pinnedSourceIds)
                    ? v.pinnedSourceIds.filter((id): id is string => typeof id === "string" && id.trim().length > 0)
                    : [],
            };
        }
        return out;
    } catch {
        return {};
    }
}

function writeMountPrefs(prefs: Record<string, KnowledgeProjectMountPref>, scope = getActiveUserScope()) {
    if (typeof window === "undefined") return;
    try {
        const keys = Object.keys(prefs);
        const trimmed = keys.length > 60 ? Object.fromEntries(keys.slice(-60).map((k) => [k, prefs[k]])) : prefs;
        window.localStorage.setItem(prefStorageKey(scope), JSON.stringify(trimmed));
    } catch {
        // 仅轻量 UI 偏好，静默忽略配额限制
    }
}

function isValidPreset(v: unknown): v is KnowledgePreset {
    return v === "auto" || v === "ecommerce_main" || v === "ecommerce_detail" || v === "short_drama";
}

type KnowledgeStore = {
    systemAvailable: boolean;
    systemCount: number;
    userSources: KnowledgeSourceItem[];
    entriesBySource: Record<string, KnowledgeEntryItem[]>;
    mountPrefs: Record<string, KnowledgeProjectMountPref>;
    isLoading: boolean;
    loadingEntriesSourceId: string | null;
    loadSources: (force?: boolean) => Promise<void>;
    loadEntries: (sourceId: string) => Promise<KnowledgeEntryItem[]>;
    createSource: (payload: CreateUserKnowledgeSourcePayload) => Promise<KnowledgeSourceItem>;
    updateSource: (id: string, payload: UpdateUserKnowledgeSourcePayload) => Promise<KnowledgeSourceItem>;
    deleteSource: (id: string) => Promise<void>;
    createEntries: (sourceId: string, payload: CreateUserKnowledgeEntryPayload) => Promise<KnowledgeEntryItem[]>;
    updateEntry: (sourceId: string, entryId: string, payload: UpdateUserKnowledgeEntryPayload) => Promise<KnowledgeEntryItem>;
    deleteEntry: (sourceId: string, entryId: string) => Promise<void>;
    getMountPref: (projectId: string) => KnowledgeProjectMountPref;
    setAutoSystem: (projectId: string, autoSystem: boolean) => void;
    setPreset: (projectId: string, preset: KnowledgePreset) => void;
    togglePinnedSource: (projectId: string, sourceId: string) => void;
};

let loadedUserKey = "";
let inflightLoad: Promise<void> | null = null;

export const useKnowledgeStore = create<KnowledgeStore>((set, get) => ({
    systemAvailable: true,
    systemCount: 0,
    userSources: [],
    entriesBySource: {},
    mountPrefs: readMountPrefs(),
    isLoading: false,
    loadingEntriesSourceId: null,

    loadSources: async (force = false) => {
        const userId = useUserStore.getState().user?.id ?? "";
        const key = userId || "guest";
        const switchedAccount = loadedUserKey !== "" && loadedUserKey !== key;
        if (!force && loadedUserKey === key) return;
        if (!force && !switchedAccount && inflightLoad) {
            await inflightLoad;
            return;
        }
        if (!userId) {
            loadedUserKey = key;
            inflightLoad = null;
            set({
                systemAvailable: true,
                systemCount: 0,
                userSources: [],
                entriesBySource: {},
                loadingEntriesSourceId: null,
                mountPrefs: readMountPrefs(key),
                isLoading: false,
            });
            return;
        }
        set({
            isLoading: true,
            ...(switchedAccount
                ? {
                      userSources: [],
                      entriesBySource: {},
                      loadingEntriesSourceId: null,
                      mountPrefs: readMountPrefs(key),
                  }
                : {}),
        });
        const request = fetchUserKnowledgeSources()
            .then((res) => {
                if ((useUserStore.getState().user?.id ?? "") !== userId) return;
                loadedUserKey = key;
                set({
                    systemAvailable: Boolean(res?.systemAvailable),
                    systemCount: Number(res?.systemCount ?? 0),
                    userSources: Array.isArray(res?.items) ? res.items : [],
                    mountPrefs: readMountPrefs(key),
                });
            })
            .finally(() => {
                if (inflightLoad === request) inflightLoad = null;
                set({ isLoading: false });
            });
        inflightLoad = request;
        return request;
    },

    loadEntries: async (sourceId) => {
        set({ loadingEntriesSourceId: sourceId });
        try {
            const items = await fetchUserKnowledgeEntries(sourceId);
            const list = Array.isArray(items) ? items : [];
            set((state) => ({
                entriesBySource: { ...state.entriesBySource, [sourceId]: list },
            }));
            return list;
        } finally {
            set((state) => ({
                loadingEntriesSourceId: state.loadingEntriesSourceId === sourceId ? null : state.loadingEntriesSourceId,
            }));
        }
    },

    createSource: async (payload) => {
        const created = await createUserKnowledgeSource(payload);
        set((state) => ({
            userSources: [created, ...state.userSources.filter((item) => item.id !== created.id)],
            entriesBySource: { ...state.entriesBySource, [created.id]: [] },
        }));
        return created;
    },

    updateSource: async (id, payload) => {
        const updated = await updateUserKnowledgeSource(id, payload);
        set((state) => ({
            userSources: state.userSources.map((item) => (item.id === id ? updated : item)),
        }));
        return updated;
    },

    deleteSource: async (id) => {
        await deleteUserKnowledgeSource(id);
        set((state) => {
            const nextEntries = { ...state.entriesBySource };
            delete nextEntries[id];
            const nextPrefs: Record<string, KnowledgeProjectMountPref> = {};
            for (const [projectId, pref] of Object.entries(state.mountPrefs)) {
                nextPrefs[projectId] = {
                    ...pref,
                    pinnedSourceIds: pref.pinnedSourceIds.filter((pid) => pid !== id),
                };
            }
            writeMountPrefs(nextPrefs);
            return {
                userSources: state.userSources.filter((item) => item.id !== id),
                entriesBySource: nextEntries,
                mountPrefs: nextPrefs,
            };
        });
    },

    createEntries: async (sourceId, payload) => {
        const created = await createUserKnowledgeEntries(sourceId, payload);
        const list = Array.isArray(created) ? created : [];
        set((state) => {
            const prev = state.entriesBySource[sourceId] ?? [];
            const nextList = [...list, ...prev];
            return {
                entriesBySource: { ...state.entriesBySource, [sourceId]: nextList },
                userSources: state.userSources.map((src) =>
                    src.id === sourceId ? { ...src, entryCount: nextList.length } : src,
                ),
            };
        });
        return list;
    },

    updateEntry: async (sourceId, entryId, payload) => {
        const updated = await updateUserKnowledgeEntry(entryId, payload);
        set((state) => ({
            entriesBySource: {
                ...state.entriesBySource,
                [sourceId]: (state.entriesBySource[sourceId] ?? []).map((item) =>
                    item.id === entryId ? updated : item,
                ),
            },
        }));
        return updated;
    },

    deleteEntry: async (sourceId, entryId) => {
        await deleteUserKnowledgeEntry(entryId);
        set((state) => {
            const nextList = (state.entriesBySource[sourceId] ?? []).filter((item) => item.id !== entryId);
            return {
                entriesBySource: { ...state.entriesBySource, [sourceId]: nextList },
                userSources: state.userSources.map((src) =>
                    src.id === sourceId ? { ...src, entryCount: nextList.length } : src,
                ),
            };
        });
    },

    getMountPref: (projectId) => {
        const pref = get().mountPrefs[projectId];
        return pref ?? DEFAULT_MOUNT_PREF;
    },

    setAutoSystem: (projectId, autoSystem) => {
        set((state) => {
            const cur = state.mountPrefs[projectId] ?? DEFAULT_MOUNT_PREF;
            const nextPrefs = { ...state.mountPrefs, [projectId]: { ...cur, autoSystem } };
            writeMountPrefs(nextPrefs);
            return { mountPrefs: nextPrefs };
        });
    },

    setPreset: (projectId, preset) => {
        set((state) => {
            const cur = state.mountPrefs[projectId] ?? DEFAULT_MOUNT_PREF;
            const nextPrefs = { ...state.mountPrefs, [projectId]: { ...cur, preset } };
            writeMountPrefs(nextPrefs);
            return { mountPrefs: nextPrefs };
        });
    },

    togglePinnedSource: (projectId, sourceId) => {
        set((state) => {
            const cur = state.mountPrefs[projectId] ?? DEFAULT_MOUNT_PREF;
            const exists = cur.pinnedSourceIds.includes(sourceId);
            const pinnedSourceIds = exists
                ? cur.pinnedSourceIds.filter((id) => id !== sourceId)
                : [...cur.pinnedSourceIds, sourceId];
            const nextPrefs = { ...state.mountPrefs, [projectId]: { ...cur, pinnedSourceIds } };
            writeMountPrefs(nextPrefs);
            return { mountPrefs: nextPrefs };
        });
    },
}));
