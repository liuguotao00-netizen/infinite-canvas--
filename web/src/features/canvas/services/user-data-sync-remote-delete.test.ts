import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const storageState = vi.hoisted(() => ({
    memory: new Map<string, string>(),
    failSetKeys: new Set<string>(),
    beforeSet: null as null | ((key: string, value: string) => Promise<void> | void),
    session: { accountId: "user-1" },
}));

vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: () => ({
        getItem: async (key: string) => storageState.memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            for (const fragment of storageState.failSetKeys) {
                if (key.includes(fragment)) throw new Error("磁盘写满");
            }
            if (storageState.beforeSet) await storageState.beforeSet(key, value);
            storageState.memory.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            storageState.memory.delete(key);
        },
        keys: async () => [...storageState.memory.keys()],
    }),
}));
vi.mock("@/shared/auth/session-snapshot", () => ({ currentAccountId: () => storageState.session.accountId }));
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
    canvasBaselineProjectKey,
    canvasJournalProjectKey,
    serializePendingCanvasMutations,
    type PendingCanvasMutation,
} from "./sync/mutations";
import { canvasRecoveryStorageKey, listCanvasRecoveryBackups } from "./sync/recovery";
import { CONFIRMED_REMOTE_DELETIONS_KEY } from "./sync/remote-delete";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import type { CanvasProject } from "@/shared/types/canvas";
import type { Asset } from "@/shared/types/asset";
import type { CanvasRemotePort } from "./ports/canvas-remote";

