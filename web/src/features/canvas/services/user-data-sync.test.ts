import assert from "node:assert/strict";
import { beforeEach, describe, expect, test, vi } from "vitest";

const storageControl = vi.hoisted(() => ({
    store: new Map<string, string>(),
    failNextSetMatch: null as ((key: string) => boolean) | null,
    onSetMatch: null as ((key: string) => void) | null,
}));

vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: (scope = "default") => ({
        getItem: async (key: string) => storageControl.store.get(`${scope}:${key}`) ?? null,
        setItem: async (key: string, value: string) => {
            if (storageControl.failNextSetMatch?.(key)) {
                storageControl.failNextSetMatch = null;
                throw new Error("磁盘空间不足");
            }
            storageControl.store.set(`${scope}:${key}`, value);
            storageControl.onSetMatch?.(key);
        },
        removeItem: async (key: string) => {
            storageControl.store.delete(`${scope}:${key}`);
        },
        keys: async () => {
            const prefix = `${scope}:`;
            return [...storageControl.store.keys()]
                .filter((item) => item.startsWith(prefix))
                .map((item) => item.slice(prefix.length));
        },
    }),
}));

vi.mock("@/shared/lib/query-client", () => ({
    appQueryClient: { invalidateQueries: vi.fn(async () => undefined) },
}));

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { buildCanvasOperations, validateCanvasMutationRequest } from "@/features/canvas/lib/canvas-operations";
import { createUserDataSync } from "@/features/canvas/services/user-data-sync";
import { readPendingCanvasMutationJournal } from "@/features/canvas/services/sync/mutations";
import { listCanvasRecoveryBackups } from "@/features/canvas/services/sync/recovery";
import type { CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { setAuthUserSnapshot } from "@/shared/auth/session-snapshot";
import { setActiveUserScope } from "@/shared/lib/user-scope";
import { clearClientDiagnostics, listClientDiagnostics } from "@/shared/lib/client-diagnostics";
import type { Asset } from "@/shared/types/asset";

function project(partial: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "canvas-1",
        title: "画布",
        createdAt: "2026-12-18T00:00:00Z",
        updatedAt: "2026-12-18T00:00:00Z",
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
        ...partial,
    };
}

test("incremental create emits create_canvas when no baseline exists", () => {
    const next = project({
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 100, height: 80 }],
    });
    const operations = buildCanvasOperations(undefined, next);
    assert.equal(operations[0]?.type, "create_canvas");
    if (operations[0]?.type === "create_canvas") {
        assert.equal(Object.prototype.hasOwnProperty.call(operations[0].patch, "createdAt"), false);
        assert.equal(Object.prototype.hasOwnProperty.call(operations[0].patch, "updatedAt"), false);
        assert.equal(operations[0].patch?.title, "画布");
    }
    assert.equal(operations.some((operation) => operation.type === "create_node"), true);
});

test("journal 严格拒绝缺失版本和字段", () => {
    assert.throws(() => validateCanvasMutationRequest({ mutationId: "mut-2", operations: [{ type: "set_field", field: "title", value: "B", beforeValue: "A" }] }));
});

