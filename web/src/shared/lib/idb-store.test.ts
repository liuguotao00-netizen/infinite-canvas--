import assert from "node:assert/strict";
import { beforeEach, test, vi } from "vitest";

const openDB = vi.fn();
vi.mock("idb", () => ({
    openDB: (...args: unknown[]) => openDB(...args),
}));

import { createIdbStore, resetIdbStoreConnections, StorageError } from "./idb-store";

function fakeDb(options?: { failPut?: boolean }) {
    const data = new Map<string, unknown>();
    return {
        data,
        async get(_store: string, key: string) {
            return data.get(key);
        },
        async put(_store: string, value: unknown, key: string) {
            if (options?.failPut) throw new DOMException("QuotaExceededError");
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
    await assert.rejects(() => store.getItem("a"), (error: unknown) => error instanceof StorageError && error.operation === "open");
    await assert.rejects(() => store.setItem("a", 1), (error: unknown) => error instanceof StorageError);
});

test("写入失败抛出 StorageError，trySet 返回 false 且不写入", async () => {
    const db = fakeDb({ failPut: true });
    openDB.mockResolvedValue(db);
    const store = createIdbStore("test-write", "kv");
    await assert.rejects(
        () => store.setItem("key", { value: 1 }),
        (error: unknown) => error instanceof StorageError && error.operation === "put",
    );
    assert.equal(await store.trySet("key", { value: 1 }), false);
    assert.equal(db.data.has("key"), false);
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

    // 读取阶段连接失效时 tryGet 降级返回 null，getItem 抛 StorageError。
    db.get = async () => {
        throw new Error("read failed");
    };
    assert.equal(await store.tryGet("key"), null);
    await assert.rejects(() => store.getItem("key"), (error: unknown) => error instanceof StorageError && error.operation === "get");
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
