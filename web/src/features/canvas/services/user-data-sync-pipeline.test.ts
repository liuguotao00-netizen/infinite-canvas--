import { test, expect, vi } from "vitest";
import { createUserDataSyncPipeline } from "./user-data-sync-pipeline";
import { createCanvasMediaAssetService } from "./canvas-media-assets";
import { buildCanvasOperations } from "../lib/canvas-operations";
import { parsePendingCanvasMutationJournal, serializePendingCanvasMutations, type PendingCanvasMutation } from "./sync/mutations";
import { CONFIRMED_REMOTE_DELETIONS_KEY } from "./sync/remote-delete";
import { ApiError } from "@/shared/api/client";
import { CanvasSyncBlockedError } from "./sync/retry";
import type { Asset } from "@/shared/types/asset";
import type { CanvasProject } from "@/shared/types/canvas";
import type { CanvasOperationsRequest } from "@/shared/api/user-data";

const storage = vi.hoisted(() => ({ items: new Map<string, string>(), failOnKeys: new Set<string>() }));
vi.mock("@/shared/lib/indexed-db-storage", () => ({
    scopedIndexedDbStorage: () => ({
        getItem: async (key: string) => storage.items.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            for (const fragment of storage.failOnKeys) {
                if (key.includes(fragment)) throw new Error("磁盘不可写");
            }
            storage.items.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            storage.items.delete(key);
        },
    }),
}));

const io = vi.hoisted(() => {
    class PendingError extends Error {
        keys: string[];
        constructor(keys: string[]) {
            super("素材尚未完成上传，相关画布请求已阻断等待重试");
            this.name = "CanvasMediaReferencePendingError";
            this.keys = keys;
        }
    }
    return { send: vi.fn(), get: vi.fn(), syncStatus: vi.fn(), upsert: vi.fn(), byIds: vi.fn(), ensure: vi.fn(), PendingError };
});
const leases = vi.hoisted(() => ({
    proofs: vi.fn(async () => [] as Array<{ nodeId: string; sessionId: string; token: string }>),
    versions: vi.fn(() => ({}) as Record<string, number>),
    session: () => "s",
    acknowledged: vi.fn(),
    yield: vi.fn(),
    invalidate: vi.fn(),
    releaseAll: vi.fn(),
}));
vi.mock("@/shared/auth/session-snapshot", () => ({ currentAccountId: () => "u" }));
vi.mock("@/shared/api/user-data", () => ({ applyRemoteCanvasOperations: io.send, getRemoteCanvasProject: io.get, upsertRemoteAsset: io.upsert, getRemoteAssetsByIds: io.byIds }));
vi.mock("@/shared/media/pending-media-sync", () => ({
    CanvasMediaReferencePendingError: io.PendingError,
    ensureRemoteResourceReferences: io.ensure,
    restoreRemoteTextNodeContents: async (v: unknown) => v,
}));
vi.mock("./canvas-edit-leases", () => ({ canvasEditLeases: leases }));