test("hydrate 合并保留本地较新画布并标记 dirty，已确认基线缺项只返回删除候选", async () => {
    const localNewer = project({ id: "canvas-1", title: "本地新标题", updatedAt: "2026-12-19T00:00:00Z", revision: 4 });
    const remoteOlder = project({ id: "canvas-1", title: "远端旧标题", updatedAt: "2026-12-18T00:00:00Z", revision: 4 });
    const localOnly = project({ id: "canvas-local", updatedAt: "2026-12-19T00:00:00Z" });
    const { mergeRemoteCanvasSnapshot } = await import("@/features/canvas/services/sync/hydrate");
    const { merged, acknowledgedRemote, dirtyProjects, missingAcknowledgedProjects } = mergeRemoteCanvasSnapshot(
        [localNewer, localOnly],
        [remoteOlder, project({ id: "canvas-remote" })],
        new Set(["canvas-1"]),
    );
    assert.deepEqual(merged.map((item) => item.id), ["canvas-1", "canvas-remote", "canvas-local"]);
    assert.equal(merged[0]?.title, "本地新标题");
    assert.equal(merged[0]?.revision, 4);
    assert.deepEqual(acknowledgedRemote.map((item) => item.id), ["canvas-1", "canvas-remote"]);
    assert.deepEqual(dirtyProjects.map((item) => item.id), ["canvas-1", "canvas-local"]);
    assert.deepEqual(missingAcknowledgedProjects, []);

    // 列表缺项只返回删除候选并保留在 merged 中；数字 revision 不能当作已确认基线。
    const missingConfirmed = mergeRemoteCanvasSnapshot([localNewer], [], new Set(["canvas-1"]));
    assert.deepEqual(missingConfirmed.merged.map((item) => item.id), ["canvas-1"]);
    assert.deepEqual(missingConfirmed.missingAcknowledgedProjects.map((item) => item.id), ["canvas-1"]);
    const numericOnly = mergeRemoteCanvasSnapshot([localNewer], [], new Set());
    assert.deepEqual(numericOnly.missingAcknowledgedProjects, []);
    assert.deepEqual(numericOnly.merged.map((item) => item.id), ["canvas-1"]);
    assert.deepEqual(numericOnly.dirtyProjects.map((item) => item.id), ["canvas-1"]);
});

test("journal 解析严格拒绝损坏记录并修复缺失字段", async () => {
    const { parsePendingCanvasMutationJournal } = await import("@/features/canvas/services/sync/mutations");
    assert.deepEqual(parsePendingCanvasMutationJournal(null), { entries: [], repaired: false });
    assert.throws(() => parsePendingCanvasMutationJournal("{oops"), SyntaxError);
    assert.throws(() => parsePendingCanvasMutationJournal(JSON.stringify([{ projectId: "canvas-1" }])), /画布待同步请求格式无效/);

    const baseline = project({ title: "旧标题" });
    const localPrepared = project({ title: "新标题" });
    const raw = JSON.stringify([
        {
            projectId: "canvas-1",
            request: {
                mutationId: "mut-1",
                operations: [{ type: "set_field", field: "title", value: undefined, beforeValue: undefined }],
            },
            baseline,
            prepared: localPrepared,
            localPrepared,
            createdAt: "2026-12-18T00:00:00Z",
        },
    ]);
    assert.throws(() => parsePendingCanvasMutationJournal(raw), /画布待同步请求格式无效/);
});

test("会话串行执行器按顺序执行并在失败后继续接收任务", async () => {
    const { createSyncExclusiveRunner } = await import("@/features/canvas/services/sync/session");
    const runner = createSyncExclusiveRunner();
    const order: string[] = [];
    const first = runner.run(async () => {
        await new Promise((resolve) => setTimeout(resolve, 5));
        order.push("first");
        throw new Error("boom");
    });
    const second = runner.run(async () => {
        order.push("second");
        return 42;
    });
    await assert.rejects(first, /boom/);
    assert.equal(await second, 42);
    assert.deepEqual(order, ["first", "second"]);
    runner.reset();
    assert.equal(await runner.run(async () => "reset"), "reset");
});

test("损坏 journal 直接重置为空 v2 journal，不保留冗余历史备份键", async () => {
    const {
        CANVAS_MUTATION_JOURNAL_KEY,
        resetCorruptCanvasMutationJournal,
    } = await import("@/features/canvas/services/sync/mutations");
    const memory = new Map<string, string>([[CANVAS_MUTATION_JOURNAL_KEY, "{broken"]]);
    const storage = {
        getItem: async (key: string) => memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            memory.set(key, value);
        },
        removeItem: async (key: string) => {
            memory.delete(key);
        },
    };
    await resetCorruptCanvasMutationJournal(storage);
    assert.deepEqual(JSON.parse(memory.get(CANVAS_MUTATION_JOURNAL_KEY)!), { version: 3, ids: [] });
    assert.deepEqual([...memory.keys()], [CANVAS_MUTATION_JOURNAL_KEY]);
});

