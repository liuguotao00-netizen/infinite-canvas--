import { beforeEach, describe, expect, it, vi } from "vitest";

const storageState = vi.hoisted(() => ({ memory: new Map<string, string>(), failSetKeys: new Set<string>() }));
const deleteCanvasProjects = vi.fn();
const getRemoteCanvasProject = vi.fn();
const getCanvasSyncStatus = vi.fn();
const restoreRemoteTextNodeContents = vi.fn(async (value: unknown) => value);

vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: () => ({
        getItem: async (key: string) => storageState.memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            for (const fragment of storageState.failSetKeys) {
                if (key.includes(fragment)) throw new Error("磁盘写满");
            }
            storageState.memory.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            storageState.memory.delete(key);
        },
    }),
}));
vi.mock("@/shared/lib/query-client", () => ({ appQueryClient: { invalidateQueries: vi.fn(async () => undefined) } }));
vi.mock("@/shared/auth/session-snapshot", () => ({ currentAccountId: () => "user-1" }));
vi.mock("@/features/canvas/services/canvas-edit-leases", () => ({ canvasEditLeases: { yield: vi.fn(), releaseAll: vi.fn(), reset: vi.fn(), proofs: vi.fn(), versions: vi.fn(() => ({})), session: vi.fn(() => "s"), invalidate: vi.fn(), acknowledged: vi.fn() } }));

import { createCanvasMediaAssetService } from "./canvas-media-assets";
import type { CanvasRemotePort } from "./ports/canvas-remote";
import { createUserDataSyncCanvasOps } from "./user-data-sync-canvas";
import { CONFIRMED_REMOTE_DELETIONS_KEY } from "./sync/remote-delete";
import type { Asset, NewAsset } from "@/shared/types/asset";
import type { CanvasNodeData, CanvasProject } from "@/shared/types/canvas";

const memory = storageState.memory;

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