function project(id = "c"): CanvasProject {
    return {
        id,
        revision: 1,
        title: "base",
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

function asset(id: string, localKey: string): Asset {
    return {
        id,
        kind: "image",
        title: "图",
        coverUrl: "",
        tags: [],
        category: "material",
        status: "confirmed",
        source: "Canvas",
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        metadata: { resourceKey: localKey },
        data: { dataUrl: "blob:local", storageKey: localKey, width: 10, height: 10, bytes: 1, mimeType: "image/png" },
    } as unknown as Asset;
}

function fixture(options: {
    projects?: CanvasProject[];
    ack?: Map<string, CanvasProject>;
    assets?: Asset[];
    assetFlush?: () => Promise<void>;
    canvasFlush?: () => Promise<void>;
    bindNodes?: (input: { canvasId: string; nodes: CanvasProject["nodes"]; source: string; allowRegister?: boolean }) => unknown;
    loadAssets?: (ids: Iterable<string>) => Promise<void>;
    loadResourceKeys?: (keys: Iterable<string>) => Promise<Set<string>>;
    flushDeferred?: (id: string) => Promise<void>;
    realMedia?: boolean;
} = {}) {
    io.send.mockReset();
    io.get.mockReset();
    io.syncStatus.mockReset();
    io.syncStatus.mockResolvedValue({ revision: 1, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] });
    io.upsert.mockReset();
    io.byIds.mockReset();
    io.ensure.mockReset();
    io.ensure.mockImplementation(async (value: unknown) => value);
    io.upsert.mockImplementation(async (asset: Asset) => ({ asset: { id: asset.id } }));
    io.byIds.mockResolvedValue({ assets: [] });
    storage.items.clear();
    storage.failOnKeys.clear();
    leases.proofs.mockReset();
    leases.proofs.mockResolvedValue([]);
    leases.acknowledged.mockReset();
    leases.invalidate.mockReset();
    const base = project();
    const initialProjects = options.projects ?? [{ ...base, title: "A" }];
    const state = { projects: initialProjects, epoch: 0, journal: "", failJournalPersist: false, assets: options.assets ?? [] as Asset[], saves: [] as Array<{ id: string; status: string; detail?: string }> };
    const ack = options.ack ?? new Map([[base.id, base]]);
    const pending = new Map<string, PendingCanvasMutation>();
    const acknowledgedAssets = new Map<string, Asset>();
    const confirmedRemoteDeletions = new Map();
    const verified = new Set<string>();
    let index = 0;
    let assetSeq = 0;
    const bindCalls: Array<{ canvasId: string; source: string; allowRegister?: boolean }> = [];
    const adoptCanonicalAssetMock = vi.fn((oldId: string, canonical: Asset) => {
        const next: Asset[] = [];
        let replaced = false;
        for (const item of state.assets) {
            if (item.id === oldId || item.id === canonical.id) {
                if (!replaced) {
                    next.push(canonical);
                    replaced = true;
                }
                continue;
            }
            next.push(item);
        }
        if (!replaced) next.unshift(canonical);
        state.assets = next;
    });
    const assetPort = {
        getAssets: () => state.assets,
        updateAssets: (updater: (assets: Asset[]) => Asset[]) => {
            state.assets = updater(state.assets);
        },
        addAsset: (input: Omit<Asset, "id" | "createdAt" | "updatedAt">) => {
            const id = `asset-${++assetSeq}`;
            state.assets = [{ ...input, id, createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" } as unknown as Asset, ...state.assets];
            return id;
        },
        updateAsset: (id: string, patch: Partial<Asset>) => {
            state.assets = state.assets.map((item) => (item.id === id ? ({ ...item, ...patch } as Asset) : item));
        },
        hydrateRemoteAssets: (items: Asset[], opts?: { refresh?: boolean }) => {
            const map = new Map(state.assets.map((item) => [item.id, item]));
            for (const item of items) {
                if (opts?.refresh || !map.has(item.id)) map.set(item.id, item);
            }
            state.assets = [...map.values()];
        },
        adoptCanonicalAsset: adoptCanonicalAssetMock,
        getTombstones: () => ({}),
        readTombstones: async () => ({}),
        flushPersistence: options.assetFlush ?? (async () => undefined),
    };
    const mediaAssets = options.realMedia
        ? createCanvasMediaAssetService({ assets: assetPort, scope: () => "u" })
        : ({
              refreshTombstones: async () => ({}),
              flushPersistence: async () => undefined,
              bindNodes: (input: { canvasId: string; nodes: CanvasProject["nodes"]; source: string; allowRegister?: boolean }) => {
                  bindCalls.push({ canvasId: input.canvasId, source: input.source, allowRegister: input.allowRegister });
                  if (options.bindNodes) return options.bindNodes(input);
                  return { nodes: input.nodes, changedNodeIds: [], registeredAssetIds: [], pendingVerificationIds: [], pendingVerificationNodeIds: [], pendingMaterializationNodeIds: [], blocked: [] };
              },
          } as never);
    const loadAssetsCalls: string[][] = [];
    const resourceKeyCalls: string[][] = [];
    const setSaveStatus = (id: string, status: string, detail?: string) => {
        state.saves.push({ id, status, detail });
    };
    const pipeline = createUserDataSyncPipeline({
        ports: {
            canvas: {
                getProjects: () => state.projects,
                updateProjects: (fn: (items: CanvasProject[]) => CanvasProject[]) => {
                    state.projects = fn(state.projects);
                },
                flushPersistence: options.canvasFlush ?? (async () => undefined),
            },
            asset: assetPort,
        } as never,
        remote: {
            getUserDataSnapshot: vi.fn(),
            getCanvasProject: io.get,
            getCanvasSyncStatus: io.syncStatus,
            applyCanvasOperations: io.send,
            listAssetsPage: vi.fn(),
            upsertAsset: io.upsert,
            getAssetsByIds: io.byIds,
            deleteAssets: vi.fn(),
            deleteCanvasProjects: vi.fn(),
            changeCanvasEditLease: vi.fn(),
            ensureRemoteResourceReferences: io.ensure,
            restoreRemoteTextNodeContents: async <T,>(value: T) => value,
            createMediaReferencePendingError: (keys: string[]) => new io.PendingError(keys),
        },
        mediaAssets,
        getSessionEpoch: () => state.epoch,
        setSaveStatus,
        pendingCanvasMutations: pending,
        acknowledgedProjects: ack,
        acknowledgedAssets,
        confirmedRemoteDeletions,
        verifiedProjects: verified,
        deferredCanvasRefreshes: new Map<string, number>(),
        persistConfirmedCanvasBaselines: async () => undefined,
        persistPendingCanvasMutationJournal: async () => {
            if (state.failJournalPersist) throw new Error("磁盘不可写");
            state.journal = serializePendingCanvasMutations(pending.values());
        },
        markSyncQueued: vi.fn(),
        loadAssetsForUseUnlocked: async (ids, loadOptions) => {
            const list = [...ids];
            loadAssetsCalls.push(loadOptions?.refresh ? list.map((id) => `refresh:${id}`) : list);
            if (options.loadAssets) await options.loadAssets(ids);
        },
        loadAssetsByResourceKeysUnlocked: async (keys) => {
            const list = [...keys];
            resourceKeyCalls.push(list);
            if (options.loadResourceKeys) return options.loadResourceKeys(keys);
            return new Set<string>();
        },
        flushDeferredCanvasRefreshUnlocked: options.flushDeferred ?? (async () => undefined),
        enqueueDirtyProjects: (projects) => {
            for (const item of projects) {
                if (pending.has(item.id)) continue;
                const baseline = ack.get(item.id);
                const operations = buildCanvasOperations(baseline, item);
                if (!operations.length) continue;
                pending.set(
                    item.id,
                    structuredClone({
                        projectId: item.id,
                        baseline,
                        localPrepared: item,
                        prepared: item,
                        createdAt: new Date().toISOString(),
                        request: { mutationId: `id-${++index}`, operations, baseRevision: baseline?.revision },
                    }),
                );
            }
        },
    });
    return {
        state,
        pending,
        base,
        ack,
        acknowledgedAssets,
        confirmedRemoteDeletions,
        verified,
        drain: pipeline.drainRemoteUserDataChanges,
        bindCalls,
        loadAssetsCalls,
        resourceKeyCalls,
        adoptCanonicalAssetMock,
        recoveryRecords: (id = "c") => {
            const raw = storage.items.get(`mfncanvas:canvas-unverified-recovery:${id}`);
            return raw ? (JSON.parse(raw) as Array<{ project: CanvasProject; reason?: string }>) : [];
        },
        confirmedDeleteMarkers: () => {
            const raw = storage.items.get(CONFIRMED_REMOTE_DELETIONS_KEY);
            return raw ? (JSON.parse(raw) as Array<{ projectId: string }>) : [];
        },
    };
}

test("延迟确认 A 不覆盖 B、聊天和节点；服务端并发内容保留，下一请求基于新版本和新 ID", async () => {
    const { state, pending, base, ack, drain } = fixture();
    const b = { ...base, title: "B", chatSessions: [{ id: "chat", provider: "api", messages: [], title: "chat" }], nodes: [{ id: "new", type: "text", metadata: { content: "B" } }] } as unknown as CanvasProject;
    const response = { ...base, title: "A", revision: 2, showImageInfo: true };
    io.send.mockImplementationOnce(async () => {
        state.projects = [b];
        return { project: response, revision: 2 };
    });
    await drain();
    expect(state.projects[0]).toMatchObject({ title: "B", revision: 2, showImageInfo: true, chatSessions: [{ id: "chat" }], nodes: [{ id: "new" }] });
    expect(ack.get("c")?.title).toBe("A");
    expect(pending.size).toBe(1);
    const next = parsePendingCanvasMutationJournal(state.journal).entries[0]!.request;
    expect(next.baseRevision).toBe(2);
    expect(next.mutationId).not.toBe(io.send.mock.calls[0]![1].mutationId);
    io.send.mockResolvedValueOnce({ project: { ...state.projects[0], revision: 3 }, revision: 3 });
    await drain();
    expect(io.send.mock.calls[1]![1]).toEqual(next);
    expect(pending.size).toBe(0);
});

test.each(["删除", "切号"])("在途%s不恢复项目也不写错账号", async (mode) => {
    const { state, base, ack, drain } = fixture();
    io.send.mockImplementationOnce(async () => {
        state.projects = [];
        if (mode === "切号") state.epoch++;
        return { project: { ...base, title: "A", revision: 2 }, revision: 2 };
    });
    await expect(drain()).rejects.toThrow();
    expect(state.projects).toEqual([]);
    expect(ack.get("c")).toEqual(base);
});

test("409 拉取期间的新标题基于远端 revision 合并排队，不标记冲突也不抛阻断", async () => {
    const { state, base, pending, drain, recoveryRecords } = fixture();
    io.send.mockRejectedValueOnce(new ApiError("冲突", 409, "canvas_revision_conflict"));
    io.get.mockImplementationOnce(async () => {
        state.projects = [{ ...base, title: "B" }];
        return { project: { ...base, revision: 2, showImageInfo: true } };
    });
    await drain();
    expect(io.send).toHaveBeenCalledTimes(1);
    const firstRequest = io.send.mock.calls[0]![1] as CanvasOperationsRequest;
    expect(state.projects[0]).toMatchObject({ title: "B", showImageInfo: true });
    expect(pending.get("c")?.request.baseRevision).toBe(2);
    expect(pending.get("c")?.request.mutationId).not.toBe(firstRequest.mutationId);
    expect(parsePendingCanvasMutationJournal(state.journal).entries[0]?.request.baseRevision).toBe(2);
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "pending" });
    expect(recoveryRecords()).toHaveLength(0);
    const next = parsePendingCanvasMutationJournal(state.journal).entries[0]!.request;
    io.send.mockResolvedValueOnce({ revision: 3, project: { ...state.projects[0], revision: 3 } });
    await drain();
    expect(io.send).toHaveBeenCalledTimes(2);
    expect(io.send.mock.calls[1]![1]).toEqual(next);
    expect(pending.size).toBe(0);
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "saved" });
});