test("画布版本冲突统一使用 canvas_revision_conflict 文案与重试判定", async () => {
    const { ApiError } = await import("@/shared/api/client");
    const { canReconcileCanvasRejection, formatCanvasSyncError, isRetryableRemoteSyncError } = await import("@/features/canvas/services/sync/retry");
    const conflict = new ApiError("revision conflict", 409, "canvas_revision_conflict");
    assert.equal(formatCanvasSyncError(conflict), "画布已被其他写入更新，正在合并后重试");
    assert.equal(canReconcileCanvasRejection(conflict), true);
    assert.equal(isRetryableRemoteSyncError(conflict), true);

    const fieldConflict = new ApiError("field conflict", 409, "canvas_field_conflict");
    assert.equal(formatCanvasSyncError(fieldConflict), "画布节点存在并发字段冲突，正在合并后重试");
    assert.equal(canReconcileCanvasRejection(fieldConflict), true);
    assert.equal(isRetryableRemoteSyncError(fieldConflict), true);
});

test("viewport 等展示字段不写入云端操作", () => {
    const base = project({ title: "标题", viewport: { x: 0, y: 0, k: 1 } });
    const moved = { ...base, viewport: { x: 320, y: 180, k: 1.5 } };
    assert.deepEqual(buildCanvasOperations(base, moved), []);
    const renamed = { ...moved, title: "新标题" };
    const ops = buildCanvasOperations(base, renamed);
    assert.equal(ops.length, 1);
    assert.equal(ops[0]?.type, "set_field");
    if (ops[0]?.type === "set_field") assert.equal(ops[0].field, "title");
});

