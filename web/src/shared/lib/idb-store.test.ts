import assert from "node:assert/strict";
import { beforeEach, test, vi } from "vitest";

const openDB = vi.fn();
vi.mock("idb", () => ({
    openDB: (...args: unknown[]) => openDB(...args),
}));

import { createIdbStore, isQuotaExceededError, resetIdbStoreConnections, StorageError } from "./idb-store";

function fakeDb(options?: { failPut?: boolean; putError?: unknown }) {
    const data = new Map<string, unknown>();
    const close = vi.fn();
    return {
        data,
        close,
        async get(_store: string, key: string) {
            return data.get(key);
        },
        async put(_store: string, value: unknown, key: string) {
            if (options?.failPut) throw options.putError ?? new DOMException("磁盘空间不足", "QuotaExceededError");
            data.set(key, value);
        },
        async delete(_store: string, key: string) {
            data.delete(key);
        },
        async clear() {
            data.clear();
        },
        async getAllKeys() {
            return [...data.keys()];
        },
        async getAll() {
            return [...data.values()];
        },
    };
}

beforeEach(() => {
    resetIdbStoreConnections();
    openDB.mockReset();
});

test("打开失败抛出 StorageError，不再静默返回空成功", async () => {
    openDB.mockRejectedValue(new Error("blocked"));
    const store = createIdbStore("test-open", "kv");
    await assert.rejects(() => store.getItem("a"), (error: unknown) => error instanceof StorageError && error.operation === "open" && error.isQuotaExceeded === false);
    await assert.rejects(() => store.setItem("a", 1), (error: unknown) => error instanceof StorageError);
});

test("写入配额耗尽抛出 StorageError 且精准标记 isQuotaExceeded=true", async () => {
    const db = fakeDb({ failPut: true });
    openDB.mockResolvedValue(db);
    const store = createIdbStore("test-write", "kv");
    await assert.rejects(
        () => store.setItem("key", { value: 1 }),
        (error: unknown) => error instanceof StorageError && error.operation === "put" && error.isQuotaExceeded === true,
    );
    assert.equal(await store.trySet("key", { value: 1 }), false);
    assert.equal(db.data.has("key"), false);
    assert.equal(isQuotaExceededError(new DOMException("quota", "NS_ERROR_DOM_QUOTA_REACHED")), true);
    assert.equal(isQuotaExceededError({ code: 22 }), true);
    assert.equal(isQuotaExceededError(new Error("network failed")), false);
});

test("resetIdbStoreConnections 逐个关闭已打开与正在打开的数据库连接", async () => {
    const db1 = fakeDb();
    let resolveDb2!: (db: ReturnType<typeof fakeDb>) => void;
    const db2 = fakeDb();
    const pendingOpen = new Promise<ReturnType<typeof fakeDb>>((resolve) => {
        resolveDb2 = resolve;
    });
    openDB.mockResolvedValueOnce(db1).mockReturnValueOnce(pendingOpen);

    const store1 = createIdbStore("close-test-1", "kv");
    const store2 = createIdbStore("close-test-2", "kv");
    await store1.setItem("k", "v");
    const inflightRead = store2.getItem("k");

    resetIdbStoreConnections();
    assert.equal(db1.close.mock.calls.length, 1);

    resolveDb2(db2);
    await inflightRead;
    await Promise.resolve();
    assert.equal(db2.close.mock.calls.length, 1);
});

test("读写成功往返，tryGet 读取失败返回 null", async () => {
    const db = fakeDb();
    openDB.mockResolvedValue(db);
    const store = createIdbStore("test-ok", "kv");
    await store.setItem("key", { value: 1 });
    assert.deepEqual(await store.getItem("key"), { value: 1 });
    assert.equal(await store.trySet("key2", 2), true);
    assert.equal(await store.tryGet("key2"), 2);
    assert.deepEqual(await store.keys(), ["key", "key2"]);

    db.get = async () => {
        throw new Error("read failed");
    };
    assert.equal(await store.tryGet("key"), null);
    await assert.rejects(() => store.getItem("key"), (error: unknown) => error instanceof StorageError && error.operation === "get" && error.isQuotaExceeded === false);
});

test("事务/迭代失败抛出 StorageError", async () => {
    const db = fakeDb();
    db.getAll = async () => {
        throw new Error("iterate failed");
    };
    openDB.mockResolvedValue(db);
    const store = createIdbStore("test-iterate", "kv");
    await assert.rejects(() => store.iterate(() => undefined), (error: unknown) => error instanceof StorageError && error.operation === "iterate");
});

test("listKeys 只调用 getAllKeys 绝不加载全量 Blob，removeItems 按批次分批事务删除", async () => {
    const data = new Map<string, unknown>();
    for (let i = 0; i < 120; i += 1) {
        data.set(`k-${i}`, new Uint8Array(1024));
    }
    const getAllSpy = vi.fn(async () => [...data.values()]);
    const getAllKeysSpy = vi.fn(async () => [...data.keys()]);
    const batches: string[][] = [];
    const db = {
        data,
        close: vi.fn(),
        get: async (_store: string, key: string) => data.get(key),
        put: async (_store: string, value: unknown, key: string) => {
            data.set(key, value);
        },
        delete: async (_store: string, key: string) => {
            data.delete(key);
        },
        clear: async () => {
            data.clear();
        },
        getAllKeys: getAllKeysSpy,
        getAll: getAllSpy,
        transaction: () => {
            const batch: string[] = [];
            batches.push(batch);
            return {
                store: {
                    delete: async (key: string) => {
                        batch.push(key);
                        data.delete(key);
                    },
                },
                abort: vi.fn(),
                done: Promise.resolve(),
            };
        },
    };
    openDB.mockResolvedValue(db);

    const store = createIdbStore("test-list-batch-delete", "kv");
    const keys = await store.listKeys();
    assert.equal(keys.length, 120);
    assert.equal(getAllKeysSpy.mock.calls.length, 1);
    assert.equal(getAllSpy.mock.calls.length, 0);

    await store.removeItems(keys, 50);
    assert.deepEqual(
        batches.map((b) => b.length),
        [50, 50, 20],
    );
    assert.equal(data.size, 0);
});
