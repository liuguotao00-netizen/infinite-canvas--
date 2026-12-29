import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const idbGate = vi.hoisted(() => {
    let setTarget: { scope: string; name: string } | null = null;
    let onSetBlocked: (() => Promise<void> | void) | null = null;
    let getTarget: { scope: string; name: string } | null = null;
    let onGetBlocked: (() => Promise<void> | void) | null = null;
    return {
        blockSetOnce(scope: string, name: string, onBlocked: () => Promise<void> | void) {
            setTarget = { scope, name };
            onSetBlocked = onBlocked;
        },
        blockGetOnce(scope: string, name: string, onBlocked: () => Promise<void> | void) {
            getTarget = { scope, name };
            onGetBlocked = onBlocked;
        },
        async maybeBlockSet(scope: string | undefined, name: string) {
            if (!setTarget || setTarget.scope !== scope || setTarget.name !== name) return;
            const callback = onSetBlocked;
            setTarget = null;
            onSetBlocked = null;
            if (callback) await callback();
        },
        async maybeBlockGet(scope: string | undefined, name: string) {
            if (!getTarget || getTarget.scope !== scope || getTarget.name !== name) return;
            const callback = onGetBlocked;
            getTarget = null;
            onGetBlocked = null;
            if (callback) await callback();
        },
    };
});

vi.mock("@/shared/lib/indexed-db-storage", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/lib/indexed-db-storage")>();
    return {
        ...actual,
        scopedIndexedDbStorage: (scope?: string) => {
            const storage = actual.scopedIndexedDbStorage(scope);
            return {
                ...storage,
                getItem: async (name: string) => {
                    await idbGate.maybeBlockGet(scope, name);
                    return storage.getItem(name);
                },
                setItem: async (name: string, value: string) => {
                    await idbGate.maybeBlockSet(scope, name);
                    await storage.setItem(name, value);
                },
            };
        },
    };
});

vi.mock("@/shared/lib/query-client", () => ({ appQueryClient: { invalidateQueries: vi.fn(async () => undefined) } }));
vi.mock("@/features/canvas/services/canvas-edit-leases", () => ({
    canvasEditLeases: {
        yield: vi.fn(),
        releaseAll: vi.fn(),
        reset: vi.fn(),
        proofs: vi.fn(async () => []),
        versions: vi.fn(() => ({})),
        session: vi.fn(() => "s"),
        invalidate: vi.fn(),
        acknowledged: vi.fn(),
    },
}));