test("双标签并发编辑 409 合并保留双方节点改动，不产生假冲突", async () => {
    const base = project();
    const localNode = { id: "local-node", type: "text" as const, title: "本地标签节点", position: { x: 0, y: 0 }, width: 120, height: 60, metadata: { content: "本地" } } as CanvasProject["nodes"][number];
    const remoteNode = { id: "remote-node", type: "text" as const, title: "另一标签节点", position: { x: 200, y: 0 }, width: 120, height: 60, metadata: { content: "远端" } } as CanvasProject["nodes"][number];
    const local: CanvasProject = { ...base, nodes: [localNode] };
    const { state, pending, drain, recoveryRecords, ack } = fixture({ projects: [local], ack: new Map([["c", base]]) });
    io.send.mockRejectedValueOnce(new ApiError("冲突", 409, "canvas_revision_conflict"));
    io.get.mockResolvedValueOnce({ project: { ...base, revision: 2, nodes: [remoteNode] } });
    await drain();
    expect(state.projects[0]?.nodes.map((node) => node.id).sort()).toEqual(["local-node", "remote-node"]);
    expect(pending.get("c")?.request.baseRevision).toBe(2);
    expect(parsePendingCanvasMutationJournal(state.journal).entries[0]?.request.operations.some((op) => op.type === "create_node" && op.node.id === "local-node")).toBe(true);
    expect(parsePendingCanvasMutationJournal(state.journal).entries[0]?.request.operations.some((op) => op.type === "create_node" && op.node.id === "remote-node")).toBe(false);
    expect(ack.get("c")?.nodes.map((node) => node.id)).toEqual(["remote-node"]);
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    expect(recoveryRecords()).toHaveLength(0);
    io.send.mockResolvedValueOnce({ revision: 3, project: { ...state.projects[0]!, revision: 3 } });
    await drain();
    expect(pending.size).toBe(0);
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "saved" });
});

test("409 合并后无剩余差异直接确认，删除 journal 并保留远端基线", async () => {
    const { state, base, pending, ack, drain, recoveryRecords } = fixture();
    const desired = { ...base, title: "A" };
    state.projects = [desired];
    pending.set("c", structuredClone({
        projectId: "c",
        request: { mutationId: "m-1", baseRevision: 1, operations: buildCanvasOperations(base, desired) },
        baseline: base,
        prepared: desired,
        localPrepared: desired,
        createdAt: "2026-12-21T00:00:00Z",
    }));
    io.send.mockRejectedValueOnce(new ApiError("冲突", 409, "canvas_revision_conflict"));
    io.get.mockResolvedValueOnce({ project: { ...desired, revision: 2 } });
    await drain();
    expect(io.send).toHaveBeenCalledTimes(1);
    expect(pending.size).toBe(0);
    expect(parsePendingCanvasMutationJournal(state.journal).entries).toHaveLength(0);
    expect(ack.get("c")?.revision).toBe(2);
    expect(ack.get("c")?.title).toBe("A");
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "saved" });
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    expect(recoveryRecords()).toHaveLength(0);
});

