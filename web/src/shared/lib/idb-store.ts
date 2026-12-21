import { openDB, type IDBPDatabase } from "idb";

/**
 * 统一 IndexedDB 键值存储封装（严格持久化）：
 * - 每个逻辑 store 使用独立数据库（`<name>::<storeName>`）与单个 `kv` object store；
 * - 打开/读写/删除失败一律抛出 `StorageError`，不再静默 fallback 假成功；
 * - 仅显式可选 UI 偏好可使用 `tryGet`/`trySet` 并在调用处上报状态；
 * - 所有数据仍由上层按账号 scope 添加 key 前缀隔离。
 */
export class StorageError extends Error {
    readonly operation: string;
    readonly cause?: unknown;

    constructor(message: string, operation: string, cause?: unknown) {
        super(message);
        this.name = "StorageError";
        this.operation = operation;
        this.cause = cause;
    }
}

type IdbKeyValueStore = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T>;
    removeItem(key: string): Promise<void>;
    clear(): Promise<void>;
    keys(): Promise<string[]>;
    iterate<T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U): Promise<U>;
    /** 可选 UI 偏好读取：失败返回 null 且不抛出，调用方需自行展示降级状态。 */
    tryGet<T>(key: string): Promise<T | null>;
    /** 可选 UI 偏好写入：失败返回 false 且不抛出，调用方需自行展示降级状态。 */
    trySet<T>(key: string, value: T): Promise<boolean>;
};

const KV_STORE = "kv";
const databases = new Map<string, { opening: Promise<IDBPDatabase> }>();

function openKeyValueDb(databaseName: string): Promise<IDBPDatabase> {
    const existing = databases.get(databaseName);
    if (existing) return existing.opening;
    const opening = openDB(databaseName, 1, {
        upgrade(db) {
            if (!db.objectStoreNames.contains(KV_STORE)) db.createObjectStore(KV_STORE);
        },
    }).catch((error) => {
        databases.delete(databaseName);
        throw new StorageError("IndexedDB 打开失败", "open", error);
    });
    databases.set(databaseName, { opening });
    return opening;
}

export function createIdbStore(name: string, storeName: string): IdbKeyValueStore {
    const databaseName = `${name}::${storeName}`;
    const run = async <T>(operation: string, effect: (db: IDBPDatabase) => Promise<T>): Promise<T> => {
        let db: IDBPDatabase;
        try {
            db = await openKeyValueDb(databaseName);
        } catch (error) {
            if (error instanceof StorageError) throw error;
            throw new StorageError("IndexedDB 打开失败", operation, error);
        }
        try {
            return await effect(db);
        } catch (error) {
            if (error instanceof StorageError) throw error;
            throw new StorageError("IndexedDB 操作失败", operation, error);
        }
    };
    const store: IdbKeyValueStore = {
        getItem: <T>(key: string) => run<T | null>("get", async (db) => ((await db.get(KV_STORE, key)) as T | undefined) ?? null),
        setItem: async <T>(key: string, value: T) => {
            await run("put", async (db) => {
                await db.put(KV_STORE, value, key);
            });
            return value;
        },
        removeItem: async (key: string) => {
            await run("delete", async (db) => {
                await db.delete(KV_STORE, key);
            });
        },
        clear: async () => {
            await run("clear", async (db) => {
                await db.clear(KV_STORE);
            });
        },
        keys: () =>
            run<string[]>("keys", async (db) => {
                const keys = await db.getAllKeys(KV_STORE);
                return keys.map((key) => String(key));
            }),
        iterate: <T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U) =>
            run<U>("iterate", async (db) => {
                // 批量读取 key 与 value（IndexedDB 按 key 顺序返回，二者一一对应），避免 N+1 次 get。
                const [keys, values] = await Promise.all([db.getAllKeys(KV_STORE), db.getAll(KV_STORE)]);
                let index = 0;
                let result: U | undefined;
                const count = Math.min(keys.length, values.length);
                for (let i = 0; i < count; i += 1) {
                    const value = values[i] as T | undefined;
                    if (value === undefined) continue;
                    index += 1;
                    result = iteratorCallback(value, String(keys[i]), index);
                }
                return result as U;
            }),
        tryGet: async <T>(key: string): Promise<T | null> => {
            try {
                return await store.getItem<T>(key);
            } catch {
                return null;
            }
        },
        trySet: async <T>(key: string, value: T): Promise<boolean> => {
            try {
                await store.setItem(key, value);
                return true;
            } catch {
                return false;
            }
        },
    };
    return store;
}

/** 测试/账号清理后可主动释放数据库连接缓存。 */
export function resetIdbStoreConnections() {
    databases.clear();
}