import { createUserDataSync } from "./user-data-sync";
import {
    CANVAS_CONFIRMED_BASELINES_KEY,
    CANVAS_MUTATION_JOURNAL_KEY,
    readConfirmedCanvasBaselines,
    readPendingCanvasMutationJournal,
    serializePendingCanvasMutations,
    type PendingCanvasMutation,
} from "./sync/mutations";
import { canvasRecoveryStorageKey, listCanvasRecoveryBackups } from "./sync/recovery";
import { CONFIRMED_REMOTE_DELETIONS_KEY } from "./sync/remote-delete";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import { setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import type { CanvasProject } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import type { CanvasRemotePort } from "./ports/canvas-remote";

let scopeSeq = 0;

function nextScope() {
    scopeSeq += 1;
    return `idb-user-${scopeSeq}`;
}

function activateUser(userId: string) {
    setAuthUserSnapshot({ id: userId, role: "user" });
    setActiveUserScope(userId);
}

function makeProject(id = "canvas-1", overrides: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id,
        title: "云端旧标题",
        revision: 3,
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
        ...overrides,
    };
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (error: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

function createIdbHarness(input: {
    userId: string;
    projects: CanvasProject[];
    remoteProjects?: CanvasProject[];
    getCanvasSyncStatus?: (projectId?: string) => Promise<{ revision: number; exists?: boolean; serverTime: string; leases: never[] }>;
    applyCanvasOperations?: CanvasRemotePort["applyCanvasOperations"];
}) {
    let projects = [...input.projects];
    const saveStatuses: Array<{ id: string; status: string; detail?: string }> = [];
    const getUserDataSnapshot = vi.fn(async () => ({ projects: input.remoteProjects ?? [], assetRevisions: [] }));
    const getCanvasSyncStatus = vi.fn(
        input.getCanvasSyncStatus ?? (async () => ({ revision: 1, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] })),
    );
    const applyCanvasOperations = vi.fn(
        input.applyCanvasOperations ??
            (async () => {
                throw new Error("unexpected applyCanvasOperations");
            }),
    );
    const flushPersistence = vi.fn(async () => undefined);
    const canvasPort = {
        getProjects: () => projects,
        setProjects: (next: CanvasProject[]) => {
            projects = next;
        },
        updateProjects: (updater: (items: CanvasProject[]) => CanvasProject[]) => {
            projects = updater(projects);
        },
        setSaveStatus: (id: string, status: string, detail?: string) => {
            saveStatuses.push({ id, status, detail });
        },
        subscribe: () => () => undefined,
        flushPersistence,
        withPersistenceLock: async <T,>(fn: () => Promise<T>) => fn(),
    };
    const assetPort = {
        getAssets: () => [] as Asset[],
        updateAssets: vi.fn(),
        applyRemoteRevisions: vi.fn(async () => undefined),
        hydrateRemoteAssets: vi.fn(),
        adoptCanonicalAsset: vi.fn(),
        getTombstones: () => ({}),
        setAccountAssetsReady: vi.fn(),
        subscribe: () => () => undefined,
        flushPersistence: vi.fn(async () => undefined),
    };
    const mediaAssets = {
        refreshTombstones: vi.fn(async () => ({})),
        flushPersistence: vi.fn(async () => undefined),
        bindNodes: (payload: { nodes: CanvasProject["nodes"] }) => ({
            nodes: payload.nodes,
            changedNodeIds: [],
            registeredAssetIds: [],
            pendingVerificationIds: [],
            pendingVerificationNodeIds: [],
            pendingMaterializationNodeIds: [],
            blocked: [],
        }),
    };
    const remote = {
        getUserDataSnapshot,
        getCanvasProject: vi.fn(),
        getCanvasSyncStatus,
        applyCanvasOperations,
        listAssetsPage: vi.fn(),
        upsertAsset: vi.fn(async () => ({ asset: { id: "ok" } })),
        getAssetsByIds: vi.fn(async () => ({ assets: [] })),
        deleteAssets: vi.fn(async () => ({ ids: [] })),
        deleteCanvasProjects: vi.fn(async () => ({ deleted: true })),
        changeCanvasEditLease: vi.fn(),
        ensureRemoteResourceReferences: vi.fn(async <T,>(value: T) => value),
        restoreRemoteTextNodeContents: vi.fn(async <T,>(value: T) => value),
        createMediaReferencePendingError: (keys: string[]) => Object.assign(new Error(keys.join(",")), { name: "CanvasMediaReferencePendingError", keys }),
    } as unknown as CanvasRemotePort;
    const sync = createUserDataSync({ canvas: canvasPort as never, asset: assetPort as never }, mediaAssets as never, remote);
    return {
        sync,
        getProjects: () => projects,
        editProject: (id: string, patch: Partial<CanvasProject>) => {
            projects = projects.map((project) => (project.id === id ? { ...project, ...patch } : project));
        },
        setProjects: (next: CanvasProject[]) => {
            projects = next;
        },
        saveStatuses,
        getUserDataSnapshot,
        getCanvasSyncStatus,
        applyCanvasOperations,
        flushPersistence,
    };
}

async function readJournal(scope: string): Promise<PendingCanvasMutation[]> {
    return (await readPendingCanvasMutationJournal(scopedIndexedDbStorage(scope))).entries;
}

async function readBaselines(scope: string): Promise<CanvasProject[]> {
    return readConfirmedCanvasBaselines(scopedIndexedDbStorage(scope));
}

async function readJson<T>(scope: string, key: string, fallback: T): Promise<T> {
    const raw = await scopedIndexedDbStorage(scope).getItem(key);
    return raw ? (JSON.parse(raw) as T) : fallback;
}

describe("账号快照远删核实（真实 IndexedDB 路径）", () => {
    beforeEach(() => {
        setAuthUserSnapshot(null);
        setActiveUserScope(null);
    });

    afterEach(() => {
        setAuthUserSnapshot(null);
        setActiveUserScope(null);
        vi.restoreAllMocks();
    });

    async function seedBaseline(scope: string, baseline: CanvasProject) {
        await scopedIndexedDbStorage(scope).setItem(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify([baseline]));
    }

    it("等待远删核实期间本地 A→B：exists=true 在真实 IndexedDB 保留 B 并持久化 journal 待核对", async () => {
        const userId = nextScope();
        activateUser(userId);
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        await seedBaseline(userId, baseline);
        const status = deferred<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>();
        const started = deferred<void>();
        const harness = createIdbHarness({
            userId,
            projects: [local],
            getCanvasSyncStatus: () => {
                started.resolve();
                return status.promise;
            },
        });

        const running = harness.sync.syncRemoteUserData(userId);
        await started.promise;
        harness.editProject("canvas-1", { title: "B", updatedAt: "2026-12-21T00:00:01Z" });
        status.resolve({ revision: 1, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        await running;

        expect(harness.getProjects().map((item) => item.title)).toEqual(["B"]);
        const entries = await readJournal(userId);
        expect(entries).toHaveLength(1);
        expect(entries[0]?.baseline?.title).toBe("云端旧标题");
        expect(entries[0]?.request.operations).toContainEqual({ type: "set_field", field: "title", value: "B", beforeValue: "云端旧标题" });
        expect(await readJson(userId, canvasRecoveryStorageKey("canvas-1"), null)).toBeNull();
        expect(await readJson(userId, CONFIRMED_REMOTE_DELETIONS_KEY, null)).toBeNull();
        expect(harness.applyCanvasOperations).not.toHaveBeenCalled();
        expect(harness.saveStatuses.some((item) => item.status === "conflict" && item.detail?.includes("待核对"))).toBe(true);
        expect(harness.flushPersistence).toHaveBeenCalled();
    });

    it("等待远删核实期间本地 A→B：exists=false 在真实 IndexedDB 恢复副本与索引保存 B 后清理", async () => {
        const userId = nextScope();
        activateUser(userId);
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        await seedBaseline(userId, baseline);
        const status = deferred<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>();
        const started = deferred<void>();
        const harness = createIdbHarness({
            userId,
            projects: [local],
            getCanvasSyncStatus: () => {
                started.resolve();
                return status.promise;
            },
        });

        const running = harness.sync.syncRemoteUserData(userId);
        await started.promise;
        harness.editProject("canvas-1", { title: "B", updatedAt: "2026-12-21T00:00:01Z" });
        status.resolve({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        await running;

        expect(harness.getProjects()).toEqual([]);
        const recovery = await readJson<Array<{ project: CanvasProject; reason?: string }>>(userId, canvasRecoveryStorageKey("canvas-1"), []);
        expect(recovery.at(-1)?.project.title).toBe("B");
        expect(recovery.at(-1)?.reason).toBe("remote_deleted");
        const backups = await listCanvasRecoveryBackups(scopedIndexedDbStorage(userId));
        expect(backups.map((item) => item.title)).toEqual(["B"]);
        expect((await readJson<Array<{ projectId: string }>>(userId, CONFIRMED_REMOTE_DELETIONS_KEY, [])).map((item) => item.projectId)).toEqual([
            "canvas-1",
        ]);
        expect(await readJournal(userId)).toEqual([]);
        expect(await readBaselines(userId)).toEqual([]);
        expect(harness.applyCanvasOperations).not.toHaveBeenCalled();
        expect(harness.saveStatuses.some((item) => item.status === "conflict")).toBe(false);
    });

    it("真实 IndexedDB 原子事务写失败时回滚恢复副本并保留原稿与 journal，重试成功清理", async () => {
        const userId = nextScope();
        activateUser(userId);
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "B", revision: 3 });
        await seedBaseline(userId, baseline);
        await scopedIndexedDbStorage(userId).setItem(
            CANVAS_MUTATION_JOURNAL_KEY,
            JSON.stringify({
                version: 2,
                entries: [
                    {
                        projectId: "canvas-1",
                        request: { mutationId: "m-1", baseRevision: 3, operations: [{ type: "set_field", field: "title", value: "B", beforeValue: "云端旧标题" }] },
                        baseline,
                        prepared: local,
                        localPrepared: local,
                        createdAt: "2026-12-21T00:00:00Z",
                    },
                ],
            }),
        );
        const harness = createIdbHarness({
            userId,
            projects: [local],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });
        const originalPut = IDBObjectStore.prototype.put;
        const putSpy = vi.spyOn(IDBObjectStore.prototype, "put").mockImplementation(function (this: IDBObjectStore, value: unknown, key?: IDBValidKey) {
            if (String(key).includes("canvas-recovery-index")) throw new DOMException("磁盘写满", "QuotaExceededError");
            return originalPut.call(this, value, key);
        });

        await harness.sync.syncRemoteUserData(userId);

        expect(harness.getProjects().map((item) => item.title)).toEqual(["B"]);
        expect(await readJournal(userId)).toHaveLength(1);
        expect((await readBaselines(userId)).map((item) => item.id)).toEqual(["canvas-1"]);
        expect(await readJson(userId, canvasRecoveryStorageKey("canvas-1"), null)).toBeNull();
        expect(await listCanvasRecoveryBackups(scopedIndexedDbStorage(userId))).toEqual([]);
        expect(await readJson(userId, CONFIRMED_REMOTE_DELETIONS_KEY, null)).toBeNull();
        expect(harness.saveStatuses.some((item) => item.status === "error" && item.detail?.includes("本地恢复副本"))).toBe(true);
        expect(harness.applyCanvasOperations).not.toHaveBeenCalled();

        putSpy.mockRestore();
        await harness.sync.syncRemoteUserData(userId);

        expect(harness.getProjects()).toEqual([]);
        expect(await readJournal(userId)).toEqual([]);
        expect(await readBaselines(userId)).toEqual([]);
        expect(await readJson(userId, canvasRecoveryStorageKey("canvas-1"), null)).not.toBeNull();
        expect((await listCanvasRecoveryBackups(scopedIndexedDbStorage(userId)))[0]?.title).toBe("B");
        expect((await readJson<Array<{ projectId: string }>>(userId, CONFIRMED_REMOTE_DELETIONS_KEY, [])).map((item) => item.projectId)).toEqual([
            "canvas-1",
        ]);
    });

    it("远删清理等待持久化期间切号并初始化新账号：旧操作不写新账号且保留旧账号记录", async () => {
        const oldUser = nextScope();
        const newUser = nextScope();
        activateUser(oldUser);
        const deletedBaseline = makeProject("canvas-deleted", { title: "云端已删基线", revision: 3 });
        const keepBaseline = makeProject("canvas-keep", { title: "旧账号保留基线", revision: 2 });
        const deletedLocal = makeProject("canvas-deleted", { title: "旧账号本地最新", revision: 3 });
        const keepLocal = makeProject("canvas-keep", { title: "旧账号保留本地", revision: 2 });
        const keepEntry: PendingCanvasMutation = {
            projectId: "canvas-keep",
            request: { mutationId: "m-keep", baseRevision: 2, operations: [{ type: "set_field", field: "title", value: "旧账号保留本地", beforeValue: "旧账号保留基线" }] },
            baseline: keepBaseline,
            prepared: keepLocal,
            localPrepared: keepLocal,
            createdAt: "2026-12-21T00:00:00Z",
        };
        await scopedIndexedDbStorage(oldUser).setItem(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify([deletedBaseline, keepBaseline]));
        await scopedIndexedDbStorage(oldUser).setItem(CANVAS_MUTATION_JOURNAL_KEY, serializePendingCanvasMutations([keepEntry]));

        const newBaseline = makeProject("canvas-new", { title: "新账号确认基线", revision: 1 });
        const newLocal = makeProject("canvas-new", { title: "新账号待同步本地", revision: 1 });
        const newEntry: PendingCanvasMutation = {
            projectId: "canvas-new",
            request: { mutationId: "m-new", baseRevision: 1, operations: [{ type: "set_field", field: "title", value: "新账号待同步本地", beforeValue: "新账号确认基线" }] },
            baseline: newBaseline,
            prepared: newLocal,
            localPrepared: newLocal,
            createdAt: "2026-12-21T00:00:01Z",
        };

        let releaseOldWrite!: () => void;
        const oldWriteGate = new Promise<void>((resolve) => {
            releaseOldWrite = resolve;
        });
        let signalOldWriteReached!: () => void;
        const oldWriteReached = new Promise<void>((resolve) => {
            signalOldWriteReached = resolve;
        });
        idbGate.blockSetOnce(oldUser, CANVAS_MUTATION_JOURNAL_KEY, async () => {
            signalOldWriteReached();
            await oldWriteGate;
        });

        const harness = createIdbHarness({
            userId: oldUser,
            projects: [deletedLocal, keepLocal],
            getCanvasSyncStatus: async (projectId) => ({
                revision: 1,
                exists: projectId !== "canvas-deleted",
                serverTime: "2026-12-21T00:00:00Z",
                leases: [],
            }),
        });
        const running = harness.sync.syncRemoteUserData(oldUser);
        await oldWriteReached;

        // 旧操作等待 IndexedDB 提交期间切号并初始化新账号（新账号基线读取故意等待旧写入先释放）。
        harness.sync.resetRemoteUserDataSync();
        activateUser(newUser);
        await scopedIndexedDbStorage(newUser).setItem(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify([newBaseline]));
        await scopedIndexedDbStorage(newUser).setItem(CANVAS_MUTATION_JOURNAL_KEY, serializePendingCanvasMutations([newEntry]));
        let releaseNewRead!: () => void;
        const newReadGate = new Promise<void>((resolve) => {
            releaseNewRead = resolve;
        });
        let signalNewReadReached!: () => void;
        const newReadReached = new Promise<void>((resolve) => {
            signalNewReadReached = resolve;
        });
        idbGate.blockGetOnce(newUser, CANVAS_CONFIRMED_BASELINES_KEY, async () => {
            signalNewReadReached();
            await newReadGate;
        });
        const newInit = harness.sync.initializeRemoteUserDataSession(newUser);
        await newReadReached;

        releaseOldWrite();
        await running;

        expect((await readBaselines(newUser)).map((item) => item.title)).toEqual(["新账号确认基线"]);
        expect((await readJournal(newUser)).map((item) => item.projectId)).toEqual(["canvas-new"]);
        expect((await readBaselines(oldUser)).map((item) => item.id)).toContain("canvas-keep");
        expect((await readJournal(oldUser)).map((item) => item.projectId)).toEqual(["canvas-keep"]);

        releaseNewRead();
        await newInit;

        expect((await readBaselines(newUser)).map((item) => item.title)).toEqual(["新账号确认基线"]);
        expect((await readJournal(newUser)).map((item) => item.projectId)).toEqual(["canvas-new"]);
        expect((await readBaselines(oldUser)).map((item) => item.id)).toContain("canvas-keep");
        expect((await readJournal(oldUser)).map((item) => item.projectId)).toEqual(["canvas-keep"]);
    });

    it("真实 IndexedDB 备份写入期间本地 B→C：保留 C、恢复副本更新为 C 且不写清理意图", async () => {
        const userId = nextScope();
        activateUser(userId);
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "B", revision: 3 });
        await seedBaseline(userId, baseline);
        let harness: ReturnType<typeof createIdbHarness> | null = null;
        let edited = false;
        const originalPut = IDBObjectStore.prototype.put;
        const putSpy = vi.spyOn(IDBObjectStore.prototype, "put").mockImplementation(function (this: IDBObjectStore, value: unknown, key?: IDBValidKey) {
            if (!edited && String(key).includes("canvas-unverified-recovery:canvas-1")) {
                edited = true;
                harness?.editProject("canvas-1", { title: "C", updatedAt: "2026-12-21T00:00:02Z" });
            }
            return originalPut.call(this, value, key);
        });
        harness = createIdbHarness({
            userId,
            projects: [local],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });

        await harness.sync.syncRemoteUserData(userId);
        putSpy.mockRestore();

        expect(edited).toBe(true);
        expect(harness.getProjects().map((item) => item.title)).toEqual(["C"]);
        const recovery = await readJson<Array<{ project: CanvasProject }>>(userId, canvasRecoveryStorageKey("canvas-1"), []);
        expect(recovery.at(-1)?.project.title).toBe("C");
        expect((await listCanvasRecoveryBackups(scopedIndexedDbStorage(userId)))[0]?.title).toBe("C");
        expect((await readJournal(userId)).map((item) => item.localPrepared.title)).toEqual(["C"]);
        expect((await readBaselines(userId)).map((item) => item.id)).toEqual(["canvas-1"]);
        expect(await readJson(userId, CONFIRMED_REMOTE_DELETIONS_KEY, null)).toBeNull();
        expect(harness.saveStatuses.some((item) => item.status === "conflict" && item.detail?.includes("继续编辑"))).toBe(true);
    });

    it("真实 IndexedDB 备份写入期间切号：迟到回包不写清理意图也不影响新账号", async () => {
        const oldUser = nextScope();
        activateUser(oldUser);
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "B", revision: 3 });
        await seedBaseline(oldUser, baseline);
        let harness: ReturnType<typeof createIdbHarness> | null = null;
        let switched = false;
        const originalPut = IDBObjectStore.prototype.put;
        const putSpy = vi.spyOn(IDBObjectStore.prototype, "put").mockImplementation(function (this: IDBObjectStore, value: unknown, key?: IDBValidKey) {
            if (!switched && String(key).includes("canvas-unverified-recovery:canvas-1")) {
                switched = true;
                harness?.sync.resetRemoteUserDataSync();
                activateUser(newUser);
            }
            return originalPut.call(this, value, key);
        });
        const newUser = nextScope();
        harness = createIdbHarness({
            userId: oldUser,
            projects: [local],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });

        await harness.sync.syncRemoteUserData(oldUser);
        putSpy.mockRestore();

        expect(switched).toBe(true);
        expect(harness.getProjects().map((item) => item.title)).toEqual(["B"]);
        expect(await readJson(oldUser, CONFIRMED_REMOTE_DELETIONS_KEY, null)).toBeNull();
        expect(await readJson(newUser, CONFIRMED_REMOTE_DELETIONS_KEY, null)).toBeNull();
        expect(await readJson(newUser, canvasRecoveryStorageKey("canvas-1"), null)).toBeNull();
        expect(await listCanvasRecoveryBackups(scopedIndexedDbStorage(newUser))).toEqual([]);
        expect(harness.flushPersistence).not.toHaveBeenCalled();
    });

    it("真实提交丢回包后从真实 IndexedDB 重放原 mutationId/baseRevision/operations，回执只生效一次", async () => {
        const userId = nextScope();
        activateUser(userId);
        const baseline = makeProject("canvas-1", { title: "A", revision: 3 });
        const storeProject = makeProject("canvas-1", { title: "A", revision: 3 });
        const requests: Array<{ mutationId: string; baseRevision?: number; operations: unknown[] }> = [];
        let serverApplied = 0;
        let storedReceipt: { project: CanvasProject; revision: number } | null = null;
        const applyCanvasOperations = vi.fn(async (_id: string, request: { mutationId: string; baseRevision?: number; operations: unknown[] }) => {
            requests.push(structuredClone(request));
            if (!storedReceipt) {
                serverApplied += 1;
                storedReceipt = { project: makeProject("canvas-1", { title: "B", revision: 4, updatedAt: "2026-12-21T00:00:02Z" }), revision: 4 };
                throw new Error("网络断开");
            }
            return storedReceipt;
        });
        const harness = createIdbHarness({
            userId,
            projects: [storeProject],
            remoteProjects: [baseline],
            getCanvasSyncStatus: async () => ({ revision: 3, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
            applyCanvasOperations: applyCanvasOperations as never,
        });

        await harness.sync.syncRemoteUserData(userId);
        harness.editProject("canvas-1", { title: "B", updatedAt: "2026-12-21T00:00:01Z" });
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow("网络断开");
        expect(requests).toHaveLength(1);
        expect(requests[0]?.baseRevision).toBe(3);
        const sealedBeforeReload = await readJournal(userId);
        expect(sealedBeforeReload).toHaveLength(1);
        expect(sealedBeforeReload[0]?.sealed).toBe(true);
        expect(sealedBeforeReload[0]?.request.mutationId).toBe(requests[0]?.mutationId);
        expect(harness.getProjects()[0]?.title).toBe("B");
        harness.sync.resetRemoteUserDataSync();

        const reloaded = createIdbHarness({
            userId,
            projects: harness.getProjects(),
            remoteProjects: [baseline],
            getCanvasSyncStatus: async () => ({ revision: 3, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
            applyCanvasOperations: applyCanvasOperations as never,
        });
        await reloaded.sync.initializeRemoteUserDataSession(userId);
        await reloaded.sync.saveRemoteUserDataNow("canvas-1");

        expect(requests).toHaveLength(2);
        expect(requests[1]).toEqual(requests[0]);
        expect(serverApplied).toBe(1);
        expect(reloaded.getProjects()[0]).toMatchObject({ title: "B", revision: 4 });
        expect(await readJournal(userId)).toEqual([]);
        expect((await readBaselines(userId))[0]?.revision).toBe(4);
        expect(reloaded.saveStatuses.at(-1)).toMatchObject({ id: "canvas-1", status: "saved" });
    });
});
