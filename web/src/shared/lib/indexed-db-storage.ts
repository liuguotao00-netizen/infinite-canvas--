import type { StateStorage } from "zustand/middleware";

import { createIdbStore, StorageError } from "@/shared/lib/idb-store";
import { STORAGE_PERSISTENCE_FAILED_EVENT } from "@/shared/lib/storage-events";
import { assertCurrentUserSession, captureUserSession, isUserScopedPersistenceSuppressed, scopedStorageKey } from "@/shared/lib/user-scope";

const appStateStore = createIdbStore("mfncanvas", "app_state");

function browserStorageAvailable(): boolean {
    return typeof window !== "undefined";
}

function reportPersistenceFailure(operation: string, error: unknown) {
    console.error("IndexedDB 持久化失败", { operation, error });
    if (typeof window === "undefined") return;
    window.dispatchEvent(
        new CustomEvent(STORAGE_PERSISTENCE_FAILED_EVENT, {
            detail: error instanceof Error ? error.message : `${operation} failed`,
        }),
    );
}

/** 严格存储：失败抛 StorageError，供 durable 文档/素材/历史等显式调用方处理。 */
export function scopedIndexedDbStorage(scope?: string): StateStorage & {
    keys(): Promise<string[]>;
    setItems(entries: Array<[string, string]>): Promise<void>;
} {
    const keyFor = (name: string) => scopedStorageKey(name, scope);
    return {
        getItem: async (name) => {
            if (!browserStorageAvailable()) throw new StorageError("IndexedDB 不可用", "get");
            const session = captureUserSession(true);
            try {
                const value = await appStateStore.getItem<string>(scopedStorageKey(name, scope ?? session.scope));
                assertCurrentUserSession(session, true);
                return value || null;
            } catch (error) {
                assertCurrentUserSession(session, true);
                throw error;
            }
        },
        setItem: async (name, value) => {
            if (!browserStorageAvailable()) throw new StorageError("IndexedDB 不可用", "put");
            if (isUserScopedPersistenceSuppressed()) return;
            await appStateStore.setItem(keyFor(name), value);
        },
        setItems: async (entries) => {
            if (!browserStorageAvailable()) throw new StorageError("IndexedDB 不可用", "put");
            if (isUserScopedPersistenceSuppressed()) return;
            await appStateStore.setItems(entries.map(([name, value]) => [keyFor(name), value]));
        },
        removeItem: async (name) => {
            if (!browserStorageAvailable()) throw new StorageError("IndexedDB 不可用", "delete");
            if (isUserScopedPersistenceSuppressed()) return;
            await appStateStore.removeItem(keyFor(name));
        },
        keys: async () => {
            if (!browserStorageAvailable()) throw new StorageError("IndexedDB 不可用", "keys");
            const session = captureUserSession(true);
            const suffix = `:user:${scope ?? session.scope}`;
            try {
                const keys = await appStateStore.keys();
                assertCurrentUserSession(session, true);
                return keys.filter((key) => key.endsWith(suffix)).map((key) => key.slice(0, key.length - suffix.length));
            } catch (error) {
                assertCurrentUserSession(session, true);
                throw error;
            }
        },
    };
}

/** zustand persist 适配器：持久化失败上报事件与日志后继续抛出，禁止假成功。 */
export const indexedDbStorage: StateStorage = (() => {
    const strict = scopedIndexedDbStorage();
    return {
        getItem: async (name) => {
            try {
                return await strict.getItem(name);
            } catch (error) {
                reportPersistenceFailure("get", error);
                throw error;
            }
        },
        setItem: async (name, value) => {
            try {
                await strict.setItem(name, value);
            } catch (error) {
                reportPersistenceFailure("put", error);
                throw error;
            }
        },
        removeItem: async (name) => {
            try {
                await strict.removeItem(name);
            } catch (error) {
                reportPersistenceFailure("delete", error);
                throw error;
            }
        },
    };
})();