test("第二批断线后从 journal 恢复，仅原样重放尾批", async () => {
    const { state, base, pending, drain } = fixture();
    const nodes = Array.from({ length: 503 }, (_, i) => ({ id: `n${i}`, type: "text", metadata: { content: `n${i}` } })) as CanvasProject["nodes"];
    state.projects = [{ ...base, nodes }];
    io.send
        .mockImplementationOnce(async (_id: string, r: CanvasOperationsRequest) => ({ revision: 2, project: { ...base, revision: 2, nodes: nodes.slice(0, r.operations.length) } }))
        .mockRejectedValueOnce(new Error("断线"));
    await expect(drain()).rejects.toThrow("断线");
    const entry = parsePendingCanvasMutationJournal(state.journal).entries[0]!;
    expect(entry.request.operations).toHaveLength(3);
    expect(entry.request.baseRevision).toBe(2);
    pending.set("c", entry);
    io.send.mockResolvedValueOnce({ revision: 3, project: { ...base, nodes, revision: 3 } });
    await drain();
    expect(io.send.mock.calls[2]![1]).toEqual(io.send.mock.calls[1]![1]);
    expect(pending.size).toBe(0);
});

test("封存业务身份后重放保持 mutationId/基线/操作不变，仅重取临时传输凭证", async () => {
    const { state, base, drain } = fixture();
    const moved = { ...base, nodes: [{ id: "n1", type: "text" as const, title: "新", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "x" } } as CanvasProject["nodes"][number]] };
    state.projects = [moved];
    leases.proofs
        .mockResolvedValueOnce([{ nodeId: "n1", sessionId: "s", token: "old-token" }])
        .mockResolvedValueOnce([{ nodeId: "n1", sessionId: "s", token: "new-token" }])
        .mockResolvedValueOnce([{ nodeId: "n1", sessionId: "s", token: "new-token" }]);
    io.send.mockRejectedValueOnce(new Error("断线"));
    await expect(drain()).rejects.toThrow("断线");
    const sealed = parsePendingCanvasMutationJournal(state.journal).entries[0]!;
    expect(sealed.sealed).toBe(true);
    expect(sealed.request.mutationId).toBe("id-1");
    expect(sealed.request.operations).toHaveLength(1);
    io.send.mockResolvedValueOnce({ revision: 2, project: { ...moved, revision: 2 } });
    await drain();
    const first = io.send.mock.calls[0]![1] as CanvasOperationsRequest;
    const second = io.send.mock.calls[1]![1] as CanvasOperationsRequest;
    expect(second.mutationId).toBe(first.mutationId);
    expect(second.baseRevision).toBe(first.baseRevision);
    expect(second.operations).toEqual(first.operations);
    expect(second.editProofs).toEqual([{ nodeId: "n1", sessionId: "s", token: "new-token" }]);
});