function createOps(
    projects: CanvasProject[],
    options?: {
        pendingCanvasMutations?: Map<string, never>;
        acknowledgedProjects?: Map<string, CanvasProject>;
        verifiedProjects?: Set<string>;
        session?: { epoch: number; token?: string };
        assets?: Asset[];
        realMedia?: boolean;
        listAssetsPage?: CanvasRemotePort["listAssetsPage"];
        getAssetsByIds?: CanvasRemotePort["getAssetsByIds"];
        getAssetsByResourceKeys?: CanvasRemotePort["getAssetsByResourceKeys"];
        deleteAssets?: CanvasRemotePort["deleteAssets"];
    },
) {
    let list = [...projects];
    let assets = [...(options?.assets || [])];
    const tombstones: Record<string, number> = {};
    const flushPersistence = vi.fn(async () => undefined);
    const assetFlushPersistence = vi.fn(async () => undefined);
    const deleteAssetsRemote = options?.deleteAssets ?? vi.fn(async () => ({ ids: [] }));
    const removeAssetsMock = vi.fn(async (ids: string[]) => {
        const removed = new Set(ids);
        assets = assets.filter((item) => !removed.has(item.id));
        for (const id of removed) tombstones[id] = (tombstones[id] ?? 0) + 1;
    });
    const hydrateRemoteAssetsMock = vi.fn((items: Asset[], opts?: { refresh?: boolean }) => {
        const current = new Map(assets.map((item) => [item.id, item]));
        for (const item of items) {
            if (opts?.refresh || !current.has(item.id)) current.set(item.id, item);
            delete tombstones[item.id];
        }
        assets = [...current.values()];
    });
    let assetSeq = 0;
    const assetPort = {
        getAssets: () => assets,
        updateAssets: (updater: (items: Asset[]) => Asset[]) => {
            assets = updater(assets);
        },
        addAsset: (input: NewAsset) => {
            const id = `asset-new-${++assetSeq}`;
            assets = [{ ...input, id, createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" } as unknown as Asset, ...assets];
            return id;
        },
        updateAsset: (id: string, patch: Partial<Asset>) => {
            assets = assets.map((item) => (item.id === id ? ({ ...item, ...patch } as Asset) : item));
        },
        removeAssets: removeAssetsMock,
        hydrateRemoteAssets: hydrateRemoteAssetsMock,
        adoptCanonicalAsset: vi.fn(),
        getTombstones: () => ({ ...tombstones }),
        readTombstones: async () => ({ ...tombstones }),
        flushPersistence: assetFlushPersistence,
    };
    const pendingCanvasMutations = options?.pendingCanvasMutations ?? new Map();
    const acknowledgedProjects = options?.acknowledgedProjects ?? new Map();
    const confirmedRemoteDeletions = new Map();
    const verifiedProjects = options?.verifiedProjects ?? new Set<string>();
    const deferredCanvasRefreshes = new Map<string, number>();
    const scheduleRemoteUserDataSync = vi.fn();
    const bindNodes = vi.fn((input: { nodes: CanvasNodeData[] }) => ({
        nodes: input.nodes,
        changedNodeIds: [],
        registeredAssetIds: [],
        pendingVerificationIds: [],
        pendingVerificationNodeIds: [],
        pendingMaterializationNodeIds: [],
        blocked: [],
    }));
    const mediaAssets = options?.realMedia
        ? createCanvasMediaAssetService({ assets: assetPort, scope: () => "user-1" })
        : ({ refreshTombstones: vi.fn(async () => ({})), bindNodes } as never);
    const persistPendingCanvasMutationJournal = vi.fn(async () => undefined);
    const persistConfirmedCanvasBaselines = vi.fn(async () => undefined);
    const setSaveStatus = vi.fn();
    const ops = createUserDataSyncCanvasOps({
        remote: {
            getUserDataSnapshot: vi.fn(),
            getCanvasProject: getRemoteCanvasProject,
            getCanvasSyncStatus,
            applyCanvasOperations: vi.fn(),
            listAssetsPage: options?.listAssetsPage ?? vi.fn(),
            upsertAsset: vi.fn(),
            getAssetsByIds: options?.getAssetsByIds ?? vi.fn(),
            ...(options?.getAssetsByResourceKeys ? { getAssetsByResourceKeys: options.getAssetsByResourceKeys } : {}),
            deleteAssets: deleteAssetsRemote,
            deleteCanvasProjects,
            changeCanvasEditLease: vi.fn(),
            ensureRemoteResourceReferences: vi.fn(),
            restoreRemoteTextNodeContents: async <T,>(value: T) => restoreRemoteTextNodeContents(value) as Promise<T>,
            createMediaReferencePendingError: (keys: string[]) => {
                const error = new Error("素材尚未完成上传，相关画布请求已阻断等待重试");
                error.name = "CanvasMediaReferencePendingError";
                return Object.assign(error, { keys });
            },
        },
        mediaAssets,
        deferredCanvasRefreshes,
        ports: {
            canvas: {
                getProjects: () => list,
                updateProjects: (updater: (projects: CanvasProject[]) => CanvasProject[]) => {
                    list = updater(list);
                },
                flushPersistence,
            } as never,
            asset: assetPort as never,
        },
        getActiveRemoteUserId: () => "user-1",
        getSessionEpoch: () => options?.session?.epoch ?? 1,
        isIncrementalSession: () => true,
        pendingCanvasMutations,
        acknowledgedProjects,
        acknowledgedAssets: new Map(),
        confirmedRemoteDeletions,
        verifiedProjects,
        remoteProjectLoadPromises: new Map(),
        setSaveStatus,
        hasRemoteUserDataSyncSession: () => true,
        withRemoteUserDataSyncExclusive: (operation) => operation(),
        scheduleRemoteUserDataSync,
        persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines,
    });
    return {
        ops,
        getProjects: () => list,
        getAssets: () => assets,
        getTombstones: () => ({ ...tombstones }),
        deleteAssetsRemote,
        removeAssetsMock,
        hydrateRemoteAssetsMock,
        flushPersistence,
        assetFlushPersistence,
        pendingCanvasMutations,
        acknowledgedProjects,
        confirmedRemoteDeletions,
        verifiedProjects,
        deferredCanvasRefreshes,
        scheduleRemoteUserDataSync,
        bindNodes,
        persistPendingCanvasMutationJournal,
        persistConfirmedCanvasBaselines,
        setSaveStatus,
    };
}

describe("画布删除 outbox 本地优先", () => {
    beforeEach(() => {
        memory.clear();
        storageState.failSetKeys.clear();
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

describe("画布远端刷新与本地编辑合并", () => {
    beforeEach(() => {
        memory.clear();
        storageState.failSetKeys.clear();
        deleteCanvasProjects.mockReset();
        getRemoteCanvasProject.mockReset();
        getCanvasSyncStatus.mockReset();
        restoreRemoteTextNodeContents.mockReset();
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
    });

    it("存在 pending journal 时先核对原请求，只合并延迟刷新意图，不提前拉取叠加远端快照", async () => {
        const local = project("p1");
        local.title = "本地新标题";
        const acknowledged = project("p1");
        acknowledged.revision = 4;
        const remote = project("p1");
        remote.revision = 5;
        remote.nodes = [
            { id: "agent-node", type: "image", title: "Agent 新增节点", position: { x: 0, y: 0 }, width: 420, height: 236, metadata: { status: "loading" } } as CanvasNodeData,
        ];
        const pendingCanvasMutations = new Map<string, never>([["p1", {
            projectId: "p1",
            request: { mutationId: "pending-1", baseRevision: 4, operations: [] },
            prepared: local,
            localPrepared: local,
            createdAt: "2026-12-21T00:00:00Z",
        } as never]]);
        const acknowledgedProjects = new Map([["p1", acknowledged]]);
        const verifiedProjects = new Set(["p1"]);
        getRemoteCanvasProject.mockResolvedValueOnce({ project: remote, notModified: false });
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
        const { ops, getProjects, scheduleRemoteUserDataSync, deferredCanvasRefreshes } = createOps([local], {
            pendingCanvasMutations,
            acknowledgedProjects,
            verifiedProjects,
        });

        const loaded = await ops.loadCanvasProjectForEditing("p1", { targetRevision: 5 });

        expect(getRemoteCanvasProject).not.toHaveBeenCalled();
        expect(loaded?.revision).toBe(1);
        expect(loaded?.title).toBe("本地新标题");
        expect(getProjects()[0]?.title).toBe("本地新标题");
        expect(acknowledgedProjects.get("p1")?.revision).toBe(4);
        expect(scheduleRemoteUserDataSync).toHaveBeenCalled();
        expect(deferredCanvasRefreshes.get("p1")).toBe(5);
    });

    it("连续 Agent 增量按 baseRevision 应用并经 merge 重放本地编辑，缺口时受控回读", async () => {
        const base = project("p1");
        base.revision = 4;
        base.nodes = [
            { id: "n1", type: "text", title: "旧标题", position: { x: 0, y: 0 }, width: 120, height: 60, metadata: { content: "正文" } } as CanvasNodeData,
            { id: "n2", type: "text", title: "本地节点", position: { x: 10, y: 0 }, width: 120, height: 60, metadata: { content: "本地" } } as CanvasNodeData,
        ];
        const latest = structuredClone(base);
        latest.nodes[1] = { ...latest.nodes[1]!, title: "本地标题" } as CanvasNodeData;
        const acknowledgedProjects = new Map([["p1", base]]);
        const verifiedProjects = new Set(["p1"]);
        const { ops, getProjects, flushPersistence } = createOps([latest], { acknowledgedProjects, verifiedProjects });

        const result = await ops.applyRemoteAgentCanvasChange("p1", {
            canvasId: "p1",
            projectId: "p1",
            mutationId: "agent-m1",
            baseRevision: 4,
            revision: 5,
            source: "agent",
            operations: [{ type: "patch_node", id: "n1", patch: { title: "Agent 标题" } }],
        });

        expect(result).toBe("applied");
        expect(getProjects()[0]?.revision).toBe(5);
        expect(getProjects()[0]?.nodes.find((node) => node.id === "n1")?.title).toBe("Agent 标题");
        expect(getProjects()[0]?.nodes.find((node) => node.id === "n2")?.title).toBe("本地标题");
        expect(acknowledgedProjects.get("p1")?.revision).toBe(5);
        expect(flushPersistence).toHaveBeenCalled();

        // 非连续基线不得直接套用增量，必须走受控回读。
        getRemoteCanvasProject.mockResolvedValueOnce({ project: { ...project("p1"), revision: 6 }, notModified: false });
        const reloaded = await ops.applyRemoteAgentCanvasChange("p1", {
            canvasId: "p1", projectId: "p1", baseRevision: 4, revision: 6, operations: [{ type: "patch_node", id: "n1", patch: { title: "不应应用" } }],
        });
        expect(reloaded).toBe("reloaded");
    });

    it("远端回读集中规范化新增媒体元数据并写回本地画布", async () => {
        const local = project("p1");
        const remote = project("p1");
        remote.revision = 2;
        remote.nodes = [
            {
                id: "n-meta",
                type: "image",
                title: "媒体",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: {
                    previewContent: "  preview.png  ",
                    waveformVersion: 2,
                    imageSizeSource: "legacy" as never,
                    subtitleEntries: [{ index: 1, startMs: 0, endMs: 1000, text: " 字幕 " }, { index: 2, startMs: 2000, endMs: 1000, text: "bad" }],
                    videoEnhance: { sourceNodeId: "s1", model: "m", resolution: "1080p", extra: "drop" } as never,
                    generationFailure: { code: "content_filtered", retryable: false, promptFingerprint: "6:abc" },
                },
            } as CanvasNodeData,
        ];
        getRemoteCanvasProject.mockResolvedValueOnce({ project: remote, notModified: false });
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
        const acknowledgedProjects = new Map([["p1", structuredClone(local)]]);
        const { ops, getProjects } = createOps([local], { acknowledgedProjects, verifiedProjects: new Set(["p1"]) });

        const loaded = await ops.loadCanvasProjectForEditing("p1", { targetRevision: 2 });

        expect(loaded?.nodes[0]?.metadata).toEqual({
            previewContent: "preview.png",
            waveformVersion: 2,
            subtitleEntries: [{ index: 1, startMs: 0, endMs: 1000, text: "字幕" }],
            videoEnhance: { sourceNodeId: "s1", model: "m", resolution: "1080p" },
            generationFailure: { code: "content_filtered", retryable: false, promptFingerprint: "6:abc" },
        });
        expect(getProjects()[0]?.nodes[0]?.metadata?.previewContent).toBe("preview.png");
    });

    it("恢复/拉取预检按显式 ID 与资源键加载既有素材并绑定，不重复登记", async () => {
        const remote = project("p1");
        remote.revision = 2;
        remote.nodes = [
            {
                id: "n-key",
                type: "image",
                title: "仅资源键",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" },
            } as CanvasNodeData,
            {
                id: "n-explicit",
                type: "image",
                title: "显式素材",
                position: { x: 100, y: 0 },
                width: 100,
                height: 100,
                metadata: { content: "/api/resources/r2/file", storageKey: "resource:r2", assetId: "existing-r2", status: "success" },
            } as CanvasNodeData,
        ];
        const remoteAsset = (id: string, resourceKey: string): Asset =>
            ({
                id,
                kind: "image",
                title: "既有素材",
                coverUrl: "",
                tags: [],
                category: "material",
                status: "confirmed",
                source: "Canvas",
                createdAt: "2026-12-20T00:00:00Z",
                updatedAt: "2026-12-20T00:00:00Z",
                metadata: { resourceKey },
                data: { dataUrl: "", storageKey: resourceKey, width: 100, height: 100, bytes: 1, mimeType: "image/png" },
            }) as unknown as Asset;
        const existingR1 = remoteAsset("asset-r1", "resource:r1");
        const existingR2 = remoteAsset("existing-r2", "resource:r2");
        const listAssetsPage = vi.fn(async () => ({ assets: [existingR1], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: 1, pageSize: 20, total: 1, hasMore: false }));
        const getAssetsByIds = vi.fn(async (ids: string[]) => ({ assets: ids.includes("existing-r2") ? [existingR2] : [] }));
        getRemoteCanvasProject.mockResolvedValueOnce({ project: remote, notModified: false });
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
        const { ops, getProjects, getAssets } = createOps([], {
            acknowledgedProjects: new Map([["p1", { ...project("p1"), revision: 1 }]]),
            verifiedProjects: new Set(["p1"]),
            realMedia: true,
            listAssetsPage,
            getAssetsByIds,
        });

        const loaded = await ops.loadCanvasProjectForEditing("p1", { targetRevision: 2 });

        expect(getAssetsByIds).toHaveBeenCalledWith(["existing-r2"]);
        expect(listAssetsPage).toHaveBeenCalledWith(expect.objectContaining({ query: "resource:r1" }));
        expect(loaded?.nodes.find((node) => node.id === "n-key")?.metadata?.assetId).toBe("asset-r1");
        expect(loaded?.nodes.find((node) => node.id === "n-explicit")?.metadata?.assetId).toBe("existing-r2");
        expect(getProjects()[0]?.nodes.find((node) => node.id === "n-key")?.metadata?.assetId).toBe("asset-r1");
        expect(getAssets().map((item) => item.id).sort()).toEqual(["asset-r1", "existing-r2"]);
    });

    it("资源键预检持续翻页并精确命中第 2 页既有素材，不误判重复登记", async () => {
        const session = { epoch: 1 };
        const remote = project("p1");
        remote.revision = 2;
        remote.nodes = [
            {
                id: "n-key-page2",
                type: "image",
                title: "后页精确命中",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" },
            } as CanvasNodeData,
        ];
        const remoteAsset = (id: string, resourceKey: string): Asset =>
            ({
                id,
                kind: "image",
                title: "既有素材",
                coverUrl: "",
                tags: [],
                category: "material",
                status: "confirmed",
                source: "Canvas",
                createdAt: "2026-12-20T00:00:00Z",
                updatedAt: "2026-12-20T00:00:00Z",
                metadata: { resourceKey },
                data: { dataUrl: "", storageKey: resourceKey, width: 100, height: 100, bytes: 1, mimeType: "image/png" },
            }) as unknown as Asset;
        const pageOneNoise = Array.from({ length: 20 }, (_, index) => remoteAsset(`asset-noise-${index}`, `resource:r1-noise-${index}`));
        const pageTwoTarget = remoteAsset("asset-r1-page2", "resource:r1");
        const listAssetsPage = vi.fn(async (options: { page: number; pageSize: number; query?: string }) => {
            if (options.page === 1) {
                return { assets: pageOneNoise, kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: 1, pageSize: options.pageSize, total: 21, hasMore: true };
            }
            if (options.page === 2) {
                return { assets: [pageTwoTarget], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: 2, pageSize: options.pageSize, total: 21, hasMore: false };
            }
            return { assets: [], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: options.page, pageSize: options.pageSize, total: 21, hasMore: false };
        });
        getRemoteCanvasProject.mockResolvedValueOnce({ project: remote, notModified: false });
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
        const { ops, getProjects, getAssets } = createOps([], {
            acknowledgedProjects: new Map([["p1", { ...project("p1"), revision: 1 }]]),
            verifiedProjects: new Set(["p1"]),
            realMedia: true,
            listAssetsPage,
            session,
        });

        const loaded = await ops.loadCanvasProjectForEditing("p1", { targetRevision: 2 });

        expect(listAssetsPage).toHaveBeenCalledWith(expect.objectContaining({ page: 1, query: "resource:r1" }));
        expect(listAssetsPage).toHaveBeenCalledWith(expect.objectContaining({ page: 2, query: "resource:r1" }));
        expect(loaded?.nodes.find((node) => node.id === "n-key-page2")?.metadata?.assetId).toBe("asset-r1-page2");
        expect(getProjects()[0]?.nodes.find((node) => node.id === "n-key-page2")?.metadata?.assetId).toBe("asset-r1-page2");
        expect(getAssets().map((item) => item.id)).toEqual(["asset-r1-page2"]);
    });

    it("资源键预检在签名 URL 模糊查询无结果时回退稳定路径继续精确匹配", async () => {
        const remote = project("p1");
        remote.revision = 2;
        remote.nodes = [
            {
                id: "n-signed",
                type: "image",
                title: "签名刷新",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: {
                    content: "https://cdn.example.com/media/signed.png?X-Amz-Signature=new&X-Amz-Expires=60&keep=1",
                    status: "success",
                },
            } as CanvasNodeData,
        ];
        const signedAsset = {
            id: "asset-signed",
            kind: "image",
            title: "旧签名素材",
            coverUrl: "",
            tags: [],
            category: "material",
            status: "confirmed",
            source: "Canvas",
            createdAt: "2026-12-20T00:00:00Z",
            updatedAt: "2026-12-20T00:00:00Z",
            metadata: { resourceKey: "https://cdn.example.com/media/signed.png?keep=1" },
            data: {
                dataUrl: "https://cdn.example.com/media/signed.png?X-Amz-Signature=old&X-Amz-Expires=30&keep=1",
                storageKey: "",
                width: 100,
                height: 100,
                bytes: 1,
                mimeType: "image/png",
            },
        } as unknown as Asset;
        const listAssetsPage = vi.fn(async (options: { page: number; pageSize: number; query?: string }) => ({
            assets: options.query === "/media/signed.png" ? [signedAsset] : [],
            kindCounts: {},
            categoryCounts: {},
            folderCounts: {},
            page: options.page,
            pageSize: options.pageSize,
            total: options.query === "/media/signed.png" ? 1 : 0,
            hasMore: false,
        }));
        getRemoteCanvasProject.mockResolvedValueOnce({ project: remote, notModified: false });
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
        const { ops, getAssets } = createOps([], {
            acknowledgedProjects: new Map([["p1", { ...project("p1"), revision: 1 }]]),
            verifiedProjects: new Set(["p1"]),
            realMedia: true,
            listAssetsPage,
        });

        const loaded = await ops.loadCanvasProjectForEditing("p1", { targetRevision: 2 });

        expect(listAssetsPage).toHaveBeenCalledWith(expect.objectContaining({ query: "/media/signed.png" }));
        expect(loaded?.nodes.find((node) => node.id === "n-signed")?.metadata?.assetId).toBe("asset-signed");
        expect(getAssets().map((item) => item.id)).toEqual(["asset-signed"]);
    });

    it("资源键预检期间切号不写入新账号素材或画布", async () => {
        const session = { epoch: 1 };
        const remote = project("p1");
        remote.revision = 2;
        remote.nodes = [
            {
                id: "n-key",
                type: "image",
                title: "仅资源键",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" },
            } as CanvasNodeData,
        ];
        const staleAsset = {
            id: "stale-r1",
            kind: "image",
            title: "旧账号素材",
            coverUrl: "",
            tags: [],
            category: "material",
            status: "confirmed",
            source: "Canvas",
            createdAt: "2026-12-20T00:00:00Z",
            updatedAt: "2026-12-20T00:00:00Z",
            metadata: { resourceKey: "resource:r1" },
            data: { dataUrl: "", storageKey: "resource:r1", width: 100, height: 100, bytes: 1, mimeType: "image/png" },
        } as unknown as Asset;
        const listAssetsPage = vi.fn(async () => {
            session.epoch = 2;
            return { assets: [staleAsset], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: 1, pageSize: 20, total: 1, hasMore: false };
        });
        getRemoteCanvasProject.mockResolvedValueOnce({ project: remote, notModified: false });
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
        const { ops, getProjects, getAssets } = createOps([], {
            acknowledgedProjects: new Map([["p1", { ...project("p1"), revision: 1 }]]),
            verifiedProjects: new Set(["p1"]),
            realMedia: true,
            listAssetsPage,
            session,
        });

        const loaded = await ops.loadCanvasProjectForEditing("p1", { targetRevision: 2 });

        expect(loaded).toBeUndefined();
        expect(getAssets()).toEqual([]);
        expect(getProjects()).toEqual([]);
    });
});

describe("画布 GET 404 远删核实与恢复保护", () => {
    beforeEach(() => {
        memory.clear();
        storageState.failSetKeys.clear();
        deleteCanvasProjects.mockReset();
        getRemoteCanvasProject.mockReset();
        getCanvasSyncStatus.mockReset();
        restoreRemoteTextNodeContents.mockReset();
        restoreRemoteTextNodeContents.mockImplementation(async (value: unknown) => value);
    });

    function pendingEntry(local: CanvasProject, baseline?: CanvasProject) {
        return {
            projectId: local.id,
            request: { mutationId: "m-1", baseRevision: baseline?.revision, operations: [] },
            baseline,
            prepared: local,
            localPrepared: local,
            createdAt: "2026-12-21T00:00:00Z",
        } as never;
    }

    it("404 经 sync-status 确认远删：先存最新本地恢复副本与清理意图，再清理本地、journal 与基线", async () => {
        const acknowledged = { ...project("p1"), title: "云端旧标题" };
        const local = { ...project("p1"), title: "本地最新标题", revision: 3, nodes: [{ id: "n1", type: "text", title: "本地节点", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "最新" } } as CanvasNodeData] };
        const pendingCanvasMutations = new Map<string, never>();
        const acknowledgedProjects = new Map([["p1", acknowledged]]);
        const verifiedProjects = new Set(["p1"]);
        getRemoteCanvasProject.mockImplementationOnce(async () => {
            pendingCanvasMutations.set("p1", pendingEntry(local, acknowledged));
            throw Object.assign(new Error("画布不存在"), { status: 404, reason: "not_found" });
        });
        getCanvasSyncStatus.mockResolvedValueOnce({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        const { ops, getProjects, flushPersistence, persistPendingCanvasMutationJournal, persistConfirmedCanvasBaselines, setSaveStatus, confirmedRemoteDeletions, scheduled } =
            (() => {
                const created = createOps([local], { pendingCanvasMutations, acknowledgedProjects, verifiedProjects });
                return { ...created, scheduled: created.scheduleRemoteUserDataSync };
            })();

        const loaded = await ops.loadCanvasProjectForEditing("p1");
        expect(loaded).toBeUndefined();
        expect(getCanvasSyncStatus).toHaveBeenCalledWith("p1");
        const recovery = JSON.parse(memory.get("mfncanvas:canvas-unverified-recovery:p1") || "[]") as Array<{ project: CanvasProject; reason?: string }>;
        expect(recovery).toHaveLength(1);
        expect(recovery[0]?.project.title).toBe("本地最新标题");
        expect(recovery[0]?.project.nodes).toHaveLength(1);
        expect(recovery[0]?.reason).toBe("remote_deleted");
        const markers = JSON.parse(memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]") as Array<{ projectId: string }>;
        expect(markers.map((item) => item.projectId)).toEqual(["p1"]);
        expect(confirmedRemoteDeletions.has("p1")).toBe(true);
        expect(pendingCanvasMutations.size).toBe(0);
        expect(acknowledgedProjects.has("p1")).toBe(false);
        expect(verifiedProjects.has("p1")).toBe(false);
        expect(getProjects()).toEqual([]);
        expect(persistPendingCanvasMutationJournal).toHaveBeenCalled();
        expect(persistConfirmedCanvasBaselines).toHaveBeenCalled();
        expect(flushPersistence).toHaveBeenCalled();
        expect(setSaveStatus.mock.calls.some((call) => call[1] === "conflict")).toBe(false);
        expect(scheduled).not.toHaveBeenCalled();
    });

    it.each([
        [{ revision: 2, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] }, "云端画布暂时无法读取"],
        [new Error("网络异常"), "无法确认云端画布删除状态"],
    ])("404 但状态为 %s 时保留原稿与 journal 待核对", async (status, expectedDetail) => {
        const acknowledged = { ...project("p1"), revision: 2 };
        const local = { ...acknowledged, title: "本地最新" };
        const pendingCanvasMutations = new Map<string, never>();
        const acknowledgedProjects = new Map([["p1", acknowledged]]);
        const verifiedProjects = new Set(["p1"]);
        getRemoteCanvasProject.mockImplementationOnce(async () => {
            pendingCanvasMutations.set("p1", pendingEntry(local, acknowledged));
            throw Object.assign(new Error("画布不存在"), { status: 404, reason: "not_found" });
        });
        if (status instanceof Error) getCanvasSyncStatus.mockRejectedValueOnce(status);
        else getCanvasSyncStatus.mockResolvedValueOnce(status);
        const { ops, getProjects, flushPersistence, persistPendingCanvasMutationJournal, setSaveStatus, confirmedRemoteDeletions } = createOps([local], {
            pendingCanvasMutations,
            acknowledgedProjects,
            verifiedProjects,
        });

        const loaded = await ops.loadCanvasProjectForEditing("p1");
        expect(loaded?.title).toBe("本地最新");
        expect(getProjects()[0]?.title).toBe("本地最新");
        expect(pendingCanvasMutations.has("p1")).toBe(true);
        expect(acknowledgedProjects.has("p1")).toBe(true);
        expect(confirmedRemoteDeletions.size).toBe(0);
        expect(memory.get("mfncanvas:canvas-unverified-recovery:p1")).toBeUndefined();
        expect(memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(persistPendingCanvasMutationJournal).not.toHaveBeenCalled();
        expect(flushPersistence).not.toHaveBeenCalled();
        expect(setSaveStatus).toHaveBeenCalledWith("p1", "conflict", expect.stringContaining(expectedDetail));
    });

    it("仅有数字 revision 没有确认基线时单次 404 不清理也不自动重建", async () => {
        const local = { ...project("p1"), revision: 5, title: "本地稿" };
        const pendingCanvasMutations = new Map<string, never>();
        getRemoteCanvasProject.mockImplementationOnce(async () => {
            pendingCanvasMutations.set("p1", pendingEntry(local));
            throw Object.assign(new Error("画布不存在"), { status: 404, reason: "not_found" });
        });
        const { ops, getProjects, flushPersistence, scheduleRemoteUserDataSync, setSaveStatus } = createOps([local], { pendingCanvasMutations });

        const loaded = await ops.loadCanvasProjectForEditing("p1");
        expect(loaded?.title).toBe("本地稿");
        expect(getProjects()[0]?.title).toBe("本地稿");
        expect(pendingCanvasMutations.has("p1")).toBe(true);
        expect(getCanvasSyncStatus).not.toHaveBeenCalled();
        expect(flushPersistence).not.toHaveBeenCalled();
        expect(scheduleRemoteUserDataSync).not.toHaveBeenCalled();
        expect(memory.get("mfncanvas:canvas-unverified-recovery:p1")).toBeUndefined();
        expect(setSaveStatus).toHaveBeenCalledWith("p1", "conflict", expect.stringContaining("未确认云端基线"));
    });

    it("离线新建（revision 0 且无基线）遇 404 保留本地并排队创建", async () => {
        const local = project("p1");
        local.revision = 0;
        getRemoteCanvasProject.mockRejectedValueOnce(Object.assign(new Error("画布不存在"), { status: 404, reason: "not_found" }));
        const { ops, getProjects, scheduleRemoteUserDataSync, persistPendingCanvasMutationJournal, setSaveStatus } = createOps([local]);

        const loaded = await ops.loadCanvasProjectForEditing("p1");
        expect(loaded?.id).toBe("p1");
        expect(getProjects()[0]?.id).toBe("p1");
        expect(getCanvasSyncStatus).not.toHaveBeenCalled();
        expect(scheduleRemoteUserDataSync).toHaveBeenCalled();
        expect(persistPendingCanvasMutationJournal).not.toHaveBeenCalled();
        expect(setSaveStatus.mock.calls.some((call) => call[1] === "conflict")).toBe(false);
    });

    it("确认远删但恢复副本写失败禁止继续清理，原稿、journal 与基线全部保留", async () => {
        const acknowledged = { ...project("p1"), revision: 2 };
        const local = { ...acknowledged, title: "本地最新" };
        const pendingCanvasMutations = new Map<string, never>();
        const acknowledgedProjects = new Map([["p1", acknowledged]]);
        const verifiedProjects = new Set(["p1"]);
        getRemoteCanvasProject.mockImplementationOnce(async () => {
            pendingCanvasMutations.set("p1", pendingEntry(local, acknowledged));
            throw Object.assign(new Error("画布不存在"), { status: 404, reason: "not_found" });
        });
        getCanvasSyncStatus.mockResolvedValueOnce({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
        storageState.failSetKeys.add("canvas-unverified-recovery:p1");
        const { ops, getProjects, flushPersistence, persistPendingCanvasMutationJournal, setSaveStatus, confirmedRemoteDeletions } = createOps([local], {
            pendingCanvasMutations,
            acknowledgedProjects,
            verifiedProjects,
        });

        await expect(ops.loadCanvasProjectForEditing("p1")).rejects.toThrow("磁盘写满");
        expect(getProjects().map((item) => item.id)).toEqual(["p1"]);
        expect(getProjects()[0]?.title).toBe("本地最新");
        expect(pendingCanvasMutations.has("p1")).toBe(true);
        expect(acknowledgedProjects.has("p1")).toBe(true);
        expect(verifiedProjects.has("p1")).toBe(true);
        expect(confirmedRemoteDeletions.size).toBe(0);
        expect(memory.get("mfncanvas:canvas-unverified-recovery:p1")).toBeUndefined();
        expect(memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(persistPendingCanvasMutationJournal).not.toHaveBeenCalled();
        expect(flushPersistence).not.toHaveBeenCalled();
        expect(setSaveStatus).toHaveBeenCalledWith("p1", "error", expect.stringContaining("本地恢复副本"));
    });

    it("核实期间切号不清理也不写入新账号", async () => {
        const acknowledged = { ...project("p1"), revision: 2 };
        const local = { ...acknowledged, title: "旧账号本地稿" };
        const pendingCanvasMutations = new Map<string, never>();
        const acknowledgedProjects = new Map([["p1", acknowledged]]);
        const session = { epoch: 1 };
        getRemoteCanvasProject.mockImplementationOnce(async () => {
            pendingCanvasMutations.set("p1", pendingEntry(local, acknowledged));
            throw Object.assign(new Error("画布不存在"), { status: 404, reason: "not_found" });
        });
        getCanvasSyncStatus.mockImplementationOnce(async () => {
            session.epoch = 2;
            return { revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] };
        });
        const { ops, getProjects, flushPersistence, confirmAndPersist } = (() => {
            const created = createOps([local], { pendingCanvasMutations, acknowledgedProjects, session });
            return { ...created, confirmAndPersist: created.persistPendingCanvasMutationJournal };
        })();

        await ops.loadCanvasProjectForEditing("p1");
        expect(getProjects()[0]?.title).toBe("旧账号本地稿");
        expect(pendingCanvasMutations.has("p1")).toBe(true);
        expect(acknowledgedProjects.has("p1")).toBe(true);
        expect(confirmAndPersist).not.toHaveBeenCalled();
        expect(flushPersistence).not.toHaveBeenCalled();
        expect(memory.get("mfncanvas:canvas-unverified-recovery:p1")).toBeUndefined();
        expect(memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
    });

    it("loadAssetsByResourceKeysUnlocked 优先调用批量接口按 200 分片查询，不再触发串行分页风暴", async () => {
        const keys = Array.from({ length: 205 }, (_, i) => `resource:res-${i}`);
        const makeAsset = (idx: number): Asset =>
            ({
                id: `asset-${idx}`,
                kind: "image",
                title: `素材 ${idx}`,
                coverUrl: "",
                tags: [],
                category: "material",
                status: "confirmed",
                source: "Canvas",
                createdAt: "2026-12-20T00:00:00Z",
                updatedAt: "2026-12-20T00:00:00Z",
                metadata: { resourceKey: `resource:res-${idx}` },
                data: { dataUrl: "", storageKey: `resource:res-${idx}`, width: 100, height: 100, bytes: 1, mimeType: "image/png" },
            }) as unknown as Asset;
        const listAssetsPage = vi.fn();
        const getAssetsByResourceKeys = vi.fn(async (chunk: string[]) => ({
            assets: chunk
                .map((key) => Number(key.replace("resource:res-", "")))
                .filter((idx) => idx === 0 || idx === 204)
                .map(makeAsset),
        }));
        const { ops, getAssets } = createOps([], { listAssetsPage, getAssetsByResourceKeys });

        const failed = await ops.loadAssetsByResourceKeysUnlocked(keys);

        expect(failed.size).toBe(0);
        expect(listAssetsPage).not.toHaveBeenCalled();
        expect(getAssetsByResourceKeys).toHaveBeenCalledTimes(2);
        expect(getAssetsByResourceKeys.mock.calls[0]?.[0]).toHaveLength(200);
        expect(getAssetsByResourceKeys.mock.calls[1]?.[0]).toHaveLength(5);
        expect(getAssets().map((item) => item.id).sort()).toEqual(["asset-0", "asset-204"]);
    });

    it("仅提供旧分页能力时受最大页护栏约束，不会无限串行翻页", async () => {
        const listAssetsPage = vi.fn(async (opts: { page: number; pageSize: number }) => ({
            assets: [
                {
                    id: `noise-${opts.page}`,
                    kind: "image",
                    title: "噪声",
                    coverUrl: "",
                    tags: [],
                    category: "material",
                    status: "confirmed",
                    source: "Canvas",
                    createdAt: "2026-12-20T00:00:00Z",
                    updatedAt: "2026-12-20T00:00:00Z",
                    metadata: { resourceKey: `resource:other-${opts.page}` },
                    data: { dataUrl: "", storageKey: `resource:other-${opts.page}`, width: 10, height: 10, bytes: 1, mimeType: "image/png" },
                } as unknown as Asset,
            ],
            kindCounts: {},
            categoryCounts: {},
            folderCounts: {},
            page: opts.page,
            pageSize: opts.pageSize,
            total: 9999,
            hasMore: true,
        }));
        const { ops } = createOps([], { listAssetsPage });

        const failed = await ops.loadAssetsByResourceKeysUnlocked(["resource:never-found"]);
        expect(failed.has("resource:never-found")).toBe(true);
        // fallbackQueries 最多 2 个查询词，每个最多 10 页护栏 => 最多 20 次请求而非无限死循环。
        expect(listAssetsPage.mock.calls.length).toBeLessThanOrEqual(20);
    });

    it("登录态删除素材先云端确认：远端拒删（如 asset_in_use）时不改本地也不写墓碑；确认成功后才落墓碑", async () => {
        const assetItem = {
            id: "ua-in-use",
            kind: "image",
            title: "引用中素材",
            coverUrl: "",
            tags: [],
            category: "material",
            status: "confirmed",
            source: "Canvas",
            createdAt: "2026-12-20T00:00:00Z",
            updatedAt: "2026-12-20T00:00:00Z",
            metadata: { resourceKey: "resource:r1" },
            data: { dataUrl: "", storageKey: "resource:r1", width: 100, height: 100, bytes: 1, mimeType: "image/png" },
        } as unknown as Asset;
        const deleteAssets = vi
            .fn()
            .mockRejectedValueOnce(new Error("asset_in_use"))
            .mockResolvedValueOnce({ ids: ["ua-in-use"] });
        const { ops, getAssets, getTombstones, removeAssetsMock } = createOps([], {
            assets: [assetItem],
            deleteAssets,
        });

        await expect(ops.deleteAssetsWithRemoteSync(["ua-in-use"])).rejects.toThrow(/asset_in_use/);
        expect(removeAssetsMock).not.toHaveBeenCalled();
        expect(getAssets().map((item) => item.id)).toEqual(["ua-in-use"]);
        expect(getTombstones()).toEqual({});

        await ops.deleteAssetsWithRemoteSync(["ua-in-use"]);
        expect(removeAssetsMock).toHaveBeenCalledWith(["ua-in-use"]);
        expect(getAssets()).toEqual([]);
        expect(getTombstones()["ua-in-use"]).toBeGreaterThan(0);
    });

    it("loadAssetsForUse 通过 hydrateRemoteAssets 合入云端存活素材并同步清除历史脏墓碑", async () => {
        const remoteAsset = {
            id: "ua-healed-1",
            kind: "image",
            title: "云端存活图片",
            coverUrl: "",
            tags: ["生成"],
            category: "material",
            status: "confirmed",
            source: "Canvas",
            createdAt: "2026-12-20T00:00:00Z",
            updatedAt: "2026-12-20T00:00:00Z",
            metadata: { resourceKey: "resource:r-healed" },
            data: { dataUrl: "", storageKey: "resource:r-healed", width: 100, height: 100, bytes: 1, mimeType: "image/png" },
        } as unknown as Asset;
        const getAssetsByIds = vi.fn(async () => ({ assets: [remoteAsset] }));
        const { ops, getAssets, getTombstones, removeAssetsMock, hydrateRemoteAssetsMock } = createOps([], { getAssetsByIds });

        // 先模拟历史脏墓碑存在
        await removeAssetsMock(["ua-healed-1"]);
        expect(getTombstones()["ua-healed-1"]).toBeGreaterThan(0);

        await ops.loadAssetsForUse(["ua-healed-1"]);
        expect(hydrateRemoteAssetsMock).toHaveBeenCalledWith([expect.objectContaining({ id: "ua-healed-1" })], { refresh: undefined });
        expect(getAssets().map((item) => item.id)).toEqual(["ua-healed-1"]);
        expect(getTombstones()["ua-healed-1"]).toBeUndefined();
    });
});