function makeProject(id = "canvas-1", overrides: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id,
        title: "初始标题",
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

function pendingEntry(local: CanvasProject, baseline: CanvasProject): PendingCanvasMutation {
    return {
        projectId: local.id,
        request: { mutationId: "m-1", baseRevision: baseline.revision, operations: [{ type: "set_field", field: "title", value: local.title, beforeValue: baseline.title }] },
        baseline,
        prepared: local,
        localPrepared: local,
        createdAt: "2026-12-21T00:00:00Z",
    };
}

function createHarness(input: {
    projects: CanvasProject[];
    remoteProjects?: CanvasProject[];
    getCanvasSyncStatus?: () => Promise<{ revision: number; exists?: boolean; serverTime: string; leases: never[] }>;
}) {
    let projects = [...input.projects];
    const saveStatuses: Array<{ id: string; status: string; detail?: string }> = [];
    const setProjects = vi.fn((next: CanvasProject[]) => {
        projects = next;
    });
    const updateProjects = vi.fn((updater: (items: CanvasProject[]) => CanvasProject[]) => {
        projects = updater(projects);
    });
    const getUserDataSnapshot = vi.fn(async () => ({ projects: input.remoteProjects ?? [], assetRevisions: [] }));
    const getCanvasSyncStatus = vi.fn(input.getCanvasSyncStatus ?? (async () => ({ revision: 1, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] })));
    const applyCanvasOperations = vi.fn();
    const flushPersistence = vi.fn(async () => undefined);
    const canvasPort = {
        getProjects: () => projects,
        setProjects,
        updateProjects,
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
        deleteAssets: vi.fn(async () => undefined),
        deleteCanvasProjects: vi.fn(async () => undefined),
        changeCanvasEditLease: vi.fn(),
        ensureRemoteResourceReferences: vi.fn(async <T,>(value: T) => value),
        restoreRemoteTextNodeContents: vi.fn(async <T,>(value: T) => value),
        createMediaReferencePendingError: (keys: string[]) => Object.assign(new Error(keys.join(",")), { name: "CanvasMediaReferencePendingError", keys }),
    } as unknown as CanvasRemotePort;
    const sync = createUserDataSync({ canvas: canvasPort as never, asset: assetPort as never }, mediaAssets as never, remote);
    return {
        sync,
        getProjects: () => projects,
        setProjects,
        updateProjects,
        editProject: (id: string, patch: Partial<CanvasProject>) => {
            projects = projects.map((project) => (project.id === id ? { ...project, ...patch } : project));
        },
        saveStatuses,
        getUserDataSnapshot,
        getCanvasSyncStatus,
        applyCanvasOperations,
        flushPersistence,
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

function recoverySnapshotStorage() {
    return {
        getItem: async (key: string) => storageState.memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            storageState.memory.set(key, value);
        },
        removeItem: async (key: string) => {
            storageState.memory.delete(key);
        },
        keys: async () => [...storageState.memory.keys()],
    };
}

describe("账号快照远删核实与恢复", () => {
    beforeEach(() => {
        storageState.memory.clear();
        storageState.failSetKeys.clear();
        storageState.beforeSet = null;
        storageState.session.accountId = "user-1";
        setActiveUserScope(null);
        vi.useFakeTimers();
    });

    afterEach(() => {
        vi.clearAllTimers();
        vi.useRealTimers();
        storageState.beforeSet = null;
        storageState.session.accountId = "user-1";
        setActiveUserScope(null);
    });

    function putBaselines(projects: CanvasProject[]) {
        storageState.memory.set(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify(projects));
    }

    function putJournal(entries: PendingCanvasMutation[]) {
        storageState.memory.set(CANVAS_MUTATION_JOURNAL_KEY, serializePendingCanvasMutations(entries));
    }

    function journalEntries(): PendingCanvasMutation[] {
        const raw = storageState.memory.get(CANVAS_MUTATION_JOURNAL_KEY);
        if (!raw) return [];
        const parsed = JSON.parse(raw) as { version?: number; ids?: string[]; entries?: PendingCanvasMutation[] };
        if (parsed.version === 3 && Array.isArray(parsed.ids)) {
            return parsed.ids
                .map((id) => storageState.memory.get(canvasJournalProjectKey(id)))
                .filter((item): item is string => Boolean(item))
                .map((item) => JSON.parse(item) as PendingCanvasMutation);
        }
        return parsed.entries ?? [];
    }

    function baselines(): CanvasProject[] {
        const raw = storageState.memory.get(CANVAS_CONFIRMED_BASELINES_KEY);
        if (!raw) return [];
        const parsed = JSON.parse(raw) as CanvasProject[] | { version?: number; ids?: string[] };
        if (Array.isArray(parsed)) return parsed;
        if (parsed.version === 2 && Array.isArray(parsed.ids)) {
            return parsed.ids
                .map((id) => storageState.memory.get(canvasBaselineProjectKey(id)))
                .filter((item): item is string => Boolean(item))
                .map((item) => JSON.parse(item) as CanvasProject);
        }
        return [];
    }

    it("本地带数字 revision 的项目不会被补成已确认基线，仍作为待同步本地稿保留", async () => {
        const local = makeProject("canvas-1", { title: "离线本地稿", revision: 7 });
        const { sync } = createHarness({ projects: [local] });
        await sync.initializeRemoteUserDataSession("user-1");
        expect(sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(true);
        expect(sync.localPendingCanvasProjects().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(baselines()).toEqual([]);
        expect(journalEntries()).toEqual([]);
    });

    it("快照缺项经权威状态确认远删：先存最新恢复副本与清理意图，再清理本地、journal 与基线", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题" });
        const local = makeProject("canvas-1", { title: "本地最新标题", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        const { sync, getProjects, saveStatuses, getCanvasSyncStatus, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });

        await sync.syncRemoteUserData("user-1");

        expect(getCanvasSyncStatus).toHaveBeenCalledWith("canvas-1");
        const recovery = JSON.parse(storageState.memory.get(canvasRecoveryStorageKey("canvas-1")) || "[]") as Array<{ project: CanvasProject; reason?: string }>;
        expect(recovery).toHaveLength(1);
        expect(recovery[0]?.project.title).toBe("本地最新标题");
        expect(recovery[0]?.reason).toBe("remote_deleted");
        const markers = JSON.parse(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]") as Array<{ projectId: string }>;
        expect(markers.map((item) => item.projectId)).toEqual(["canvas-1"]);
        expect(getProjects()).toEqual([]);
        expect(journalEntries()).toEqual([]);
        expect(baselines()).toEqual([]);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(flushPersistence).toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "conflict")).toBe(false);
        const backups = await listCanvasRecoveryBackups({
            getItem: async (key: string) => storageState.memory.get(key) ?? null,
            setItem: async (key: string, value: string) => {
                storageState.memory.set(key, value);
            },
            removeItem: async (key: string) => {
                storageState.memory.delete(key);
            },
        });
        expect(backups[0]?.title).toBe("本地最新标题");
    });

    it.each([
        [async () => ({ revision: 2, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] }), "列表缺少"],
        [async () => { throw new Error("网络异常"); }, "无法确认"],
    ])("快照缺项但证据不足时保留原稿与 journal 待核对", async (getStatus, detail) => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题" });
        const local = makeProject("canvas-1", { title: "本地最新标题", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        const { sync, getProjects, saveStatuses, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: getStatus,
        });

        await sync.syncRemoteUserData("user-1");

        expect(getProjects().map((item) => item.title)).toEqual(["本地最新标题"]);
        expect(journalEntries()).toHaveLength(1);
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(canvasRecoveryStorageKey("canvas-1"))).toBeUndefined();
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "conflict" && item.detail?.includes(detail))).toBe(true);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("确认远删但恢复副本写失败时禁止清理原稿、journal 与基线", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题" });
        const local = makeProject("canvas-1", { title: "本地最新标题", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        storageState.failSetKeys.add("canvas-unverified-recovery:canvas-1");
        const { sync, getProjects, saveStatuses, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });

        await sync.syncRemoteUserData("user-1");

        expect(getProjects().map((item) => item.title)).toEqual(["本地最新标题"]);
        expect(journalEntries()).toHaveLength(1);
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(canvasRecoveryStorageKey("canvas-1"))).toBeUndefined();
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "error" && item.detail?.includes("本地恢复副本"))).toBe(true);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("重启读取清理意图继续收尾并阻止已确认远删的旧 ID 残留复活", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题" });
        const local = makeProject("canvas-1", { title: "本地最新标题", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        storageState.memory.set(
            CONFIRMED_REMOTE_DELETIONS_KEY,
            JSON.stringify([{ projectId: "canvas-1", confirmedAt: "2026-12-21T00:00:00Z", recoverySavedAt: "2026-12-21T00:00:00Z" }]),
        );
        const { sync, getProjects, applyCanvasOperations, flushPersistence } = createHarness({ projects: [local], remoteProjects: [] });

        await sync.initializeRemoteUserDataSession("user-1");

        expect(getProjects()).toEqual([]);
        expect(journalEntries()).toEqual([]);
        expect(baselines()).toEqual([]);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("核实远删期间切号，迟到回包不清理也不写入旧/新账号", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题" });
        const local = makeProject("canvas-1", { title: "旧账号本地稿", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        let resolveStatus: (value: { revision: number; exists: boolean; serverTime: string; leases: never[] }) => void = () => undefined;
        let signalStatusCalled: () => void = () => undefined;
        const statusCalled = new Promise<void>((resolve) => {
            signalStatusCalled = resolve;
        });
        const statusPromise = new Promise<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>((resolve) => {
            resolveStatus = resolve;
        });
        const { sync, getProjects, getCanvasSyncStatus, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: () => {
                signalStatusCalled();
                return statusPromise;
            },
        });

        const running = sync.syncRemoteUserData("user-1");
        await statusCalled;
        expect(getCanvasSyncStatus).toHaveBeenCalledWith("canvas-1");
        sync.resetRemoteUserDataSync();
        resolveStatus({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        await running;

        expect(getProjects().map((item) => item.title)).toEqual(["旧账号本地稿"]);
        expect(storageState.memory.get(canvasRecoveryStorageKey("canvas-1"))).toBeUndefined();
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(flushPersistence).not.toHaveBeenCalled();
    });

    it("等待远删核实期间本地 A→B：exists=true 保留 B、入队 journal 并标记待核对，不写回请求前 A", async () => {
        const local = makeProject("canvas-1", { title: "A", revision: 3 });
        const baselineA = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        putBaselines([baselineA]);
        const status = deferred<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>();
        const statusStarted = deferred<void>();
        const { sync, getProjects, editProject, saveStatuses, getCanvasSyncStatus, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: () => {
                statusStarted.resolve();
                return status.promise;
            },
        });

        const running = sync.syncRemoteUserData("user-1");
        await statusStarted.promise;
        editProject("canvas-1", { title: "B", updatedAt: "2026-12-21T00:00:01Z" });
        status.resolve({ revision: 1, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        await running;

        expect(getProjects().map((item) => item.title)).toEqual(["B"]);
        const entries = journalEntries();
        expect(entries).toHaveLength(1);
        expect(entries[0]?.projectId).toBe("canvas-1");
        expect(entries[0]?.baseline?.title).toBe("云端旧标题");
        expect(entries[0]?.request.baseRevision).toBe(3);
        expect(entries[0]?.request.mutationId).toBeTruthy();
        expect(entries[0]?.request.operations).toContainEqual({ type: "set_field", field: "title", value: "B", beforeValue: "云端旧标题" });
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(canvasRecoveryStorageKey("canvas-1"))).toBeUndefined();
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(getCanvasSyncStatus).toHaveBeenCalledTimes(1);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "conflict" && item.detail?.includes("云端画布列表缺少该项") && item.detail?.includes("待核对"))).toBe(true);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("等待远删核实期间本地 A→B：网络异常保留 B、入队 journal 并标记待核对，不误删", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        putBaselines([baseline]);
        const status = deferred<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>();
        const statusStarted = deferred<void>();
        const { sync, getProjects, editProject, saveStatuses, getCanvasSyncStatus, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: () => {
                statusStarted.resolve();
                return status.promise;
            },
        });

        const running = sync.syncRemoteUserData("user-1");
        await statusStarted.promise;
        editProject("canvas-1", { title: "B", updatedAt: "2026-12-21T00:00:01Z" });
        status.reject(new Error("网络异常"));
        await running;

        expect(getProjects().map((item) => item.title)).toEqual(["B"]);
        const entries = journalEntries();
        expect(entries).toHaveLength(1);
        expect(entries[0]?.localPrepared.title).toBe("B");
        expect(entries[0]?.baseline?.title).toBe("云端旧标题");
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(canvasRecoveryStorageKey("canvas-1"))).toBeUndefined();
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(getCanvasSyncStatus).toHaveBeenCalledTimes(1);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "conflict" && item.detail?.includes("无法确认云端画布删除状态") && item.detail?.includes("待核对"))).toBe(true);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("等待远删核实期间本地 A→B：exists=false 恢复副本保存最新 B 后再清理", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        putBaselines([baseline]);
        const status = deferred<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>();
        const statusStarted = deferred<void>();
        const { sync, getProjects, editProject, saveStatuses, getCanvasSyncStatus, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: () => {
                statusStarted.resolve();
                return status.promise;
            },
        });

        const running = sync.syncRemoteUserData("user-1");
        await statusStarted.promise;
        editProject("canvas-1", { title: "B", updatedAt: "2026-12-21T00:00:01Z" });
        status.resolve({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        await running;

        expect(getProjects()).toEqual([]);
        const recovery = JSON.parse(storageState.memory.get(canvasRecoveryStorageKey("canvas-1")) || "[]") as Array<{ project: CanvasProject; reason?: string }>;
        expect(recovery).toHaveLength(1);
        expect(recovery[0]?.project.title).toBe("B");
        expect(recovery[0]?.reason).toBe("remote_deleted");
        const backups = await listCanvasRecoveryBackups(recoverySnapshotStorage());
        expect(backups.map((item) => item.title)).toEqual(["B"]);
        expect(JSON.parse(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]").map((item: { projectId: string }) => item.projectId)).toEqual(["canvas-1"]);
        expect(journalEntries()).toEqual([]);
        expect(baselines()).toEqual([]);
        expect(getCanvasSyncStatus).toHaveBeenCalledTimes(1);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "conflict")).toBe(false);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("恢复副本索引写失败时保留原稿与 journal，恢复副本仍可枚举发现并支持重试", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "本地最新标题", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        storageState.failSetKeys.add("canvas-recovery-index");
        const { sync, getProjects, saveStatuses, getCanvasSyncStatus, applyCanvasOperations, flushPersistence } = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });

        await sync.syncRemoteUserData("user-1");

        expect(getProjects().map((item) => item.title)).toEqual(["本地最新标题"]);
        expect(journalEntries()).toHaveLength(1);
        expect(journalEntries()[0]?.request.mutationId).toBe("m-1");
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(canvasRecoveryStorageKey("canvas-1"))).toBeDefined();
        const backups = await listCanvasRecoveryBackups(recoverySnapshotStorage());
        expect(backups).toHaveLength(1);
        expect(backups[0]).toMatchObject({ projectId: "canvas-1", title: "本地最新标题", reason: "remote_deleted" });
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "error" && item.detail?.includes("本地恢复副本"))).toBe(true);
        expect(flushPersistence).toHaveBeenCalled();

        storageState.failSetKeys.delete("canvas-recovery-index");
        await sync.syncRemoteUserData("user-1");

        expect(getProjects()).toEqual([]);
        expect(journalEntries()).toEqual([]);
        expect(baselines()).toEqual([]);
        expect(JSON.parse(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]").map((item: { projectId: string }) => item.projectId)).toEqual(["canvas-1"]);
        expect((await listCanvasRecoveryBackups(recoverySnapshotStorage()))[0]?.title).toBe("本地最新标题");
        expect(getCanvasSyncStatus).toHaveBeenCalledTimes(2);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
    });

    it("恢复备份写入期间本地 B→C：不得用旧备份授权清理新内容，恢复副本保留最新 C", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "B", revision: 3 });
        putBaselines([baseline]);
        let harness: ReturnType<typeof createHarness> | null = null;
        let editedDuringBackup = false;
        storageState.beforeSet = (key) => {
            if (!editedDuringBackup && key === canvasRecoveryStorageKey("canvas-1")) {
                editedDuringBackup = true;
                harness?.editProject("canvas-1", { title: "C", updatedAt: "2026-12-21T00:00:02Z" });
            }
        };
        harness = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });
        const { sync, getProjects, saveStatuses, applyCanvasOperations, flushPersistence } = harness;

        await sync.syncRemoteUserData("user-1");

        expect(editedDuringBackup).toBe(true);
        expect(getProjects().map((item) => item.title)).toEqual(["C"]);
        const recovery = JSON.parse(storageState.memory.get(canvasRecoveryStorageKey("canvas-1")) || "[]") as Array<{ project: CanvasProject; reason?: string }>;
        expect(recovery.at(-1)?.project.title).toBe("C");
        expect((await listCanvasRecoveryBackups(recoverySnapshotStorage()))[0]?.title).toBe("C");
        expect(journalEntries()).toHaveLength(1);
        expect(journalEntries()[0]?.localPrepared.title).toBe("C");
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(applyCanvasOperations).not.toHaveBeenCalled();
        expect(saveStatuses.some((item) => item.status === "conflict" && item.detail?.includes("继续编辑") && item.detail?.includes("待核对"))).toBe(true);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("恢复备份写入期间切号：迟到回包不写清理意图、不清理原稿也不写新账号", async () => {
        const baseline = makeProject("canvas-1", { title: "云端旧标题", revision: 3 });
        const local = makeProject("canvas-1", { title: "B", revision: 3 });
        putBaselines([baseline]);
        putJournal([pendingEntry(local, baseline)]);
        let switched = false;
        let syncRef: ReturnType<typeof createHarness>["sync"] | null = null;
        storageState.beforeSet = (key) => {
            if (!switched && key === canvasRecoveryStorageKey("canvas-1")) {
                switched = true;
                syncRef?.resetRemoteUserDataSync();
                storageState.session.accountId = "user-2";
                setActiveUserScope("user-2");
            }
        };
        const harness = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });
        syncRef = harness.sync;

        await harness.sync.syncRemoteUserData("user-1");

        expect(switched).toBe(true);
        expect(harness.getProjects().map((item) => item.title)).toEqual(["B"]);
        expect(journalEntries()).toHaveLength(1);
        expect(baselines().map((item) => item.id)).toEqual(["canvas-1"]);
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(harness.applyCanvasOperations).not.toHaveBeenCalled();
        expect(harness.flushPersistence).not.toHaveBeenCalled();
    });

    it("双标签交错编辑：以共享 journal 的最新编辑生成恢复副本，只清理已确认删除的项目", async () => {
        const baseline = makeProject("canvas-1", { title: "A", revision: 3 });
        const staleLocal = makeProject("canvas-1", { title: "A", revision: 3 });
        const pendingNewer = makeProject("canvas-1", { title: "B", revision: 3, updatedAt: "2026-12-21T00:00:02Z" });
        const otherBaseline = makeProject("canvas-2", { title: "另一画布", revision: 1 });
        const otherLocal = makeProject("canvas-2", { title: "另一画布B", revision: 1, updatedAt: "2026-12-21T00:00:03Z" });
        putBaselines([baseline, otherBaseline]);
        putJournal([
            pendingEntry(pendingNewer, baseline),
            {
                ...pendingEntry(otherLocal, otherBaseline),
                projectId: "canvas-2",
                request: { mutationId: "m-2", baseRevision: 1, operations: [{ type: "set_field", field: "title", value: "另一画布B", beforeValue: "另一画布" }] },
            },
        ]);
        const { sync, getProjects, applyCanvasOperations } = createHarness({
            projects: [staleLocal, otherLocal],
            remoteProjects: [otherBaseline],
            getCanvasSyncStatus: async () => ({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] }),
        });

        await sync.syncRemoteUserData("user-1");

        expect(getProjects().map((item) => item.title)).toEqual(["另一画布B"]);
        expect(journalEntries().map((item) => item.projectId)).toEqual(["canvas-2"]);
        expect(journalEntries()[0]?.request.mutationId).toBe("m-2");
        const recovery = JSON.parse(storageState.memory.get(canvasRecoveryStorageKey("canvas-1")) || "[]") as Array<{ project: CanvasProject }>;
        expect(recovery.at(-1)?.project.title).toBe("B");
        expect((await listCanvasRecoveryBackups(recoverySnapshotStorage()))[0]?.title).toBe("B");
        expect(JSON.parse(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]").map((item: { projectId: string }) => item.projectId)).toEqual(["canvas-1"]);
        expect(baselines().map((item) => item.id)).toEqual(["canvas-2"]);
        expect(applyCanvasOperations).not.toHaveBeenCalled();
    });

    it("等待远删核实期间新建项目与本地删除：不复活已删除项目，保留新项目并入队", async () => {
        const baseline = makeProject("canvas-1", { title: "A", revision: 3 });
        const local = makeProject("canvas-1", { title: "A", revision: 3 });
        putBaselines([baseline]);
        const status = deferred<{ revision: number; exists: boolean; serverTime: string; leases: never[] }>();
        const statusStarted = deferred<void>();
        const harness = createHarness({
            projects: [local],
            remoteProjects: [],
            getCanvasSyncStatus: () => {
                statusStarted.resolve();
                return status.promise;
            },
        });
        const running = harness.sync.syncRemoteUserData("user-1");
        await statusStarted.promise;
        const newProject = makeProject("canvas-new", { title: "等待期间新建", revision: 0 });
        harness.setProjects([newProject]);
        status.resolve({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        await running;

        expect(harness.getProjects().map((item) => item.id)).toEqual(["canvas-new"]);
        const entries = journalEntries();
        expect(entries.map((item) => item.projectId)).toEqual(["canvas-new"]);
        expect(entries[0]?.request.operations[0]?.type).toBe("create_canvas");
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(harness.applyCanvasOperations).not.toHaveBeenCalled();
    });
});
