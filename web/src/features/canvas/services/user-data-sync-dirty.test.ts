import { beforeEach, describe, expect, it, vi } from "vitest";

const memory = new Map<string, string>();

vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: () => ({
        getItem: async (key: string) => memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            memory.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            memory.delete(key);
        },
    }),
}));
vi.mock("@/shared/auth/session-snapshot", () => ({ currentAccountId: () => "user-1" }));
vi.mock("@/features/canvas/services/canvas-edit-leases", () => ({
    canvasEditLeases: {
        yield: vi.fn(),
        releaseAll: vi.fn(),
        reset: vi.fn(),
        proofs: vi.fn(() => []),
        versions: vi.fn(() => ({})),
        session: vi.fn(() => "session-1"),
        invalidate: vi.fn(),
        acknowledged: vi.fn(),
    },
}));

import { createUserDataSync } from "./user-data-sync";
import { CANVAS_CONFIRMED_BASELINES_KEY, canvasBaselineProjectKey, canvasJournalProjectKey } from "./sync/mutations";
import type { CanvasProject } from "@/shared/types/canvas";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";
import type { CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";
import type { CanvasMediaAssetService } from "@/features/canvas/services/canvas-media-assets";

function makeProject(overrides: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "canvas-1",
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

describe("user-data-sync saveRemoteCanvasIfDirty", () => {
    beforeEach(() => {
        memory.clear();
    });

    it("画布干净时跳过远端保存，发生云端内容修改时才触发一次同步", async () => {
        let projects: CanvasProject[] = [makeProject()];
        // 已确认基线只在云端快照确认后持久化；这里预置已确认基线。
        memory.set(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify([makeProject()]));
        const applyCanvasOperations = vi.fn(async (id: string) => {
            const current = projects.find((item) => item.id === id)!;
            return {
                project: { ...current, revision: (current.revision ?? 0) + 1 },
                revision: (current.revision ?? 0) + 1,
                leaseVersion: 1,
                applied: true,
            };
        });

        const canvasPort = {
            getProjects: () => projects,
            setProjects: (next: CanvasProject[]) => { projects = next; },
            updateProjects: (updater: (current: CanvasProject[]) => CanvasProject[]) => { projects = updater(projects); },
            setSaveStatus: vi.fn(),
            subscribe: () => () => undefined,
            flushPersistence: vi.fn(async () => undefined),
            withPersistenceLock: async <T,>(fn: () => Promise<T>) => fn(),
        } as unknown as CanvasStatePort;
        const assetPort = {
            getAssets: () => [],
            updateAssets: vi.fn(),
            hydrateRemoteAssets: vi.fn(),
            adoptCanonicalAsset: vi.fn(),
            getTombstones: () => ({}),
            setAccountAssetsReady: vi.fn(),
            subscribe: () => () => undefined,
            flushPersistence: vi.fn(async () => undefined),
        } as unknown as AssetStatePort;
        const mediaAssets = {
            refreshTombstones: vi.fn(async () => ({})),
            flushPersistence: vi.fn(async () => undefined),
            bindNodes: (input: { nodes: CanvasProject["nodes"] }) => ({
                nodes: input.nodes,
                changedNodeIds: [],
                registeredAssetIds: [],
                pendingVerificationIds: [],
                pendingVerificationNodeIds: [],
                pendingMaterializationNodeIds: [],
                blocked: [],
            }),
        } as unknown as CanvasMediaAssetService;
        const remote = {
            getUserDataSnapshot: vi.fn(async () => ({ projects, assetRevisions: {} })),
            getCanvasProject: vi.fn(),
            getCanvasSyncStatus: vi.fn(async () => ({ revision: 3, exists: true, serverTime: "2026-12-20T00:00:00Z", leases: [] })),
            applyCanvasOperations,
            listAssetsPage: vi.fn(),
            upsertAsset: vi.fn(async () => ({ asset: { id: "ok" } })),
            getAssetsByIds: vi.fn(async () => []),
            deleteAssets: vi.fn(async () => undefined),
            deleteCanvasProjects: vi.fn(async () => undefined),
            changeCanvasEditLease: vi.fn(),
            ensureRemoteResourceReferences: vi.fn(async <T,>(value: T) => value),
            restoreRemoteTextNodeContents: vi.fn(async <T,>(value: T) => value),
            createMediaReferencePendingError: (keys: string[]) => new Error(keys.join(",")),
        } as unknown as CanvasRemotePort;

        const sync = createUserDataSync({ canvas: canvasPort, asset: assetPort }, mediaAssets, remote);
        await sync.initializeRemoteUserDataSession("user-1");

        // 刚以 revision=3 初始化完基线，画布干净，应直接跳过
        expect(sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(false);
        expect(await sync.saveRemoteCanvasIfDirty("canvas-1")).toBe(false);
        expect(applyCanvasOperations).not.toHaveBeenCalled();

        // 仅变更本地 viewport，仍不触发远端同步
        projects = [{ ...projects[0], viewport: { x: 200, y: 100, k: 1.5 } }];
        expect(sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(false);
        expect(await sync.saveRemoteCanvasIfDirty("canvas-1")).toBe(false);
        expect(applyCanvasOperations).not.toHaveBeenCalled();

        // 修改云端持久化字段（标题）后，应判定脏并触发一次同步
        projects = [{ ...projects[0], title: "改名后标题" }];
        expect(sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(true);
        expect(await sync.saveRemoteCanvasIfDirty("canvas-1")).toBe(true);
        expect(applyCanvasOperations).toHaveBeenCalledTimes(1);

        // 同步完成后再次调用应恢复干净，不再多余发请求
        expect(sync.hasPendingCanvasProjectChanges("canvas-1")).toBe(false);
        expect(await sync.saveRemoteCanvasIfDirty("canvas-1")).toBe(false);
        expect(applyCanvasOperations).toHaveBeenCalledTimes(1);
    });

    it("installRemoteUserDataAutoSync 返回 dispose 清理 online 与订阅，且 localVersion O(1) 跳过纯 viewport 变化与分键隔离写入", async () => {
        let projects: CanvasProject[] = [
            makeProject({ id: "canvas-a", title: "画布 A", revision: 2 }),
            makeProject({ id: "canvas-b", title: "画布 B", revision: 4 }),
        ];
        const versions: Record<string, number> = { "canvas-a": 1, "canvas-b": 1 };
        const canvasListeners = new Set<(items: CanvasProject[]) => void>();
        const assetListeners = new Set<() => void>();
        const setSaveStatus = vi.fn();
        memory.set(CANVAS_CONFIRMED_BASELINES_KEY, JSON.stringify({ version: 2, ids: ["canvas-a", "canvas-b"] }));
        memory.set(canvasBaselineProjectKey("canvas-a"), JSON.stringify(projects[0]));
        memory.set(canvasBaselineProjectKey("canvas-b"), JSON.stringify(projects[1]));

        const applyCanvasOperations = vi.fn(async (id: string) => {
            const current = projects.find((item) => item.id === id)!;
            return {
                project: { ...current, revision: (current.revision ?? 0) + 1 },
                revision: (current.revision ?? 0) + 1,
                leaseVersion: 1,
                applied: true,
            };
        });
        const canvasPort = {
            getProjects: () => projects,
            setProjects: (next: CanvasProject[]) => {
                projects = next;
            },
            updateProjects: (updater: (current: CanvasProject[]) => CanvasProject[]) => {
                projects = updater(projects);
            },
            setSaveStatus,
            getProjectLocalVersion: (id: string) => versions[id] ?? 0,
            subscribe: (listener: (items: CanvasProject[]) => void) => {
                canvasListeners.add(listener);
                return () => canvasListeners.delete(listener);
            },
            flushPersistence: vi.fn(async () => undefined),
            withPersistenceLock: async <T,>(fn: () => Promise<T>) => fn(),
        } as unknown as CanvasStatePort;
        const assetPort = {
            getAssets: () => [],
            updateAssets: vi.fn(),
            hydrateRemoteAssets: vi.fn(),
            adoptCanonicalAsset: vi.fn(),
            getTombstones: () => ({}),
            setAccountAssetsReady: vi.fn(),
            subscribe: (listener: () => void) => {
                assetListeners.add(listener);
                return () => assetListeners.delete(listener);
            },
            flushPersistence: vi.fn(async () => undefined),
        } as unknown as AssetStatePort;
        const mediaAssets = {
            refreshTombstones: vi.fn(async () => ({})),
            flushPersistence: vi.fn(async () => undefined),
            bindNodes: (input: { nodes: CanvasProject["nodes"] }) => ({
                nodes: input.nodes,
                changedNodeIds: [],
                registeredAssetIds: [],
                pendingVerificationIds: [],
                pendingVerificationNodeIds: [],
                pendingMaterializationNodeIds: [],
                blocked: [],
            }),
        } as unknown as CanvasMediaAssetService;
        const remote = {
            getUserDataSnapshot: vi.fn(async () => ({ projects, assetRevisions: [] })),
            getCanvasProject: vi.fn(),
            getCanvasSyncStatus: vi.fn(async () => ({ revision: 2, exists: true, serverTime: "2026-12-20T00:00:00Z", leases: [] })),
            applyCanvasOperations,
            listAssetsPage: vi.fn(),
            upsertAsset: vi.fn(async () => ({ asset: { id: "ok" } })),
            getAssetsByIds: vi.fn(async () => ({ assets: [] })),
            getAssetsByResourceKeys: vi.fn(async () => ({ assets: [] })),
            deleteAssets: vi.fn(async () => ({ ids: [] })),
            deleteCanvasProjects: vi.fn(async () => ({ deleted: true })),
            changeCanvasEditLease: vi.fn(),
            ensureRemoteResourceReferences: vi.fn(async <T,>(value: T) => value),
            restoreRemoteTextNodeContents: vi.fn(async <T,>(value: T) => value),
            createMediaReferencePendingError: (keys: string[]) => new Error(keys.join(",")),
        } as unknown as CanvasRemotePort;

        const addEventSpy = vi.spyOn(window, "addEventListener");
        const removeEventSpy = vi.spyOn(window, "removeEventListener");

        const sync = createUserDataSync({ canvas: canvasPort, asset: assetPort }, mediaAssets, remote);
        sync.setRemoteUserDataSyncEnabled(true);
        await sync.initializeRemoteUserDataSession("user-1");
        const dispose = sync.installRemoteUserDataAutoSync();
        expect(canvasListeners.size).toBe(1);
        expect(assetListeners.size).toBe(1);

        // 仅变更 viewport（localVersion 不变）时不得标脏 canvas-a
        setSaveStatus.mockClear();
        projects = [{ ...projects[0], viewport: { x: 88, y: 99, k: 1.5 } }, projects[1]];
        canvasListeners.forEach((fn) => fn(projects));
        expect(setSaveStatus).not.toHaveBeenCalled();

        // 修改 canvas-a 标题并推进 localVersion，仅写 canvas-a 分键，不重写 canvas-b 分键
        const writtenKeys: string[] = [];
        const originalSet = memory.set.bind(memory);
        memory.set = (key: string, value: string) => {
            writtenKeys.push(key);
            return originalSet(key, value);
        };
        try {
            versions["canvas-a"] = 2;
            projects = [{ ...projects[0], title: "画布 A 新标题" }, projects[1]];
            canvasListeners.forEach((fn) => fn(projects));
            expect(setSaveStatus).toHaveBeenCalledWith("canvas-a", "pending", undefined);
            expect(setSaveStatus).not.toHaveBeenCalledWith("canvas-b", "pending", undefined);
            await sync.saveRemoteUserDataNow(["canvas-a"]);
        } finally {
            memory.set = originalSet;
        }
        expect(writtenKeys).toContain(canvasBaselineProjectKey("canvas-a"));
        expect(writtenKeys).toContain(canvasJournalProjectKey("canvas-a"));
        expect(writtenKeys).not.toContain(canvasBaselineProjectKey("canvas-b"));
        expect(writtenKeys).not.toContain(canvasJournalProjectKey("canvas-b"));

        // dispose() 清理全部订阅与 online 监听
        dispose();
        expect(canvasListeners.size).toBe(0);
        expect(assetListeners.size).toBe(0);
        expect(removeEventSpy).toHaveBeenCalledWith("online", expect.any(Function));
        addEventSpy.mockRestore();
        removeEventSpy.mockRestore();
    });
});
