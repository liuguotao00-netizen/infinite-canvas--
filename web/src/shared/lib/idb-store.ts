import { openDB, type IDBPDatabase } from "idb";

const QUOTA_ERROR_NAMES = new Set(["QuotaExceededError", "NS_ERROR_DOM_QUOTA_REACHED"]);

/** 精准识别 IndexedDB / 浏览器存储配额耗尽异常（递归检查嵌套 cause）。 */
export function isQuotaExceededError(error: unknown, depth = 0): boolean {
    if (!error || depth > 4) return false;
    if (error instanceof StorageError) return error.isQuotaExceeded;
    if (typeof error === "object") {
        const candidate = error as { name?: unknown; code?: unknown; message?: unknown; cause?: unknown };
        if (typeof candidate.name === "string" && QUOTA_ERROR_NAMES.has(candidate.name)) return true;
        if (candidate.code === 22 || candidate.code === 1014) return true;
        if (typeof candidate.message === "string" && /QuotaExceededError|NS_ERROR_DOM_QUOTA_REACHED/i.test(candidate.message)) return true;
        if (candidate.cause) return isQuotaExceededError(candidate.cause, depth + 1);
    }
    return false;
}

/**
 * 统一 IndexedDB 键值存储封装（严格持久化）：
 * - 每个逻辑 store 使用独立数据库（`<name>::<storeName>`）与单个 `kv` object store；
 * - 打开/读写/删除失败一律抛出 `StorageError`，显式暴露 `isQuotaExceeded`；
 * - 仅显式可选 UI 偏好可使用 `tryGet`/`trySet` 并在调用处上报状态；
 * - 所有数据仍由上层按账号 scope 添加 key 前缀隔离。
 */
export class StorageError extends Error {
    readonly operation: string;
    readonly cause?: unknown;
    readonly isQuotaExceeded: boolean;

    constructor(message: string, operation: string, cause?: unknown) {
        super(message);
        this.name = "StorageError";
        this.operation = operation;
        this.cause = cause;
        this.isQuotaExceeded = isQuotaExceededError(cause);
    }
}

type IdbKeyValueStore = {
    getItem<T>(key: string): Promise<T | null>;
    setItem<T>(key: string, value: T): Promise<T>;
    /** 多键写入：真实 IndexedDB 单事务原子提交，任一键失败整体回滚。 */
    setItems(entries: Array<[string, string]>): Promise<void>;
    removeItem(key: string): Promise<void>;
    /** 分批删除指定键，避免大量删除时一次并发打开过多事务或加载 Blob 进内存。 */
    removeItems(keys: readonly string[], batchSize?: number): Promise<void>;
    clear(): Promise<void>;
    keys(): Promise<string[]>;
    /** 仅基于 IDBObjectStore.getAllKeys() 列举全部键，不读取 value/Blob，避免全库清理触发 OOM。 */
    listKeys(): Promise<string[]>;
    iterate<T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U): Promise<U>;
    /** 可选 UI 偏好读取：失败返回 null 且不抛出，调用方需自行展示降级状态。 */
    tryGet<T>(key: string): Promise<T | null>;
    /** 可选 UI 偏好写入：失败返回 false 且不抛出，调用方需自行展示降级状态。 */
    trySet<T>(key: string, value: T): Promise<boolean>;
};

const KV_STORE = "kv";
const DEFAULT_DELETE_BATCH_SIZE = 50;
type CachedDbEntry = {
    opening: Promise<IDBPDatabase>;
    db?: IDBPDatabase;
    closed: boolean;
    dbClosed: boolean;
};
const databases = new Map<string, CachedDbEntry>();

function safeCloseEntry(entry: CachedDbEntry, db = entry.db) {
    if (entry.dbClosed || !db || typeof db.close !== "function") return;
    entry.dbClosed = true;
    try {
        db.close();
    } catch {
        // 已关闭或测试桩对象无须重复报错。
    }
}

