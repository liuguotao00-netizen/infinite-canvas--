import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { buildCanvasOperations, validateCanvasMutationRequest } from "@/features/canvas/lib/canvas-operations";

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