test("发送副本改写不回写实时 Store，素材先于画布同步并确认本地持久化", async () => {
    const localKey = "image:u1:local";
    const base = project();
    const localAsset = asset("asset-1", localKey);
    const node = { id: "n1", type: "image" as const, title: "新图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "blob:local", storageKey: localKey, assetId: "asset-1" } } as CanvasProject["nodes"][number];
    const baselineNode = { ...node, title: "旧图", metadata: { ...node.metadata, content: "/api/resources/old/file", storageKey: "resource:old" } };
    const baseline: CanvasProject = { ...base, nodes: [baselineNode] };
    const stateProject: CanvasProject = { ...base, title: "A", nodes: [node] };
    const { state, drain } = fixture({ projects: [stateProject], ack: new Map([["c", baseline]]), assets: [localAsset] });
    let liveKeyDuringSend = "";
    let requestKeyDuringSend = "";
    io.ensure.mockImplementation(async (value: unknown) => {
        const record = value as { data?: { storageKey?: string }; nodes?: Array<{ metadata?: { storageKey?: string; content?: string } }> };
        if (record.data?.storageKey === localKey) {
            return { ...localAsset, data: { ...localAsset.data, storageKey: "resource:r9", dataUrl: "/api/resources/r9/file" } };
        }
        if (record.nodes) {
            return {
                ...stateProject,
                nodes: record.nodes.map((item) => ({
                    ...item,
                    metadata: { ...item.metadata, storageKey: "resource:r9", content: "/api/resources/r9/file" },
                })),
            };
        }
        return value;
    });
    io.send.mockImplementationOnce(async (_id: string, request: CanvasOperationsRequest) => {
        liveKeyDuringSend = state.projects[0]?.nodes[0]?.metadata?.storageKey || "";
        const patchOp = request.operations.find((op) => op.type === "patch_node");
        requestKeyDuringSend = String(patchOp?.type === "patch_node" ? patchOp.patch["metadata.storageKey"] : "");
        return { revision: 2, project: { ...state.projects[0], revision: 2, nodes: [{ ...node, metadata: { ...node.metadata, storageKey: "resource:r9", content: "/api/resources/r9/file" } }] } };
    });
    await drain();
    expect(liveKeyDuringSend).toBe(localKey);
    expect(requestKeyDuringSend).toBe("resource:r9");
    expect(io.upsert).toHaveBeenCalledTimes(1);
    expect(io.upsert.mock.calls[0]![0]).toMatchObject({ id: "asset-1", data: { storageKey: "resource:r9" } });
    expect((io.send.mock.calls[0]![1] as CanvasOperationsRequest).operations.some((op) => op.type === "patch_node" && op.patch["metadata.storageKey"] === "resource:r9")).toBe(true);
});

test("本地持久化失败阻断发送并提示本地保存失败", async () => {
    const { state, drain } = fixture({ assetFlush: async () => { throw new Error("磁盘不可写"); } });
    await expect(drain()).rejects.toBeInstanceOf(CanvasSyncBlockedError);
    expect(io.send).not.toHaveBeenCalled();
    expect(state.saves.some((save) => save.status === "error" && save.detail?.includes("本地保存失败"))).toBe(true);
    expect(state.saves.some((save) => save.status === "saved")).toBe(false);
});

test("单个素材同步失败只阻止依赖它的项目，无关项目继续同步", async () => {
    const base = project("p1");
    const base2 = project("p2");
    const badAsset = asset("bad", "image:u1:bad");
    const p1: CanvasProject = { ...base, title: "A", nodes: [{ id: "n1", type: "image" as const, title: "图", position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { content: "blob:bad", storageKey: "image:u1:bad", assetId: "bad" } } as CanvasProject["nodes"][number]] };
    const p2: CanvasProject = { ...base2, title: "B" };
    const ack = new Map<string, CanvasProject>([["p1", base], ["p2", base2]]);
    const { state, drain, pending } = fixture({ projects: [p1, p2], ack, assets: [badAsset] });
    io.ensure.mockImplementation(async (value: unknown) => {
        if ((value as Asset).id === "bad") throw new io.PendingError(["image:u1:bad"]);
        return value;
    });
    io.send.mockImplementation(async (id: string) => {
        const current = state.projects.find((item) => item.id === id)!;
        return { revision: 2, project: { ...project(id), title: current.title, revision: 2 } };
    });
    await drain();
    expect(io.send).toHaveBeenCalledTimes(1);
    expect(io.send.mock.calls[0]![0]).toBe("p2");
    expect(pending.has("p1")).toBe(true);
    expect(pending.has("p2")).toBe(false);
    expect(state.saves.some((save) => save.id === "p1" && save.status === "pending" && save.detail?.includes("等待关联素材同步完成"))).toBe(true);
});

test("媒体引用被明确拒绝后首次修复只排队重提，耗尽仅阻断一次并保留 journal 与恢复副本", async () => {
    const base = project();
    const p1: CanvasProject = { ...base, title: "A", nodes: [{ id: "n1", type: "image" as const, title: "图", position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { content: "blob:x", storageKey: "resource:r1", assetId: "asset-missing" } } as CanvasProject["nodes"][number]] };
    const { state, drain, pending, loadAssetsCalls, bindCalls, recoveryRecords } = fixture({ projects: [p1], ack: new Map([["c", base]]) });
    io.byIds.mockResolvedValue({ assets: [] });
    io.get.mockResolvedValue({ project: { ...base, revision: 2, nodes: p1.nodes } });
    io.send.mockRejectedValueOnce(new ApiError("素材待处理", 409, "canvas_media_assets_pending")).mockRejectedValueOnce(new ApiError("素材待处理", 409, "canvas_media_assets_pending"));
    await drain();
    const repaired = parsePendingCanvasMutationJournal(state.journal).entries[0]!;
    expect(io.send).toHaveBeenCalledTimes(1);
    expect(repaired.repairCount).toBe(1);
    expect(repaired.request.mutationId).not.toBe("id-1");
    expect(loadAssetsCalls.some((ids) => ids.some((id) => id.startsWith("refresh:")))).toBe(true);
    expect(bindCalls.some((call) => call.source === "sync" && call.allowRegister === true)).toBe(true);
    expect(pending.has("c")).toBe(true);
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "pending" });
    expect(recoveryRecords()).toHaveLength(0);

    await expect(drain()).rejects.toBeInstanceOf(CanvasSyncBlockedError);
    const exhausted = parsePendingCanvasMutationJournal(state.journal).entries[0]!;
    expect(io.send).toHaveBeenCalledTimes(2);
    expect(exhausted.repairCount).toBe(1);
    expect(pending.has("c")).toBe(true);
    expect(state.saves.filter((save) => save.status === "conflict")).toHaveLength(1);
    expect(state.saves.at(-1)?.detail).toContain("已自动修复一次");
    const copies = recoveryRecords();
    expect(copies).toHaveLength(1);
    expect(copies[0]?.reason).toBe("conflict");
    expect(copies[0]?.project.title).toBe("A");
});

test("媒体首次修复后重提成功只确认一次，不进入冲突也不产生恢复副本", async () => {
    const base = project();
    const p1: CanvasProject = { ...base, title: "A", nodes: [{ id: "n1", type: "image" as const, title: "图", position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { content: "blob:x", storageKey: "resource:r1", assetId: "asset-1" } } as CanvasProject["nodes"][number]] };
    const { state, drain, pending, recoveryRecords } = fixture({ projects: [p1], ack: new Map([["c", base]]) });
    io.byIds.mockResolvedValue({ assets: [] });
    io.get.mockResolvedValue({ project: { ...base, revision: 2, nodes: p1.nodes } });
    io.send.mockRejectedValueOnce(new ApiError("素材待处理", 409, "canvas_media_assets_pending")).mockResolvedValueOnce({ revision: 3, project: { ...p1, revision: 3 } });
    await drain();
    expect(pending.get("c")?.repairCount).toBe(1);
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    await drain();
    expect(io.send).toHaveBeenCalledTimes(2);
    expect(pending.size).toBe(0);
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "saved" });
    expect(recoveryRecords()).toHaveLength(0);
});

test("同键异参先核对云端结果再生成新身份，不换键盲发", async () => {
    const { state, base, pending, drain, recoveryRecords } = fixture();
    state.projects = [{ ...base, title: "B" }];
    io.send.mockRejectedValueOnce(new ApiError("键复用", 409, "canvas_mutation_id_reused"));
    io.get.mockResolvedValueOnce({ project: { ...base, revision: 2 } });
    await drain();
    expect(io.get).toHaveBeenCalledTimes(1);
    expect(io.send).toHaveBeenCalledTimes(1);
    const next = parsePendingCanvasMutationJournal(state.journal).entries[0]!;
    expect(next.request.mutationId).not.toBe("id-1");
    expect(next.request.baseRevision).toBe(2);
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    expect(recoveryRecords()).toHaveLength(0);
    io.send.mockResolvedValueOnce({ revision: 3, project: { ...state.projects[0]!, revision: 3 } });
    await drain();
    expect(io.send.mock.calls[1]![1]).toEqual(next.request);
    expect(pending.size).toBe(0);
});

