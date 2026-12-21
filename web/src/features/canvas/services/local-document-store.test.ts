import assert from "node:assert/strict";
import { afterEach, beforeEach, test, vi } from "vitest";

const backend = new Map<string, unknown>();

vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: (scope: string) => ({
        getItem: async (key: string) => backend.get(`${scope}:${key}`) ?? null,
        setItem: async (key: string, value: unknown) => {
            backend.set(`${scope}:${key}`, value);
            return value;
        },
        removeItem: async (key: string) => {
            backend.delete(`${scope}:${key}`);
        },
    }),
}));

import { createLocalCanvasDocumentStore, hasLocalCanvasDocumentLock } from "./local-document-store";
import { getActiveUserScope, setActiveUserScope } from "@/shared/lib/user-scope";

const STORAGE_KEY = "canvas-store";
const fallbackDocument = {
    state: { projects: [] },
    version: 0,
    storageRevision: 0,
    tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
};

beforeEach(() => {
    backend.clear();
    setActiveUserScope(null);
});

afterEach(() => {
    setActiveUserScope(null);
});

test("本地文档按 scope 隔离读写并支持删除", async () => {
    const guestStore = createLocalCanvasDocumentStore("guest", STORAGE_KEY);
    const userStore = createLocalCanvasDocumentStore("user-a", STORAGE_KEY);
    const document = { ...fallbackDocument, storageRevision: 7 };

    await guestStore.write(document);

    const readGuest = await guestStore.read();
    assert.equal(readGuest.storageRevision, 7);
    assert.equal((await userStore.read()).storageRevision, 0);

    await guestStore.remove();
    assert.equal((await guestStore.read()).storageRevision, 0);
});

test("损坏文档保留原文档并写入 recovery 备份，回退到传入的内存快照", async () => {
    backend.set(`guest:${STORAGE_KEY}`, "{not-json");
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const project = { id: "p1", name: "恢复画布", nodes: [], connections: [] } as never;

    const recovered = await createLocalCanvasDocumentStore("guest", STORAGE_KEY).read([project]);

    assert.equal(recovered.state.projects[0].id, "p1");
    // 不静默删除原文档，并保留最近恢复备份。
    assert.equal(backend.get(`guest:${STORAGE_KEY}`), "{not-json");
    const backups = JSON.parse(String(backend.get(`guest:${STORAGE_KEY}:recovery`))) as Array<{ raw: string }>;
    assert.equal(backups.at(-1)?.raw, "{not-json");
    assert.equal(warn.mock.calls.length, 1);
});

test("写入失败向上抛出错误，由上层保持 dirty 并重试", async () => {
    const store = createLocalCanvasDocumentStore("guest", STORAGE_KEY);
    const originalSet = backend.set.bind(backend);
    backend.set = () => {
        throw new Error("quota exceeded");
    };
    try {
        await assert.rejects(() => store.write(fallbackDocument as never), /quota exceeded/);
    } finally {
        backend.set = originalSet;
    }
});

test("同一 scope 的锁按顺序串行执行，前一个失败不阻塞后一个", async () => {
    const store = createLocalCanvasDocumentStore(getActiveUserScope(), STORAGE_KEY);
    const order: string[] = [];
    let release: () => void = () => undefined;
    const blocker = new Promise<void>((resolve) => {
        release = resolve;
    });

    const first = store.withLock(async () => {
        order.push("first-start");
        await blocker;
        order.push("first-end");
        throw new Error("expected failure");
    });
    const second = store.withLock(async () => {
        order.push("second");
        return 42;
    });

    try {
        await vi.waitFor(() => assert.deepEqual(order, ["first-start"]));
        assert.equal(hasLocalCanvasDocumentLock(getActiveUserScope(), STORAGE_KEY), true);
    } finally {
        release();
    }

    await assert.rejects(first, /expected failure/);
    assert.equal(await second, 42);
    assert.deepEqual(order, ["first-start", "first-end", "second"]);
    await vi.waitFor(() => assert.equal(hasLocalCanvasDocumentLock(getActiveUserScope(), STORAGE_KEY), false));
});

test("排队期间切换账号会中止旧 scope 写入", async () => {
    const scope = getActiveUserScope();
    const store = createLocalCanvasDocumentStore(scope, STORAGE_KEY);
    let release: () => void = () => undefined;
    let entered: () => void = () => undefined;
    const blocker = new Promise<void>((resolve) => {
        release = resolve;
    });
    const firstEntered = new Promise<void>((resolve) => {
        entered = resolve;
    });

    const first = store.withLock(async () => {
        entered();
        await blocker;
        return "done";
    });
    const second = store.withLock(async () => "should-not-run");

    await firstEntered;
    setActiveUserScope("user-b");
    release();

    assert.equal(await first, "done");
    await assert.rejects(second, (error: unknown) => error instanceof DOMException && error.name === "AbortError");
});


test("zod 校验拒绝结构损坏的文档并保留 recovery 备份", async () => {
    const raw = JSON.stringify({
        state: { projects: [{ id: "p1", nodes: "not-an-array", connections: [] }] },
        version: 0,
        storageRevision: 1,
        tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
    });
    backend.set(`guest:${STORAGE_KEY}`, raw);
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const recovered = await createLocalCanvasDocumentStore("guest", STORAGE_KEY).read();
    assert.equal(recovered.state.projects.length, 0);
    assert.equal(backend.get(`guest:${STORAGE_KEY}`), raw);
    assert.equal(JSON.parse(String(backend.get(`guest:${STORAGE_KEY}:recovery`))).length, 1);
    assert.equal(warn.mock.calls.length, 1);
});