describe("Outbox 快照、诊断上报打通与冲突安全逃生通道", () => {
    function createOutboxHarness(input: {
        userId: string;
        initialProjects: CanvasProject[];
        remoteProjects?: CanvasProject[];
        getCanvasProject?: CanvasRemotePort["getCanvasProject"];
        applyCanvasOperations?: CanvasRemotePort["applyCanvasOperations"];
        bindNodes?: (payload: { nodes: CanvasProject["nodes"] }) => {
            nodes: CanvasProject["nodes"];
            changedNodeIds: string[];
        };
    }) {
        let projects = structuredClone(input.initialProjects);
        const localVersions = new Map<string, number>(projects.map((item) => [item.id, 1]));
        const canvasListeners = new Set<(items: CanvasProject[]) => void>();
        const notifyCanvas = (next: CanvasProject[], bumpVersions = false) => {
            projects = next;
            if (bumpVersions) {
                for (const item of next) {
                    localVersions.set(item.id, (localVersions.get(item.id) ?? 0) + 1);
                }
            }
            for (const listener of canvasListeners) listener(projects);
        };
        const saveStatuses: Array<{ id: string; status: string; detail?: string }> = [];
        const getCanvasProject = vi.fn(
            input.getCanvasProject ??
                (async (id: string) => ({
                    project: structuredClone(
                        (input.remoteProjects ?? input.initialProjects).find((item) => item.id === id) ?? project({ id }),
                    ),
                    notModified: false,
                })),
        );
        const applyCanvasOperations = vi.fn(
            input.applyCanvasOperations ??
                (async (_id: string) => {
                    throw Object.assign(new Error("conflict"), { status: 409, reason: "canvas_field_conflict" });
                }),
        );
        const remote = {
            getUserDataSnapshot: vi.fn(async () => ({
                projects: structuredClone(input.remoteProjects ?? []),
                assetRevisions: [],
            })),
            getCanvasProject,
            getCanvasSyncStatus: vi.fn(async () => ({ revision: 1, exists: true, serverTime: "2026-12-27T00:00:00Z", leases: [] })),
            applyCanvasOperations,
            listAssetsPage: vi.fn(async () => ({ assets: [], page: 1, pageSize: 20, total: 0, hasMore: false })),
            upsertAsset: vi.fn(async () => ({ asset: { id: "asset-1" } })),
            getAssetsByIds: vi.fn(async () => ({ assets: [] })),
            deleteAssets: vi.fn(async () => ({ ids: [] })),
            deleteCanvasProjects: vi.fn(async () => {
                throw new Error("远端删除网络超时");
            }),
            changeCanvasEditLease: vi.fn(async () => ({ granted: true, leases: [] })),
            ensureRemoteResourceReferences: vi.fn(async <T,>(value: T) => value),
            restoreRemoteTextNodeContents: vi.fn(async <T,>(value: T) => value),
            createMediaReferencePendingError: (keys: string[]) =>
                Object.assign(new Error(keys.join(",")), { name: "CanvasMediaReferencePendingError", keys }),
        } as unknown as CanvasRemotePort;
        const canvasPort = {
            getProjects: () => projects,
            setProjects: (next: CanvasProject[]) => {
                notifyCanvas(next, true);
            },
            updateProjects: (updater: (items: CanvasProject[]) => CanvasProject[]) => {
                notifyCanvas(updater(projects), true);
            },
            setSaveStatus: (id: string, status: string, detail?: string) => {
                saveStatuses.push({ id, status, detail });
            },
            subscribe: (listener: (items: CanvasProject[]) => void) => {
                canvasListeners.add(listener);
                return () => canvasListeners.delete(listener);
            },
            getProjectLocalVersion: (projectId: string) => localVersions.get(projectId) ?? 0,
            flushPersistence: vi.fn(async () => undefined),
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
            bindNodes: (payload: { nodes: CanvasProject["nodes"] }) => {
                const custom = input.bindNodes?.(payload);
                return {
                    nodes: custom?.nodes ?? payload.nodes,
                    changedNodeIds: custom?.changedNodeIds ?? [],
                    registeredAssetIds: [],
                    pendingVerificationIds: [],
                    pendingVerificationNodeIds: [],
                    pendingMaterializationNodeIds: [],
                    blocked: [],
                };
            },
        };
        const sync = createUserDataSync({ canvas: canvasPort as never, asset: assetPort as never }, mediaAssets as never, remote);
        return {
            sync,
            getProjects: () => projects,
            setProjects: (next: CanvasProject[]) => {
                notifyCanvas(next, true);
            },
            saveStatuses,
            getCanvasProject,
            applyCanvasOperations,
        };
    }

    beforeEach(() => {
        storageControl.store.clear();
        storageControl.failNextSetMatch = null;
        storageControl.onSetMatch = null;
        clearClientDiagnostics();
    });

    test("getCanvasSyncOutboxSnapshot 汇总待同步变更与待确认删除，同步冲突自动写入诊断环缓", async () => {
        const userId = "outbox-user-1";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const baseA = project({ id: "canvas-a", title: "画布 A", revision: 2 });
        const localA = project({
            id: "canvas-a",
            title: "画布 A（冲突修改）",
            revision: 2,
            updatedAt: "2026-12-27T02:00:00Z",
        });
        const deleteTarget = project({ id: "canvas-del", title: "待删除画布", revision: 3 });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localA, deleteTarget],
            remoteProjects: [baseA, deleteTarget],
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });
        const listener = vi.fn();
        const unsubscribe = harness.sync.subscribeCanvasSyncOutbox(listener);

        await harness.sync.syncRemoteUserData(userId);
        // 制造一笔待同步删除（远端删除失败后滞留于 delete outbox）
        await expect(harness.sync.deleteCanvasProjectsWithRemoteSync(["canvas-del"])).rejects.toThrow(/远端删除网络超时/);

        // 触发保存并命中 400 冲突，写死 journal 与诊断事件
        await expect(harness.sync.saveRemoteUserDataNow("canvas-a")).rejects.toThrow();

        const snapshot1 = harness.sync.getCanvasSyncOutboxSnapshot();
        const snapshot2 = harness.sync.getCanvasSyncOutboxSnapshot();
        // 相同状态引用稳定，适配 useSyncExternalStore
        expect(snapshot1).toBe(snapshot2);
        expect(snapshot1.phase).toBe("ready");
        expect(snapshot1.syncing).toBe(false);
        expect(snapshot1.pendingMutations).toHaveLength(1);
        expect(snapshot1.pendingMutations[0]).toMatchObject({
            projectId: "canvas-a",
            projectTitle: "画布 A（冲突修改）",
            baseRevision: 2,
            operationCount: 1,
        });
        expect(snapshot1.pendingDeletes).toHaveLength(1);
        expect(snapshot1.pendingDeletes[0]).toMatchObject({
            projectId: "canvas-del",
            title: "待删除画布",
            error: "远端删除网络超时",
        });
        expect(listener).toHaveBeenCalled();

        // 冲突自动打通 A2 诊断环缓
        const syncDiagnostics = listClientDiagnostics().filter(
            (item) => item.category === "sync" && item.projectId === "canvas-a" && item.code === "conflict",
        );
        expect(syncDiagnostics.length).toBeGreaterThanOrEqual(1);
        unsubscribe();
    });

    test("resolveCanvasConflictWithRemote 先可靠写入恢复副本，再清空阻塞 journal 并采用云端最新 revision", async () => {
        const userId = "outbox-user-2";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端基线 v3", revision: 3 });
        const localConflicted = project({
            id: "canvas-1",
            title: "本地冲突稿",
            revision: 3,
            updatedAt: "2026-12-27T05:00:00Z",
            viewport: { x: 120, y: 80, k: 1.25 },
            nodes: [{ id: "local-n1", type: CanvasNodeType.Text, title: "本地灵感", position: { x: 10, y: 20 }, width: 200, height: 100 }],
        });
        const remoteLatest = project({
            id: "canvas-1",
            title: "云端最新 v6",
            revision: 6,
            updatedAt: "2026-12-27T06:00:00Z",
            nodes: [{ id: "remote-n1", type: CanvasNodeType.Text, title: "云端定稿", position: { x: 0, y: 0 }, width: 220, height: 120 }],
        });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => ({ project: structuredClone(remoteLatest), notModified: false }),
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);

        // 执行冲突安全逃生通道
        await harness.sync.resolveCanvasConflictWithRemote("canvas-1");

        // 1. 原本地冲突稿已可靠写入恢复副本（reason === "conflict_reset"）
        const backups = await listCanvasRecoveryBackups(scopedIndexedDbStorage(userId));
        expect(backups).toHaveLength(1);
        expect(backups[0]).toMatchObject({
            projectId: "canvas-1",
            title: "本地冲突稿",
            reason: "conflict_reset",
            nodeCount: 1,
        });

        // 2. 阻塞 journal 已清空并落盘
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(0);
        const persistedJournal = await readPendingCanvasMutationJournal(scopedIndexedDbStorage(userId));
        expect(persistedJournal.entries).toHaveLength(0);

        // 3. 本地 Store 已采用云端最新 v6 且保留本地视口，状态恢复为 saved
        const latestLocal = harness.getProjects().find((item) => item.id === "canvas-1");
        expect(latestLocal?.title).toBe("云端最新 v6");
        expect(latestLocal?.revision).toBe(6);
        expect(latestLocal?.nodes.map((node) => node.id)).toEqual(["remote-n1"]);
        expect(latestLocal?.viewport).toEqual({ x: 120, y: 80, k: 1.25 });
        expect(harness.saveStatuses.at(-1)).toMatchObject({ id: "canvas-1", status: "saved" });
        expect(harness.sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(false);
    });

    test("resolveCanvasConflictWithRemote 恢复副本写失败时立即中止，绝不清理阻塞 journal 或覆盖本地画布", async () => {
        const userId = "outbox-user-3";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端旧稿", revision: 2 });
        const localConflicted = project({
            id: "canvas-1",
            title: "绝不能丢失的本地冲突稿",
            revision: 2,
            updatedAt: "2026-12-27T05:00:00Z",
        });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);

        // 注入恢复副本写入失败
        storageControl.failNextSetMatch = (key) => key.includes("canvas-unverified-recovery");
        await expect(harness.sync.resolveCanvasConflictWithRemote("canvas-1")).rejects.toThrow(/磁盘空间不足/);

        // 验证未请求拉取远端覆盖、阻塞 journal 与本地冲突稿完整保留
        expect(harness.getCanvasProject).not.toHaveBeenCalled();
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);
        expect(harness.getProjects()[0]?.title).toBe("绝不能丢失的本地冲突稿");
    });

    test("resolveCanvasConflictWithRemote 拉取云端失败时不提前清空阻塞 journal", async () => {
        const userId = "outbox-user-4";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端旧稿", revision: 2 });
        const localConflicted = project({
            id: "canvas-1",
            title: "断网保留本地稿",
            revision: 2,
            updatedAt: "2026-12-27T05:00:00Z",
        });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => {
                throw new Error("网络连接已断开");
            },
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();

        await expect(harness.sync.resolveCanvasConflictWithRemote("canvas-1")).rejects.toThrow(/网络连接已断开/);

        // 备份已落盘且阻塞 journal 完好无损
        const backups = await listCanvasRecoveryBackups(scopedIndexedDbStorage(userId));
        expect(backups[0]?.reason).toBe("conflict_reset");
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);
        expect(harness.getProjects()[0]?.title).toBe("断网保留本地稿");
    });

    test("resolveCanvasConflictWithRemote 在 IDB 清理 journal 失败时不提前清除内存 pendingCanvasMutations 或覆盖本地画布", async () => {
        const userId = "outbox-user-5";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端旧稿", revision: 2 });
        const localConflicted = project({
            id: "canvas-1",
            title: "等待清理 journal 的本地稿",
            revision: 2,
            updatedAt: "2026-12-27T05:00:00Z",
        });
        const remoteLatest = project({ id: "canvas-1", title: "云端最新 v5", revision: 5 });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => ({ project: structuredClone(remoteLatest), notModified: false }),
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);

        storageControl.failNextSetMatch = (key) => key.includes("canvas-mutation-journal");
        await expect(harness.sync.resolveCanvasConflictWithRemote("canvas-1")).rejects.toThrow(/磁盘空间不足/);

        // 写盘清理 journal 失败后，内存 pendingCanvasMutations 与本地 Store 必须原封不动
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);
        expect(harness.getProjects()[0]?.title).toBe("等待清理 journal 的本地稿");
    });

    test("resolveCanvasConflictWithRemote 拉取远端期间本地产生新编辑时三方合并保留新编辑而不盲目覆盖", async () => {
        const userId = "outbox-user-6";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端基线 v3", revision: 3 });
        const localConflicted = project({
            id: "canvas-1",
            title: "冲突前本地稿",
            revision: 3,
            updatedAt: "2026-12-27T05:00:00Z",
            nodes: [{ id: "old-conflict-node", type: CanvasNodeType.Text, title: "旧冲突节点", position: { x: 0, y: 0 }, width: 200, height: 100 }],
        });
        const remoteLatest = project({
            id: "canvas-1",
            title: "云端最新 v6",
            revision: 6,
            updatedAt: "2026-12-27T06:00:00Z",
            nodes: [{ id: "remote-n1", type: CanvasNodeType.Text, title: "云端节点", position: { x: 0, y: 0 }, width: 220, height: 120 }],
        });

        let simulateLocalEditDuringFetch: (() => void) | undefined;
        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => {
                // 模拟远端请求飞行途中用户又在画布新增了一个新节点
                simulateLocalEditDuringFetch?.();
                return { project: structuredClone(remoteLatest), notModified: false };
            },
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        simulateLocalEditDuringFetch = () => {
            harness.setProjects(
                harness.getProjects().map((current) =>
                    current.id === "canvas-1"
                        ? {
                              ...current,
                              nodes: [
                                  ...current.nodes,
                                  { id: "new-during-fetch", type: CanvasNodeType.Text, title: "拉取期新建节点", position: { x: 300, y: 0 }, width: 200, height: 100 },
                              ],
                          }
                        : current,
                ),
            );
        };

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();

        await harness.sync.resolveCanvasConflictWithRemote("canvas-1");

        const merged = harness.getProjects().find((item) => item.id === "canvas-1");
        const nodeIds = merged?.nodes.map((node) => node.id).sort();
        expect(nodeIds).toEqual(["new-during-fetch", "remote-n1"]);
        expect(harness.saveStatuses.at(-1)).toMatchObject({ id: "canvas-1", status: "pending" });
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);
    });

    test("resolveCanvasConflictWithRemote 在 mediaAssets.bindNodes 补写 assetId 之后计算 remoteContentHash，杜绝基线漂移", async () => {
        const { canvasContentHash } = await import("@/features/canvas/lib/canvas-content");
        const userId = "outbox-user-7";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "旧基线", revision: 2 });
        const localConflicted = project({
            id: "canvas-1",
            title: "冲突稿",
            revision: 2,
            updatedAt: "2026-12-27T05:00:00Z",
        });
        const remoteLatest = project({
            id: "canvas-1",
            title: "云端带媒体画布",
            revision: 4,
            nodes: [
                {
                    id: "img-1",
                    type: CanvasNodeType.Image,
                    title: "图",
                    position: { x: 0, y: 0 },
                    width: 200,
                    height: 200,
                    metadata: { storageKey: "resource:res-1", content: "/api/resources/res-1/file" },
                },
            ],
        });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => ({ project: structuredClone(remoteLatest), notModified: false }),
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
            bindNodes: ({ nodes }) => ({
                nodes: nodes.map((node) =>
                    node.id === "img-1" ? { ...node, metadata: { ...node.metadata, assetId: "bound-asset-42" } } : node,
                ),
                changedNodeIds: ["img-1"],
            }),
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();
        await harness.sync.resolveCanvasConflictWithRemote("canvas-1");

        const saved = harness.getProjects().find((item) => item.id === "canvas-1")!;
        expect(saved.nodes[0]?.metadata?.assetId).toBe("bound-asset-42");
        expect(saved.remoteContentHash).toBe(await canvasContentHash(saved));
    });

    test("resolveCanvasConflictWithRemote 在 writePendingCanvasMutationJournal 写盘期间产生新本地编辑时，覆写 Store 前重新检测并三方合并保留", async () => {
        const userId = "outbox-user-8";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端基线 v3", revision: 3 });
        const localConflicted = project({
            id: "canvas-1",
            title: "冲突稿",
            revision: 3,
            updatedAt: "2026-12-27T05:00:00Z",
            nodes: [{ id: "old-conflict-node", type: CanvasNodeType.Text, title: "旧冲突节点", position: { x: 0, y: 0 }, width: 200, height: 100 }],
        });
        const remoteLatest = project({
            id: "canvas-1",
            title: "云端最新 v6",
            revision: 6,
            updatedAt: "2026-12-27T06:00:00Z",
            nodes: [{ id: "remote-n1", type: CanvasNodeType.Text, title: "云端节点", position: { x: 0, y: 0 }, width: 220, height: 120 }],
        });

        const harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => ({ project: structuredClone(remoteLatest), notModified: false }),
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();

        // 模拟 writePendingCanvasMutationJournal 写盘清理阻塞日志期间用户继续在本地新增节点
        let injectedDuringJournalWrite = false;
        storageControl.onSetMatch = (key) => {
            if (!injectedDuringJournalWrite && key.includes("canvas-mutation-journal")) {
                injectedDuringJournalWrite = true;
                harness.setProjects(
                    harness.getProjects().map((current) =>
                        current.id === "canvas-1"
                            ? {
                                  ...current,
                                  nodes: [
                                      ...current.nodes,
                                      {
                                          id: "new-during-journal-write",
                                          type: CanvasNodeType.Text,
                                          title: "写盘期新建节点",
                                          position: { x: 420, y: 0 },
                                          width: 200,
                                          height: 100,
                                      },
                                  ],
                              }
                            : current,
                    ),
                );
            }
        };

        await harness.sync.resolveCanvasConflictWithRemote("canvas-1");

        expect(injectedDuringJournalWrite).toBe(true);
        const merged = harness.getProjects().find((item) => item.id === "canvas-1");
        expect(merged?.nodes.map((node) => node.id).sort()).toEqual(["new-during-journal-write", "remote-n1"]);
        expect(harness.saveStatuses.at(-1)).toMatchObject({ id: "canvas-1", status: "pending" });
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toHaveLength(1);
    });

    test("resolveCanvasConflictWithRemote 静默回写远端快照（无新本地编辑）时阻止 installRemoteUserDataAutoSync 触发多余 400ms 排同步", async () => {
        vi.useFakeTimers();
        let disposeAutoSync: (() => void) | undefined;
        try {
            const userId = "outbox-user-9";
            setAuthUserSnapshot({ id: userId, role: "user" });
            setActiveUserScope(userId);

            const remoteBase = project({ id: "canvas-1", title: "云端基线 v3", revision: 3 });
            const localConflicted = project({
                id: "canvas-1",
                title: "冲突稿",
                revision: 3,
                updatedAt: "2026-12-27T05:00:00Z",
            });
            const remoteLatest = project({
                id: "canvas-1",
                title: "云端定稿 v7",
                revision: 7,
                updatedAt: "2026-12-27T07:00:00Z",
            });

            const harness = createOutboxHarness({
                userId,
                initialProjects: [localConflicted],
                remoteProjects: [remoteBase],
                getCanvasProject: async () => ({ project: structuredClone(remoteLatest), notModified: false }),
                applyCanvasOperations: async () => {
                    throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
                },
            });

            await harness.sync.syncRemoteUserData(userId);
            await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();

            // 启用自动同步并安装 Store 订阅监听
            harness.sync.setRemoteUserDataSyncEnabled(true);
            disposeAutoSync = harness.sync.installRemoteUserDataAutoSync();
            // 清空初始排同步计数与历史状态记录
            await vi.advanceTimersByTimeAsync(500);
            harness.applyCanvasOperations.mockClear();
            harness.saveStatuses.length = 0;

            await harness.sync.resolveCanvasConflictWithRemote("canvas-1");

            // 静默回写远端快照后，不得抖动出 pending 状态，也不得置 syncQueued=true
            expect(harness.saveStatuses.filter((item) => item.id === "canvas-1").map((item) => item.status)).toEqual(["saved"]);
            expect(harness.sync.getCanvasSyncOutboxSnapshot().syncQueued).toBe(false);

            // 推进 1000ms（覆盖 400ms 自动同步延迟），确认零多余远端同步调用
            await vi.advanceTimersByTimeAsync(1000);
            expect(harness.applyCanvasOperations).not.toHaveBeenCalled();
            expect(harness.sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(false);
        } finally {
            disposeAutoSync?.();
            vi.useRealTimers();
        }
    });

    test("resolveCanvasConflictWithRemote 拉取云端期间本地已删除画布时直接放弃恢复，绝不原地复活已删画布", async () => {
        const userId = "outbox-user-10";
        setAuthUserSnapshot({ id: userId, role: "user" });
        setActiveUserScope(userId);

        const remoteBase = project({ id: "canvas-1", title: "云端基线 v3", revision: 3 });
        const localConflicted = project({
            id: "canvas-1",
            title: "冲突稿",
            revision: 3,
            updatedAt: "2026-12-27T05:00:00Z",
        });
        const remoteLatest = project({
            id: "canvas-1",
            title: "云端定稿 v8",
            revision: 8,
            updatedAt: "2026-12-27T08:00:00Z",
        });

        let harness!: ReturnType<typeof createOutboxHarness>;
        harness = createOutboxHarness({
            userId,
            initialProjects: [localConflicted],
            remoteProjects: [remoteBase],
            getCanvasProject: async () => {
                // 模拟拉取云端最新快照期间本地已删除该项目
                harness.setProjects([]);
                return { project: structuredClone(remoteLatest), notModified: false };
            },
            applyCanvasOperations: async () => {
                throw Object.assign(new Error("版本参数非法"), { status: 400, reason: "invalid_argument" });
            },
        });

        await harness.sync.syncRemoteUserData(userId);
        await expect(harness.sync.saveRemoteUserDataNow("canvas-1")).rejects.toThrow();

        await harness.sync.resolveCanvasConflictWithRemote("canvas-1");

        // 绝不得通过 `[...projects, resolvedProject]` 将已删画布原地复活
        expect(harness.getProjects()).toEqual([]);
        expect(harness.sync.getCanvasSyncOutboxSnapshot().pendingMutations).toEqual([]);
        expect(harness.sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(false);
    });
});