test("普通版本冲突自动合并有界，耗尽后保留 journal 与恢复副本只阻断一次", async () => {
    const { state, base, pending, drain, recoveryRecords } = fixture();
    io.get.mockResolvedValue({ project: { ...base, revision: 2, showImageInfo: true } });
    io.send.mockRejectedValue(new ApiError("冲突", 409, "canvas_revision_conflict"));
    for (let step = 1; step <= 3; step += 1) {
        await drain();
        expect(pending.get("c")?.reconcileCount).toBe(step);
        expect(pending.has("c")).toBe(true);
        expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
    }
    await expect(drain()).rejects.toMatchObject({ reason: "canvas_reconcile_exhausted" });
    expect(io.send).toHaveBeenCalledTimes(4);
    expect(pending.has("c")).toBe(true);
    expect(parsePendingCanvasMutationJournal(state.journal).entries[0]?.reconcileCount).toBe(3);
    expect(state.saves.filter((save) => save.status === "conflict")).toHaveLength(1);
    expect(recoveryRecords()).toHaveLength(1);
});

test("409 合并失败保留原 journal 与恢复副本并只阻断一次", async () => {
    const { state, base, pending, drain, recoveryRecords } = fixture();
    io.send.mockRejectedValueOnce(new ApiError("冲突", 409, "canvas_revision_conflict"));
    io.get.mockRejectedValueOnce(new Error("网络断开"));
    await expect(drain()).rejects.toBeInstanceOf(CanvasSyncBlockedError);
    expect(pending.has("c")).toBe(true);
    expect(parsePendingCanvasMutationJournal(state.journal).entries[0]?.request.mutationId).toBe("id-1");
    expect(state.saves.filter((save) => save.status === "conflict")).toHaveLength(1);
    expect(recoveryRecords()).toHaveLength(1);
    expect(state.projects[0]).toMatchObject({ id: base.id, title: "A" });
});

test("409 合并落盘失败保留原日志并标记本地保存失败", async () => {
    const { state, base, pending, drain } = fixture();
    io.send.mockImplementationOnce(async () => {
        state.failJournalPersist = true;
        throw new ApiError("冲突", 409, "canvas_revision_conflict");
    });
    io.get.mockResolvedValueOnce({ project: { ...base, revision: 2 } });
    await expect(drain()).rejects.toBeInstanceOf(CanvasSyncBlockedError);
    expect(pending.has("c")).toBe(true);
    expect(state.saves.some((save) => save.status === "error" && save.detail?.includes("本地保存失败"))).toBe(true);
    expect(state.projects[0]).toBeDefined();
});

