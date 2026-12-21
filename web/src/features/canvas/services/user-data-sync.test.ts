import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { buildCanvasOperations, repairPendingCanvasMutationRequest } from "@/features/canvas/lib/canvas-operations";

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

test("journal repair fills missing set_field values and drops create_canvas duplicates", () => {
    const baseline = project({ title: "旧标题" });
    const prepared = project({ title: "新标题" });
    const repaired = repairPendingCanvasMutationRequest(
        {
            mutationId: "mut-1",
            operations: [
                { type: "create_canvas", id: "canvas-1", patch: { title: "新标题" } },
                { type: "set_field", field: "title", value: undefined as unknown as string, beforeValue: undefined as unknown as string },
            ],
        },
        baseline,
        prepared,
    );
    assert.deepEqual(
        repaired.operations.map((operation) => operation.type),
        ["create_canvas"],
    );

    const filled = repairPendingCanvasMutationRequest(
        {
            mutationId: "mut-2",
            operations: [{ type: "set_field", field: "title", value: undefined as unknown as string, beforeValue: undefined as unknown as string }],
        },
        baseline,
        prepared,
    );
    assert.equal(filled.operations[0]?.type, "set_field");
    if (filled.operations[0]?.type === "set_field") {
        assert.equal(filled.operations[0].value, "新标题");
        assert.equal(filled.operations[0].beforeValue, "旧标题");
    }
});

test("hydrate 合并保留本地较新画布并标记 dirty，本地独有项目一并同步", async () => {
    const localNewer = project({ id: "canvas-1", title: "本地新标题", updatedAt: "2026-12-19T00:00:00Z", revision: 4 });
    const remoteOlder = project({ id: "canvas-1", title: "远端旧标题", updatedAt: "2026-12-18T00:00:00Z", revision: 4 });
    const localOnly = project({ id: "canvas-local", updatedAt: "2026-12-19T00:00:00Z" });
    const { mergeRemoteCanvasSnapshot } = await import("@/features/canvas/services/sync/hydrate");
    const { merged, acknowledgedRemote, dirtyProjects } = mergeRemoteCanvasSnapshot([localNewer, localOnly], [remoteOlder, project({ id: "canvas-remote" })]);
    assert.deepEqual(merged.map((item) => item.id), ["canvas-1", "canvas-remote", "canvas-local"]);
    assert.equal(merged[0]?.title, "本地新标题");
    assert.equal(merged[0]?.revision, 4);
    assert.deepEqual(acknowledgedRemote.map((item) => item.id), ["canvas-1", "canvas-remote"]);
    assert.deepEqual(dirtyProjects.map((item) => item.id), ["canvas-1", "canvas-local"]);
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
    const { entries, repaired } = parsePendingCanvasMutationJournal(raw);
    assert.equal(repaired, true);
    assert.equal(entries[0]?.request.operations[0]?.type, "set_field");
    if (entries[0]?.request.operations[0]?.type === "set_field") assert.equal(entries[0].request.operations[0].value, "新标题");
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

test("损坏 journal 隔离备份后重置为空，并只保留最近三份备份", async () => {
    const {
        CANVAS_MUTATION_JOURNAL_BACKUP_KEY,
        CANVAS_MUTATION_JOURNAL_KEY,
        quarantineCorruptCanvasMutationJournal,
    } = await import("@/features/canvas/services/sync/mutations");
    const memory = new Map<string, string>();
    const storage = {
        getItem: async (key: string) => memory.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            memory.set(key, value);
        },
        removeItem: async (key: string) => {
            memory.delete(key);
        },
    };
    for (const raw of ["{oops-1", "{oops-2", "{oops-3", "{oops-4"]) {
        await quarantineCorruptCanvasMutationJournal(storage, raw, new SyntaxError(`bad ${raw}`));
    }
    assert.equal(memory.get(CANVAS_MUTATION_JOURNAL_KEY), "[]");
    const backups = JSON.parse(memory.get(CANVAS_MUTATION_JOURNAL_BACKUP_KEY) || "[]") as Array<{ raw: string; error?: string; savedAt: string }>;
    assert.equal(backups.length, 3);
    assert.deepEqual(backups.map((item) => item.raw), ["{oops-2", "{oops-3", "{oops-4"]);
    assert.equal(backups[2]?.error, "bad {oops-4");
    assert.equal(typeof backups[2]?.savedAt, "string");
});

test("画布版本冲突统一使用 canvas_revision_conflict 文案与重试判定", async () => {
    const { ApiError } = await import("@/shared/api/client");
    const { canReconcileCanvasRejection, formatCanvasSyncError, isRetryableRemoteSyncError } = await import("@/features/canvas/services/sync/retry");
    const conflict = new ApiError("revision conflict", 409, "canvas_revision_conflict");
    assert.equal(formatCanvasSyncError(conflict), "画布正在更新，将自动重放保存");
    assert.equal(canReconcileCanvasRejection(conflict), true);
    assert.equal(isRetryableRemoteSyncError(conflict), true);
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