function openKeyValueDb(databaseName: string): Promise<IDBPDatabase> {
    const existing = databases.get(databaseName);
    if (existing && !existing.closed) return existing.opening;
    const entry: CachedDbEntry = {
        opening: Promise.resolve(null as unknown as IDBPDatabase),
        closed: false,
        dbClosed: false,
    };
    const opening = openDB(databaseName, 1, {
        upgrade(db) {
            if (!db.objectStoreNames.contains(KV_STORE)) db.createObjectStore(KV_STORE);
        },
        blocking() {
            if (databases.get(databaseName) === entry) databases.delete(databaseName);
            entry.closed = true;
            safeCloseEntry(entry);
        },
        terminated() {
            if (databases.get(databaseName) === entry) databases.delete(databaseName);
            entry.closed = true;
        },
    })
        .then((db) => {
            entry.db = db;
            if (entry.closed || databases.get(databaseName) !== entry) {
                safeCloseEntry(entry, db);
            }
            return db;
        })
        .catch((error) => {
            if (databases.get(databaseName) === entry) databases.delete(databaseName);
            entry.closed = true;
            throw new StorageError("IndexedDB 打开失败", "open", error);
        });
    entry.opening = opening;
    databases.set(databaseName, entry);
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
        setItems: async (entries) => {
            if (!entries.length) return;
            await run("put", async (db) => {
                const transaction = db.transaction(KV_STORE, "readwrite");
                const pendingRequests: Array<Promise<unknown>> = [];
                try {
                    for (const [key, value] of entries) {
                        pendingRequests.push(Promise.resolve(transaction.store.put(value, key)));
                    }
                    await Promise.all(pendingRequests);
                    await transaction.done;
                } catch (error) {
                    try {
                        transaction.abort();
                    } catch {
                        // 事务已中止时忽略重复 abort。
                    }
                    await Promise.allSettled(pendingRequests);
                    await transaction.done.catch(() => undefined);
                    throw error;
                }
            });
        },
        removeItem: async (key: string) => {
            await run("delete", async (db) => {
                await db.delete(KV_STORE, key);
            });
        },
        removeItems: async (keys: readonly string[], batchSize = DEFAULT_DELETE_BATCH_SIZE) => {
            const uniqueKeys = Array.from(new Set(keys));
            if (!uniqueKeys.length) return;
            const step = Math.max(1, Math.floor(batchSize) || DEFAULT_DELETE_BATCH_SIZE);
            await run("delete", async (db) => {
                for (let offset = 0; offset < uniqueKeys.length; offset += step) {
                    const batch = uniqueKeys.slice(offset, offset + step);
                    if (typeof db.transaction === "function") {
                        const transaction = db.transaction(KV_STORE, "readwrite");
                        const pendingRequests: Array<Promise<unknown>> = [];
                        try {
                            for (const key of batch) {
                                pendingRequests.push(Promise.resolve(transaction.store.delete(key)));
                            }
                            await Promise.all(pendingRequests);
                            await transaction.done;
                        } catch (error) {
                            try {
                                transaction.abort();
                            } catch {
                                // 事务已中止时忽略重复 abort。
                            }
                            await Promise.allSettled(pendingRequests);
                            await transaction.done.catch(() => undefined);
                            throw error;
                        }
                    } else {
                        for (const key of batch) {
                            await db.delete(KV_STORE, key);
                        }
                    }
                }
            });
        },
        clear: async () => {
            await run("clear", async (db) => {
                await db.clear(KV_STORE);
            });
        },
        keys: () => store.listKeys(),
        listKeys: () =>
            run<string[]>("keys", async (db) => {
                const keys = await db.getAllKeys(KV_STORE);
                return keys.map((key) => String(key));
            }),
        iterate: <T, U>(iteratorCallback: (value: T, key: string, iterationNumber: number) => U) =>
            run<U>("iterate", async (db) => {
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

/** 测试/账号清理后主动逐个关闭已打开与正在打开的 IndexedDB 连接，避免句柄泄漏阻塞版本升级。 */
export function resetIdbStoreConnections() {
    const entries = [...databases.values()];
    databases.clear();
    for (const entry of entries) {
        entry.closed = true;
        if (entry.db) {
            safeCloseEntry(entry, entry.db);
        } else {
            void entry.opening.then((db) => safeCloseEntry(entry, db)).catch(() => undefined);
        }
    }
}