test("更新遇 404 经权威状态确认远删后先存恢复副本与清理意图再清理，旧 ID 不复活", async () => {
    const { state, base, pending, ack, verified, drain, recoveryRecords, confirmedDeleteMarkers, confirmedRemoteDeletions } = fixture();
    state.projects = [{ ...base, title: "本地最新标题", nodes: [{ id: "n1", type: "text" as const, title: "本地节点", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "最新" } } as CanvasProject["nodes"][number]] }];
    io.send.mockRejectedValueOnce(new ApiError("画布不存在或已删除", 404, "not_found"));
    io.syncStatus.mockResolvedValueOnce({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
    await expect(drain()).rejects.toMatchObject({ reason: "canvas_remote_deleted" });
    expect(io.syncStatus).toHaveBeenCalledWith("c");
    expect(recoveryRecords()[0]?.project.title).toBe("本地最新标题");
    expect(recoveryRecords()[0]?.reason).toBe("remote_deleted");
    expect(confirmedDeleteMarkers().map((item) => item.projectId)).toEqual(["c"]);
    expect(confirmedRemoteDeletions.has("c")).toBe(true);
    expect(pending.has("c")).toBe(false);
    expect(ack.has("c")).toBe(false);
    expect(verified.has("c")).toBe(false);
    expect(state.projects).toEqual([]);
    expect(parsePendingCanvasMutationJournal(state.journal).entries).toHaveLength(0);
    expect(state.saves.some((save) => save.status === "conflict")).toBe(false);
});

test("更新遇 404 但证据不足时保留原稿与 journal，不清理也不生成新请求", async () => {
    for (const status of [
        { revision: 1, exists: true, serverTime: "2026-12-21T00:00:00Z", leases: [] },
        new Error("网络异常"),
    ]) {
        const { state, pending, ack, drain, recoveryRecords, confirmedDeleteMarkers } = fixture();
        io.send.mockRejectedValueOnce(new ApiError("画布不存在或已删除", 404, "not_found"));
        if (status instanceof Error) io.syncStatus.mockRejectedValueOnce(status);
        else io.syncStatus.mockResolvedValueOnce(status);
        await expect(drain()).rejects.toMatchObject({ reason: "canvas_remote_delete_unverified" });
        expect(state.projects[0]).toBeDefined();
        expect(pending.has("c")).toBe(true);
        expect(ack.has("c")).toBe(true);
        expect(state.saves.some((save) => save.status === "conflict" && save.detail?.includes("待核对"))).toBe(true);
        expect(recoveryRecords()).toHaveLength(0);
        expect(confirmedDeleteMarkers()).toEqual([]);
        expect(io.send).toHaveBeenCalledTimes(1);
    }
});

test("确认远删但恢复副本写失败时禁止清理原稿与 journal", async () => {
    const { state, pending, ack, drain, recoveryRecords, confirmedDeleteMarkers } = fixture();
    io.send.mockRejectedValueOnce(new ApiError("画布不存在或已删除", 404, "not_found"));
    io.syncStatus.mockResolvedValueOnce({ revision: 1, exists: false, serverTime: "2026-12-21T00:00:00Z", leases: [] });
    storage.failOnKeys.add("canvas-unverified-recovery:c");
    await expect(drain()).rejects.toMatchObject({ reason: "local_persistence" });
    expect(state.projects[0]).toBeDefined();
    expect(pending.has("c")).toBe(true);
    expect(ack.has("c")).toBe(true);
    expect(parsePendingCanvasMutationJournal(state.journal).entries).toHaveLength(1);
    expect(recoveryRecords()).toHaveLength(0);
    expect(confirmedDeleteMarkers()).toEqual([]);
    expect(state.saves.some((save) => save.status === "error" && save.detail?.includes("本地恢复副本"))).toBe(true);
});

test("同步预检按资源键匹配既有素材并绑定，不重复登记", async () => {
    const base = project();
    const existing = {
        id: "existing-r1",
        kind: "image",
        title: "既有素材",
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
    const node = {
        id: "n-key",
        type: "image" as const,
        title: "仅资源键",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" as const },
    } as CanvasProject["nodes"][number];
    const p1: CanvasProject = { ...base, title: "A", nodes: [node] };
    const { state, drain, resourceKeyCalls, pending } = fixture({
        projects: [p1],
        ack: new Map([["c", base]]),
        assets: [existing],
        realMedia: true,
        loadResourceKeys: async () => new Set<string>(),
    });
    io.send.mockImplementation(async (id: string, request: CanvasOperationsRequest) => {
        const current = state.projects.find((item) => item.id === id)!;
        const created = request.operations.find((operation) => operation.type === "create_node");
        expect(created?.type === "create_node" ? created.node.metadata?.assetId : undefined).toBe("existing-r1");
        return { revision: 2, project: { ...project(id), title: current.title, revision: 2, nodes: current.nodes } };
    });
    await drain();
    expect(resourceKeyCalls.some((keys) => keys.includes("resource:r1"))).toBe(true);
    expect(state.assets).toHaveLength(1);
    expect(state.projects[0]?.nodes[0]?.metadata?.assetId).toBe("existing-r1");
    expect(pending.has("c")).toBe(false);
});

test("资源键预检失败时禁止自动补建素材，避免重复 asset", async () => {
    const base = project();
    const node = {
        id: "n-key",
        type: "image" as const,
        title: "仅资源键",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/api/resources/r1/file", storageKey: "resource:r1", status: "success" as const },
    } as CanvasProject["nodes"][number];
    const p1: CanvasProject = { ...base, title: "A", nodes: [node] };
    const { state, drain } = fixture({
        projects: [p1],
        ack: new Map([["c", base]]),
        assets: [],
        realMedia: true,
        loadResourceKeys: async () => new Set(["resource:r1"]),
    });
    io.send.mockImplementation(async (id: string) => {
        const current = state.projects.find((item) => item.id === id)!;
        return { revision: 2, project: { ...project(id), title: current.title, revision: 2, nodes: current.nodes } };
    });
    await drain();
    expect(state.assets).toHaveLength(0);
    expect(state.projects[0]?.nodes[0]?.metadata?.assetId).toBeUndefined();
});

test("同步预检不把临时 blob/data 预览登记为正式素材", async () => {
    const base = project();
    const node = {
        id: "n-temp",
        type: "image" as const,
        title: "临时预览",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "blob:https://cdn.example/temp", status: "success" as const },
    } as CanvasProject["nodes"][number];
    const p1: CanvasProject = { ...base, title: "A", nodes: [node] };
    const { state, drain } = fixture({ projects: [p1], ack: new Map([["c", base]]), realMedia: true });
    io.send.mockImplementation(async (id: string) => {
        const current = state.projects.find((item) => item.id === id)!;
        return { revision: 2, project: { ...project(id), title: current.title, revision: 2, nodes: current.nodes } };
    });
    await drain();
    expect(state.assets).toHaveLength(0);
    expect(state.projects[0]?.nodes[0]?.metadata?.assetId).toBeUndefined();
});

test("服务端按资源身份幂等返回已有素材时，本地改用规范素材并改写画布节点绑定", async () => {
    const base = project();
    const localKey = "resource:r9";
    const localAsset = asset("tab2-asset", localKey);
    const node = {
        id: "n-canonical",
        type: "image" as const,
        title: "图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { content: "/api/resources/r9/file", storageKey: localKey, assetId: "tab2-asset", status: "success" as const },
    } as CanvasProject["nodes"][number];
    const p1: CanvasProject = { ...base, title: "A", nodes: [node] };
    const { state, drain, acknowledgedAssets, adoptCanonicalAssetMock } = fixture({ projects: [p1], ack: new Map([["c", base]]), assets: [localAsset] });
    io.upsert.mockResolvedValueOnce({ asset: { id: "server-asset" } });
    io.byIds.mockResolvedValueOnce({ assets: [asset("server-asset", localKey)] });
    let sentAssetId = "";
    io.send.mockImplementationOnce(async (id: string, request: CanvasOperationsRequest) => {
        const created = request.operations.find((operation) => operation.type === "create_node");
        sentAssetId = created?.type === "create_node" ? created.node.metadata?.assetId || "" : "";
        const current = state.projects.find((item) => item.id === id)!;
        return { revision: 2, project: { ...project(id), title: current.title, revision: 2, nodes: current.nodes } };
    });
    await drain();
    expect(io.byIds).toHaveBeenCalledWith(["server-asset"]);
    expect(adoptCanonicalAssetMock).toHaveBeenCalledWith("tab2-asset", expect.objectContaining({ id: "server-asset" }));
    expect(state.assets.map((item) => item.id)).toEqual(["server-asset"]);
    expect(state.projects[0]?.nodes[0]?.metadata?.assetId).toBe("server-asset");
    expect(sentAssetId).toBe("server-asset");
    expect(acknowledgedAssets.get("server-asset")?.id).toBe("server-asset");
    expect(acknowledgedAssets.has("tab2-asset")).toBe(false);
});

test("常规快路径省略 project 时合成规范化确认基线，剥离瞬态进度与 null connectionStyle 且不回拉远端", async () => {
    const base = project();
    const dirtyNode = {
        id: "n-fast",
        type: "image" as const,
        title: "图",
        position: { x: 10, y: 20 },
        width: 120,
        height: 80,
        metadata: {
            content: "/api/resources/r1/file",
            storageKey: "resource:r1",
            status: "success" as const,
            fileUploadProgress: 65,
            progress: 80,
        },
    } as unknown as CanvasProject["nodes"][number];
    const localProject = {
        ...base,
        title: "快路径标题",
        connectionStyle: null as unknown as CanvasProject["connectionStyle"],
        nodes: [dirtyNode],
    };
    const { state, ack, pending, drain } = fixture({
        projects: [localProject],
        ack: new Map([["c", base]]),
    });

    io.send.mockResolvedValueOnce({
        revision: 2,
        updatedAt: "2026-12-28T05:00:00Z",
        createdAt: "2026-12-20T00:00:00Z",
    });

    await drain();

    expect(io.get).not.toHaveBeenCalled();
    expect(pending.size).toBe(0);
    const confirmed = ack.get("c")!;
    expect(confirmed.revision).toBe(2);
    expect(confirmed.title).toBe("快路径标题");
    expect(confirmed.updatedAt).toBe("2026-12-28T05:00:00Z");
    expect(confirmed.createdAt).toBe("2026-12-20T00:00:00Z");
    expect(Object.prototype.hasOwnProperty.call(confirmed, "connectionStyle")).toBe(false);
    const confirmedMeta = confirmed.nodes[0]?.metadata as Record<string, unknown> | undefined;
    expect(confirmedMeta?.fileUploadProgress).toBeUndefined();
    expect(confirmedMeta?.progress).toBeUndefined();
    expect(state.projects[0]?.revision).toBe(2);
    expect(state.saves.at(-1)).toMatchObject({ id: "c", status: "saved" });
});

test("merged/repaired 响应携带完整 project 时直接采用权威文档，无需额外回拉", async () => {
    const base = project();
    const { state, ack, pending, drain } = fixture({
        projects: [{ ...base, title: "本地标题" }],
        ack: new Map([["c", base]]),
    });
    const mergedProject: CanvasProject & { revision: number } = {
        ...base,
        revision: 3,
        title: "本地标题",
        showImageInfo: false,
        updatedAt: "2026-12-28T05:10:00Z",
    };

    io.send.mockResolvedValueOnce({
        revision: 3,
        merged: true,
        repaired: true,
        project: mergedProject,
    });

    await drain();

    expect(io.get).not.toHaveBeenCalled();
    expect(pending.size).toBe(0);
    expect(ack.get("c")).toMatchObject({ revision: 3, showImageInfo: false, updatedAt: "2026-12-28T05:10:00Z" });
    expect(state.projects[0]).toMatchObject({ revision: 3, showImageInfo: false });
});

test("多批提交前批 merged/repaired 且尾批省略 project 时，自动回拉远端权威文档并保留并发本地编辑", async () => {
    const base = project();
    const nodes = Array.from({ length: 501 }, (_, i) => ({
        id: `n${i}`,
        type: "text" as const,
        title: `节点${i}`,
        position: { x: i * 10, y: 0 },
        width: 100,
        height: 60,
        metadata: { content: `正文${i}` },
    })) as CanvasProject["nodes"];
    const { state, ack, pending, drain } = fixture({
        projects: [{ ...base, nodes }],
        ack: new Map([["c", base]]),
    });

    const remoteAddedNode = {
        id: "remote-merged",
        type: "text" as const,
        title: "服务端合并节点",
        position: { x: 999, y: 0 },
        width: 120,
        height: 60,
        metadata: { content: "来自并发端" },
    } as CanvasProject["nodes"][number];

    io.send
        .mockResolvedValueOnce({
            revision: 2,
            merged: true,
            project: { ...base, revision: 2, nodes: [...nodes.slice(0, 500), remoteAddedNode] },
        })
        .mockResolvedValueOnce({
            revision: 3,
            updatedAt: "2026-12-28T05:20:00Z",
        });

    io.get.mockImplementationOnce(async () => {
        // 模拟回拉期间用户在本地修改标题
        state.projects = [{ ...state.projects[0]!, title: "回拉期间本地新标题" }];
        return {
            project: {
                ...base,
                revision: 3,
                updatedAt: "2026-12-28T05:20:00Z",
                nodes: [...nodes, remoteAddedNode],
            },
        };
    });

    await drain();

    expect(io.send).toHaveBeenCalledTimes(2);
    expect(io.get).toHaveBeenCalledTimes(1);
    expect(ack.get("c")?.revision).toBe(3);
    expect(ack.get("c")?.nodes.some((n) => n.id === "remote-merged")).toBe(true);
    expect(state.projects[0]?.title).toBe("回拉期间本地新标题");
    expect(state.projects[0]?.nodes.some((n) => n.id === "remote-merged")).toBe(true);
    expect(pending.has("c")).toBe(true);
});

test("replayed 响应省略 project 时主动回拉权威文档，不盲信本地发送副本", async () => {
    const base = project();
    const { state, ack, pending, drain } = fixture({
        projects: [{ ...base, title: "A" }],
        ack: new Map([["c", base]]),
    });

    io.send.mockResolvedValueOnce({
        revision: 4,
        replayed: true,
    });
    io.get.mockResolvedValueOnce({
        project: { ...base, revision: 4, title: "A", showImageInfo: false },
    });

    await drain();

    expect(io.get).toHaveBeenCalledWith("c");
    expect(pending.size).toBe(0);
    expect(ack.get("c")).toMatchObject({ revision: 4, showImageInfo: false });
    expect(state.projects[0]).toMatchObject({ revision: 4, showImageInfo: false });
});
