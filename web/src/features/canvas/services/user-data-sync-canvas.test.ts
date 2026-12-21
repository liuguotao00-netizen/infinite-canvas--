import { beforeEach, describe, expect, it, vi } from "vitest";

const memory = new Map<string, string>();
const deleteCanvasProjects = vi.fn();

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
vi.mock("@/shared/lib/query-client", () => ({ appQueryClient: { invalidateQueries: vi.fn(async () => undefined) } }));
vi.mock("@/shared/auth/session-snapshot", () => ({ currentAccountId: () => "user-1" }));
vi.mock("@/shared/api/canvas-tasks", () => ({ deleteCanvasProjects: (...args: unknown[]) => deleteCanvasProjects(...args) }));
vi.mock("@/shared/api/user-data", () => ({
    applyRemoteCanvasOperations: vi.fn(),
    deleteRemoteAssets: vi.fn(async () => ({ ids: [] })),
    getRemoteAssetsByIds: vi.fn(),
    getRemoteCanvasProject: vi.fn(),
    listRemoteAssetsPage: vi.fn(),
    upsertRemoteAsset: vi.fn(),
}));
vi.mock("@/shared/media/pending-media-sync", () => ({ ensureRemoteResourceReferences: vi.fn(), restoreRemoteTextNodeContents: vi.fn() }));
vi.mock("@/features/canvas/services/canvas-edit-leases", () => ({ canvasEditLeases: { yield: vi.fn(), reset: vi.fn(), proofs: vi.fn(), versions: vi.fn(() => ({})), session: vi.fn(() => "s") } }));
vi.mock("@/features/canvas/services/sync/hydrate", () => ({ storeUnverifiedCanvasRecovery: vi.fn() }));

import { createUserDataSyncCanvasOps } from "./user-data-sync-canvas";
import type { CanvasProject } from "@/shared/types/canvas";

function project(id: string): CanvasProject {
    return {
        id,
        title: `画布 ${id}`,
        revision: 1,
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
    };
}

function createOps(projects: CanvasProject[]) {
    let list = [...projects];
    const flushPersistence = vi.fn(async () => undefined);
    const ops = createUserDataSyncCanvasOps({
        ports: {
            canvas: {
                getProjects: () => list,
                updateProjects: (updater: (projects: CanvasProject[]) => CanvasProject[]) => {
                    list = updater(list);
                },
                flushPersistence,
            } as never,
            asset: {} as never,
        },
        getActiveRemoteUserId: () => "user-1",
        getSessionEpoch: () => 1,
        isIncrementalSession: () => true,
        pendingCanvasMutations: new Map(),
        acknowledgedProjects: new Map(),
        acknowledgedAssets: new Map(),
        verifiedProjects: new Set(),
        remoteProjectLoadPromises: new Map(),
        setSaveStatus: vi.fn(),
        hasRemoteUserDataSyncSession: () => true,
        withRemoteUserDataSyncExclusive: (operation) => operation(),
        scheduleRemoteUserDataSync: vi.fn(),
        persistPendingCanvasMutationJournal: vi.fn(async () => undefined),
        persistConfirmedCanvasBaselines: vi.fn(async () => undefined),
    });
    return { ops, getProjects: () => list, flushPersistence };
}

describe("画布删除 outbox 本地优先", () => {
    beforeEach(() => {
        memory.clear();
        deleteCanvasProjects.mockReset();
    });

    it("先写 outbox，远端失败保留本地画布与错误，重试成功后清理本地", async () => {
        const { ops, getProjects, flushPersistence } = createOps([project("p1"), project("p2")]);
        deleteCanvasProjects.mockRejectedValueOnce(new Error("offline"));

        await expect(ops.deleteCanvasProjectsWithRemoteSync(["p1"])).rejects.toThrow("offline");
        expect(getProjects().map((item) => item.id)).toEqual(["p1", "p2"]);
        expect(flushPersistence).not.toHaveBeenCalled();
        const pending = ops.listPendingCanvasDeletes();
        expect(pending).toMatchObject([{ projectId: "p1", error: "offline" }]);
        expect(memory.get("mfncanvas:canvas-delete-outbox")).toContain("p1");
        expect(ops.localPendingCanvasProjects().some((item) => item.id === "p1")).toBe(false);

        deleteCanvasProjects.mockResolvedValueOnce({ deleted: true });
        await ops.retryPendingCanvasDeletes();
        expect(deleteCanvasProjects).toHaveBeenLastCalledWith(["p1"]);
        expect(getProjects().map((item) => item.id)).toEqual(["p2"]);
        expect(ops.listPendingCanvasDeletes()).toEqual([]);
        expect(flushPersistence).toHaveBeenCalled();
    });

    it("撤销待同步删除只移除 outbox，不删除本地画布", async () => {
        const { ops, getProjects } = createOps([project("p1")]);
        deleteCanvasProjects.mockRejectedValueOnce(new Error("offline"));
        await expect(ops.deleteCanvasProjectsWithRemoteSync(["p1"])).rejects.toThrow();
        await ops.cancelPendingCanvasDeletes(["p1"]);
        expect(ops.listPendingCanvasDeletes()).toEqual([]);
        expect(getProjects().map((item) => item.id)).toEqual(["p1"]);
    });
});
