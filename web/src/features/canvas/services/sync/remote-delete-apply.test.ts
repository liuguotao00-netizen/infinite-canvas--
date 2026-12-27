import { describe, expect, test, vi } from "vitest";
import type { StateStorage } from "zustand/middleware";

import type { CanvasProject } from "@/shared/types/canvas";
import type { CanvasStatePort } from "@/shared/types/state-ports";
import type { PendingCanvasMutation } from "./mutations";
import { canvasRecoveryStorageKey, listCanvasRecoveryBackups, storeUnverifiedCanvasRecovery } from "./recovery";
import { applyConfirmedRemoteCanvasDeletion, completeConfirmedRemoteCanvasDeletion } from "./remote-delete-apply";
import { CONFIRMED_REMOTE_DELETIONS_KEY, loadConfirmedRemoteCanvasDeletions, type ConfirmedRemoteCanvasDeletion } from "./remote-delete";

function makeProject(id: string, title: string, revision = 2): CanvasProject {
    return {
        id,
        title,
        revision,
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

function createMemoryStorage(hooks?: {
    beforeSet?: (key: string, value: string) => void;
    failKeys?: Set<string>;
}) {
    const data = new Map<string, string>();
    const storage: StateStorage & { keys: () => Promise<string[]> } = {
        getItem: async (key) => data.get(key) ?? null,
        setItem: async (key, value) => {
            if (hooks?.failKeys?.has(key)) throw new Error("IDB 写入失败");
            hooks?.beforeSet?.(key, value);
            data.set(key, value);
        },
        removeItem: async (key) => {
            data.delete(key);
        },
        keys: async () => [...data.keys()],
    };
    return { data, storage };
}

function makeDeps(initialProjects: CanvasProject[], overrides?: {
    persistJournal?: () => Promise<void>;
    persistBaselines?: () => Promise<void>;
}) {
    let projects = [...initialProjects];
    const pendingCanvasMutations = new Map<string, PendingCanvasMutation>();
    const acknowledgedProjects = new Map<string, CanvasProject>();
    const confirmedRemoteDeletions = new Map<string, ConfirmedRemoteCanvasDeletion>();
    const verifiedProjects = new Set<string>();
    const deferredCanvasRefreshes = new Map<string, number>();
    const saveStatuses: Array<{ id: string; status: string; detail?: string }> = [];
    const deps = {
        ports: {
            canvas: {
                getProjects: () => projects,
                setProjects: (next: CanvasProject[]) => { projects = next; },
                updateProjects: (updater: (items: CanvasProject[]) => CanvasProject[]) => { projects = updater(projects); },
                setSaveStatus: (id: string, status: string, detail?: string) => { saveStatuses.push({ id, status, detail }); },
                subscribe: () => () => undefined,
                flushPersistence: vi.fn(async () => undefined),
                withPersistenceLock: async <T,>(fn: () => Promise<T>) => fn(),
            } as unknown as CanvasStatePort,
        },
        pendingCanvasMutations,
        acknowledgedProjects,
        confirmedRemoteDeletions,
        verifiedProjects,
        deferredCanvasRefreshes,
        persistPendingCanvasMutationJournal: vi.fn(overrides?.persistJournal ?? (async () => undefined)),
        persistConfirmedCanvasBaselines: vi.fn(overrides?.persistBaselines ?? (async () => undefined)),
        setSaveStatus: (id: string, status: string, detail?: string) => { saveStatuses.push({ id, status, detail }); },
        releaseCanvasLeases: vi.fn(),
    };
    return { deps, getProjects: () => projects, setProjects: (next: CanvasProject[]) => { projects = next; }, saveStatuses };
}

describe("remote-delete-apply & recovery 一致性修复 (W5-05)", () => {
    test("requireBaseline=true 兼容 pendingCanvasMutations 中的 baseline，不再误判 unverified", async () => {
        const local = makeProject("c-1", "本地修改");
        const baseline = makeProject("c-1", "云端基线", 2);
        const { deps, getProjects } = makeDeps([local]);
        deps.pendingCanvasMutations.set("c-1", {
            projectId: "c-1",
            request: { mutationId: "m-1", baseRevision: 2, operations: [] },
            baseline,
            prepared: local,
            localPrepared: local,
            createdAt: "2026-12-21T00:00:00Z",
        });
        const { storage } = createMemoryStorage();
        const result = await applyConfirmedRemoteCanvasDeletion(deps, {
            projectId: "c-1", cloudRevision: 2, scope: "u1", assertSession: () => undefined, storage,
        });
        expect(result.status).toBe("confirmed_deleted");
        expect(getProjects()).toHaveLength(0);
    });

    test("IDB 落盘 journal/baselines 失败时原子回滚内存 Map，避免项目滞留却永久跳过同步", async () => {
        const local = makeProject("c-2", "草稿");
        const { deps, getProjects } = makeDeps([local], {
            persistBaselines: async () => { throw new Error("IndexedDB 配额不足"); },
        });
        deps.acknowledgedProjects.set("c-2", makeProject("c-2", "基线"));
        deps.pendingCanvasMutations.set("c-2", {
            projectId: "c-2",
            request: { mutationId: "m-2", baseRevision: 2, operations: [] },
            baseline: makeProject("c-2", "基线"),
            prepared: local,
            localPrepared: local,
            createdAt: "2026-12-21T00:00:00Z",
        });
        const { storage } = createMemoryStorage();
        await expect(applyConfirmedRemoteCanvasDeletion(deps, {
            projectId: "c-2", cloudRevision: 2, scope: "u1", assertSession: () => undefined, storage,
        })).rejects.toThrow("IndexedDB 配额不足");
        expect(getProjects()).toHaveLength(1);
        expect(deps.confirmedRemoteDeletions.has("c-2")).toBe(false);
        expect(deps.acknowledgedProjects.has("c-2")).toBe(true);
        expect(deps.pendingCanvasMutations.has("c-2")).toBe(true);
    });

    test("写入清理意图后出现新编辑 C：刷新 C 到恢复副本并撤销清理意图；重启收尾遇新编辑 C 绝不覆盖删除", async () => {
        const initial = makeProject("c-3", "版本 B");
        const edited = makeProject("c-3", "新编辑 C");
        const { deps, getProjects, setProjects } = makeDeps([initial]);
        deps.acknowledgedProjects.set("c-3", makeProject("c-3", "基线 A"));
        let editedDuringMarker = false;
        const { storage } = createMemoryStorage({
            beforeSet: (key) => {
                if (key === CONFIRMED_REMOTE_DELETIONS_KEY && !editedDuringMarker) {
                    editedDuringMarker = true;
                    setProjects([edited]);
                }
            },
        });
        const first = await applyConfirmedRemoteCanvasDeletion(deps, {
            projectId: "c-3", cloudRevision: 2, scope: "u1", assertSession: () => undefined, storage,
        });
        expect(first.status).toBe("conflict");
        expect(getProjects()[0]?.title).toBe("新编辑 C");
        // 最新编辑 C 已写入恢复副本且清理意图已撤销
        const backups = await listCanvasRecoveryBackups(storage);
        expect(backups[0]?.title).toBe("新编辑 C");
        expect(await loadConfirmedRemoteCanvasDeletions(storage)).toHaveLength(0);

        // 模拟撤销失败遗留旧清理意图 + 旧备份 B，重启后本地为新编辑 C：completeConfirmedRemoteCanvasDeletion 必须返回 conflict 并保留 C
        const { storage: restartStorage } = createMemoryStorage();
        await storeUnverifiedCanvasRecovery(restartStorage, "c-4", makeProject("c-4", "旧备份 B"), 2, "remote_deleted");
        const restartHarness = makeDeps([makeProject("c-4", "新编辑 C")]);
        const restartResult = await completeConfirmedRemoteCanvasDeletion(restartHarness.deps, {
            projectId: "c-4", cloudRevision: 2, scope: "u1", assertSession: () => undefined, storage: restartStorage,
        });
        expect(restartResult.status).toBe("conflict");
        expect(restartHarness.getProjects()[0]?.title).toBe("新编辑 C");
        const restartBackups = await listCanvasRecoveryBackups(restartStorage);
        expect(restartBackups[0]?.title).toBe("新编辑 C");
    });

    test("listCanvasRecoveryBackups 单条恢复副本 JSON 损坏时跳过坏记录，不中断其余副本读取", async () => {
        const { data, storage } = createMemoryStorage();
        await storeUnverifiedCanvasRecovery(storage, "good-1", makeProject("good-1", "正常画布"), 3, "remote_deleted");
        data.set(canvasRecoveryStorageKey("broken-1"), "{invalid json");
        const backups = await listCanvasRecoveryBackups(storage);
        expect(backups.map((item) => item.projectId)).toEqual(["good-1"]);
    });
});
