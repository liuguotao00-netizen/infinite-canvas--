import { beforeEach, describe, expect, it, vi } from "vitest";

const storageState = vi.hoisted(() => ({ memory: new Map<string, string>(), failSetKeys: new Set<string>() }));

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

import { mergeRemoteCanvasSnapshot, sameCanvasRecoveryContent, selectLatestCanvasProject } from "./hydrate";
import { canvasRecoveryStorageKey, listCanvasRecoveryBackups, storeUnverifiedCanvasRecovery } from "./recovery";
import { CONFIRMED_REMOTE_DELETIONS_KEY, persistConfirmedRemoteCanvasDeletion, removeConfirmedRemoteCanvasDeletion, verifyRemoteCanvasExistence } from "./remote-delete";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import type { CanvasRemotePort } from "@/features/canvas/services/ports/canvas-remote";

function project(id: string, title = `画布 ${id}`): CanvasProject {
    return {
        id,
        title,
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

function memoryStorage() {
    return {
        getItem: async (key: string) => storageState.memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            for (const fragment of storageState.failSetKeys) {
                if (key.includes(fragment)) throw new Error("磁盘写满");
            }
            storageState.memory.set(key, value);
        },
        removeItem: async (key: string) => {
            storageState.memory.delete(key);
        },
        keys: async () => [...storageState.memory.keys()],
    };
}

function remoteWithExists(exists: boolean | undefined | (() => never)): CanvasRemotePort {
    return {
        getCanvasSyncStatus: vi.fn(async () => {
            if (typeof exists === "function") return exists();
            return { revision: 1, exists, serverTime: "2026-12-21T00:00:00Z", leases: [] };
        }),
    } as unknown as CanvasRemotePort;
}

describe("画布快照归并与远删判定", () => {
    beforeEach(() => {
        storageState.memory.clear();
        storageState.failSetKeys.clear();
    });

    it("列表缺项不直接删除已确认项目，本地独有草稿保持 dirty", () => {
        const confirmed = project("p1", "云端");
        const draft = { ...project("p2", "本地草稿"), revision: 7 };
        const result = mergeRemoteCanvasSnapshot([confirmed, draft], [], new Set(["p1"]));
        expect(result.merged.map((item) => item.id)).toEqual(["p1", "p2"]);
        expect(result.dirtyProjects.map((item) => item.id)).toEqual(["p2"]);
        expect(result.missingAcknowledgedProjects.map((item) => item.id)).toEqual(["p1"]);
    });

    it("只有权威 exists=false 才算远删；exists=true/未知/异常均不足为证", async () => {
        expect(await verifyRemoteCanvasExistence(remoteWithExists(false), "p1")).toBe("deleted");
        expect(await verifyRemoteCanvasExistence(remoteWithExists(true), "p1")).toBe("exists");
        expect(await verifyRemoteCanvasExistence(remoteWithExists(undefined), "p1")).toBe("unverified");
        expect(await verifyRemoteCanvasExistence(remoteWithExists(() => { throw new Error("网络异常"); }), "p1")).toBe("unverified");
    });

    it("恢复副本保留最近三份并提供最新内容与原因索引", async () => {
        const storage = memoryStorage();
        for (const title of ["v1", "v2", "v3", "v4"]) {
            await storeUnverifiedCanvasRecovery(storage, "p1", { ...project("p1", title), nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "节点", position: { x: 0, y: 0 }, width: 10, height: 10 } as CanvasProject["nodes"][number]] }, 2, "conflict");
        }
        const records = JSON.parse(storageState.memory.get(canvasRecoveryStorageKey("p1")) || "[]") as Array<{ project: CanvasProject; reason?: string; cloudRevision?: number }>;
        expect(records).toHaveLength(3);
        expect(records.map((item) => item.project.title)).toEqual(["v2", "v3", "v4"]);
        expect(records[2]?.reason).toBe("conflict");
        expect(records[2]?.cloudRevision).toBe(2);
        const backups = await listCanvasRecoveryBackups(storage);
        expect(backups).toHaveLength(1);
        expect(backups[0]).toMatchObject({ projectId: "p1", title: "v4", nodeCount: 1, reason: "conflict", cloudRevision: 2 });
        expect(backups[0]?.project.title).toBe("v4");
    });

    it("恢复副本与清理意图分步落盘；恢复写失败时不写清理意图，撤销清理意图只移除目标项目", async () => {
        const storage = memoryStorage();
        const local = { ...project("p1", "本地最新"), revision: 3 };
        const savedAt = await storeUnverifiedCanvasRecovery(storage, "p1", local, 2, "remote_deleted");
        const marker = await persistConfirmedRemoteCanvasDeletion(storage, "p1", 2, savedAt);
        expect(marker.projectId).toBe("p1");
        const records = JSON.parse(storageState.memory.get(canvasRecoveryStorageKey("p1")) || "[]") as Array<{ project: CanvasProject; reason?: string }>;
        expect(records[0]?.project.title).toBe("本地最新");
        expect(records[0]?.reason).toBe("remote_deleted");
        expect(JSON.parse(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]")).toHaveLength(1);
        await removeConfirmedRemoteCanvasDeletion(storage, "p1");
        expect(JSON.parse(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY) || "[]")).toEqual([]);

        storageState.memory.clear();
        storageState.failSetKeys.add("canvas-unverified-recovery:p2");
        await expect(storeUnverifiedCanvasRecovery(storage, "p2", project("p2"), undefined, "remote_deleted")).rejects.toThrow("磁盘写满");
        expect(storageState.memory.get(CONFIRMED_REMOTE_DELETIONS_KEY)).toBeUndefined();
        expect(storageState.memory.get(canvasRecoveryStorageKey("p2"))).toBeUndefined();
    });

    it("恢复副本索引写失败后仍可枚举发现并可重试补齐索引", async () => {
        const storage = memoryStorage();
        const local = project("p1", "最新内容");
        storageState.failSetKeys.add("canvas-recovery-index");
        await expect(storeUnverifiedCanvasRecovery(storage, "p1", local, 2, "remote_deleted")).rejects.toThrow("磁盘写满");
        expect(storageState.memory.get(canvasRecoveryStorageKey("p1"))).toBeDefined();
        const discovered = await listCanvasRecoveryBackups(storage);
        expect(discovered.map((item) => item.title)).toEqual(["最新内容"]);

        storageState.failSetKeys.clear();
        await storeUnverifiedCanvasRecovery(storage, "p1", local, 2, "remote_deleted");
        expect(storageState.memory.get("mfncanvas:canvas-recovery-index")).toBeDefined();
        expect((await listCanvasRecoveryBackups(storage))[0]?.title).toBe("最新内容");
    });

    it("支持 setItems 的存储以单次事务原子写入恢复键与索引", async () => {
        const calls: Array<Array<[string, string]>> = [];
        const storage = {
            ...memoryStorage(),
            setItems: async (entries: Array<[string, string]>) => {
                calls.push(entries);
                for (const [key, value] of entries) storageState.memory.set(key, value);
            },
        };
        await storeUnverifiedCanvasRecovery(storage, "p1", project("p1", "原子恢复"), 2, "remote_deleted");
        expect(calls).toHaveLength(1);
        expect(calls[0]?.map(([key]) => key)).toEqual([canvasRecoveryStorageKey("p1"), "mfncanvas:canvas-recovery-index"]);
        expect((await listCanvasRecoveryBackups(storage))[0]?.title).toBe("原子恢复");
    });

    it("合并保留本地编辑与已删除语义，最新候选与恢复内容一致判定尊重 journal 与视口", () => {
        const baseline = project("p1", "A");
        const localEdited = { ...project("p1", "B"), updatedAt: "2026-12-20T00:00:00Z" };
        const remoteSame = { ...project("p1", "A"), updatedAt: "2026-12-21T00:00:00Z" };
        const preserved = mergeRemoteCanvasSnapshot([localEdited], [remoteSame], new Set(["p1"]), {
            acknowledgedBaselines: new Map([["p1", baseline]]),
        });
        expect(preserved.merged[0]?.title).toBe("B");
        expect(preserved.dirtyProjects.map((item) => item.id)).toEqual(["p1"]);
        const deletedDuringRequest = mergeRemoteCanvasSnapshot([], [project("p2", "远端")], new Set(["p2"]), {
            locallyDeletedIds: new Set(["p2"]),
        });
        expect(deletedDuringRequest.merged).toEqual([]);
        expect(deletedDuringRequest.acknowledgedRemote).toEqual([]);

        const pending = { baseline, localPrepared: { ...project("p1", "B"), updatedAt: "2026-12-20T00:00:00Z" } };
        expect(selectLatestCanvasProject(baseline, pending)?.title).toBe("B");
        expect(selectLatestCanvasProject(undefined, pending)).toBeUndefined();
        expect(sameCanvasRecoveryContent({ ...project("p1", "B"), viewport: { x: 1, y: 0, k: 1 } }, { ...project("p1", "B"), viewport: { x: 2, y: 0, k: 1 } })).toBe(false);
    });
});
