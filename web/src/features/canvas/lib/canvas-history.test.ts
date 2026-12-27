import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { applyCanvasHistoryPatch, createCanvasHistoryPatch, createIncrementalCanvasHistory } from "./canvas-history";

function historySnapshotHasKey(stack: ReturnType<typeof createIncrementalCanvasHistory>, key: string) {
    return JSON.stringify(stack.snapshot()).includes(key);
}

function project(partial: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "c1",
        title: "画布",
        revision: 2,
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        nodes: [
            { id: "n1", type: CanvasNodeType.Text, title: "原", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "hello", prompt: "p" } },
            { id: "n2", type: CanvasNodeType.Image, title: "图", position: { x: 200, y: 0 }, width: 100, height: 100, metadata: { status: "loading", taskId: "task-1", clientTaskId: "client-1", content: "a", storageKey: "resource:r1" } },
        ],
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

test("增量补丁只保存修改字段，撤销按后值、重做按前值并保留最新文档上的无关远端修改", () => {
    const base = project();
    const changed = project({
        nodes: base.nodes.map((node) => (node.id === "n1" ? { ...node, title: "本地标题", metadata: { ...node.metadata, content: "local text" } } : node)),
    });
    const patch = createCanvasHistoryPatch(base, changed);
    assert.equal(patch.nodes.length, 1);
    assert.equal(patch.nodes[0]?.beforePresent, true);
    assert.equal(patch.nodes[0]?.afterPresent, true);
    assert.equal(patch.nodes[0]?.before, undefined);
    const paths = patch.nodes[0]?.fields?.map((field) => field.path).sort();
    assert.deepEqual(paths, ["metadata.content", "title"]);

    // 远端修改其他节点后，再撤销本地标题/正文只改变自己的字段。
    const latest = {
        ...changed,
        nodes: changed.nodes.map((node) => (node.id === "n2" ? { ...node, position: { x: 320, y: 0 }, metadata: { ...node.metadata, content: "remote" } } : node)),
    };
    const undone = applyCanvasHistoryPatch(latest, patch, "undo");
    assert.equal(undone.ok, true);
    if (undone.ok) {
        assert.equal(undone.project.nodes[0]?.title, "原");
        assert.equal(undone.project.nodes[0]?.metadata?.content, "hello");
        assert.equal(undone.project.nodes[1]?.position.x, 320);
        assert.equal(undone.project.nodes[1]?.metadata?.content, "remote");
    }
    assert.equal(undone.ok, true);
    if (undone.ok) {
        const redone = applyCanvasHistoryPatch(undone.project, patch, "redo");
        assert.equal(redone.ok, true);
        if (redone.ok) {
            assert.equal(redone.project.nodes[0]?.title, "本地标题");
            assert.equal(redone.project.nodes[0]?.metadata?.content, "local text");
            assert.equal(redone.project.nodes[1]?.position.x, 320);
        }
    }
});

test("同字段冲突整组停止且保留栈指针，任务占用/新依赖阻止删除类撤销", () => {
    const base = project();
    const changed = project({ nodes: base.nodes.map((node) => (node.id === "n1" ? { ...node, title: "本地" } : node)) });
    const patch = createCanvasHistoryPatch(base, changed);
    const conflictDoc = project({ nodes: changed.nodes.map((node) => (node.id === "n1" ? { ...node, title: "远端也改了" } : node)) });
    const conflict = applyCanvasHistoryPatch(conflictDoc, patch, "undo");
    assert.equal(conflict.ok, false);

    const stack = createIncrementalCanvasHistory();
    stack.push(patch);
    assert.equal(stack.peekUndo(), patch);
    assert.equal(stack.peekRedo(), undefined);
    assert.equal(stack.commitUndo(), patch);
    assert.equal(stack.peekUndo(), undefined);
    assert.equal(stack.peekRedo(), patch);
    assert.equal(stack.commitRedo(), patch);

    // 任务运行中的节点不能被撤销/重做触碰。
    const taskBase = project();
    const taskChanged = project({ nodes: taskBase.nodes.map((node) => (node.id === "n2" ? { ...node, position: { x: 300, y: 0 } } : node)) });
    const taskPatch = createCanvasHistoryPatch(taskBase, taskChanged);
    const activeTask = applyCanvasHistoryPatch(taskChanged, taskPatch, "undo", { activeTaskNodeIds: new Set(["n2"]) });
    assert.equal(activeTask.ok, false);

    // 新增节点被其他连线/节点引用后，撤销创建整组停止。
    const before = project({ nodes: [] });
    const after = project({
        nodes: [{ id: "new-1", type: CanvasNodeType.Image, title: "新", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "a", storageKey: "resource:r1" } }],
    });
    const createPatch = createCanvasHistoryPatch(before, after);
    const withDependency = project({
        nodes: [...after.nodes, { id: "other", type: CanvasNodeType.Text, title: "x", position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { references: ["new-1"] } }],
    });
    const blocked = applyCanvasHistoryPatch(withDependency, createPatch, "undo");
    assert.equal(blocked.ok, false);
});

test("新增/删除保存实体与顺序锚点，最多 50 个动作组，连续文本分组合并", () => {
    const stack = createIncrementalCanvasHistory();
    for (let i = 0; i < 55; i += 1) {
        const before = project();
        const after = project({ nodes: before.nodes.map((node) => (node.id === "n1" ? { ...node, title: `t${i + 1}` } : node)) });
        stack.push(createCanvasHistoryPatch(before, after));
    }
    assert.equal(stack.snapshot().past.length, 50);
    // 超上限只淘汰最旧动作，其独占资源键不再出现在历史快照中。
    const resourceAfter = project({
        nodes: [{ id: "media", type: CanvasNodeType.Image, title: "媒体", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "https://cdn.example/m.png", storageKey: "image:u1:old-limit" } }],
    });
    const bounded = createIncrementalCanvasHistory(2);
    const base = project({ nodes: [] });
    bounded.push(createCanvasHistoryPatch(project({ nodes: [] }), resourceAfter));
    const bg1 = project({ nodes: [], backgroundMode: "dots" });
    bounded.push(createCanvasHistoryPatch(base, bg1));
    bounded.push(createCanvasHistoryPatch(bg1, project({ nodes: [], backgroundMode: "blank" })));
    assert.equal(historySnapshotHasKey(bounded, "image:u1:old-limit"), false);

    const before = project();
    const after = project({ nodes: before.nodes.map((node) => (node.id === "n1" ? { ...node, title: "A" } : node)) });
    const first = createCanvasHistoryPatch(before, after, { groupKey: "n1:title" });
    const third = project({ nodes: after.nodes.map((node) => (node.id === "n1" ? { ...node, title: "AB" } : node)) });
    const second = createCanvasHistoryPatch(after, third, { groupKey: "n1:title" });
    stack.reset();
    stack.push(first, { mergeGroupKey: "n1:title" });
    stack.push(second, { mergeGroupKey: "n1:title" });
    assert.equal(stack.snapshot().past.length, 1);
    const merged = stack.snapshot().past[0]!;
    assert.equal(merged.nodes[0]?.fields?.find((field) => field.path === "title")?.before.value, "原");
    assert.equal(merged.nodes[0]?.fields?.find((field) => field.path === "title")?.after.value, "AB");

    const created = project({ nodes: [...before.nodes, { id: "n3", type: CanvasNodeType.Text, title: "新", position: { x: 10, y: 0 }, width: 50, height: 50, metadata: { content: "c" } }] });
    const createPatch = createCanvasHistoryPatch(before, created);
    const createChange = createPatch.nodes.find((change) => change.id === "n3");
    assert.equal(createChange?.beforePresent, false);
    assert.equal(createChange?.afterPresent, true);
    assert.equal(createChange?.afterAnchor?.prevId, "n2");
    const deleted = applyCanvasHistoryPatch(created, createPatch, "undo");
    assert.equal(deleted.ok, true);
    if (deleted.ok) {
        assert.deepEqual(deleted.project.nodes.map((node) => node.id), ["n1", "n2"]);
        const restored = applyCanvasHistoryPatch(deleted.project, createPatch, "redo");
        assert.equal(restored.ok, true);
        if (restored.ok) assert.deepEqual(restored.project.nodes.map((node) => node.id), ["n1", "n2", "n3"]);
    }
});

test("替换图片再撤销保留旧媒体历史，清空未来栈与连续输入抵消正确回收资源键", () => {
    const before = project({ nodes: [{ id: "img", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "https://cdn.example/a.png", storageKey: "image:u1:a" } }] });
    const replaced = project({ nodes: [{ ...before.nodes[0]!, metadata: { ...before.nodes[0]!.metadata, content: "https://cdn.example/b.png", storageKey: "image:u1:b" } }] });
    const replacePatch = createCanvasHistoryPatch(before, replaced);
    const stack = createIncrementalCanvasHistory();
    stack.push(replacePatch);
    stack.commitUndo();
    // 撤销后旧图在当前节点、新图在未来栈，历史快照同时受保护。
    assert.equal(historySnapshotHasKey(stack, "image:u1:a"), true);
    assert.equal(historySnapshotHasKey(stack, "image:u1:b"), true);
    // 清空未来栈后新图不再受历史保护。
    const retitled = project({ nodes: before.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, composerContent: "新提示词" } })) });
    stack.push(createCanvasHistoryPatch(before, retitled));
    assert.equal(stack.snapshot().future.length, 0);
    assert.equal(historySnapshotHasKey(stack, "image:u1:b"), false);

    // 连续输入被完全抵消（贴回到原值）也必须清空未来栈。
    const stack2 = createIncrementalCanvasHistory();
    const first = createCanvasHistoryPatch(before, project({ nodes: before.nodes.map((node) => ({ ...node, title: "临时" })) }));
    stack2.push(first);
    stack2.commitUndo();
    assert.equal(stack2.snapshot().future.length, 1);
    const typeA = createCanvasHistoryPatch(before, project({ nodes: before.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, content: "x" } })) }), { groupKey: "img:content" });
    const typeBack = createCanvasHistoryPatch(
        project({ nodes: before.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, content: "x" } })) }),
        before,
        { groupKey: "img:content" },
    );
    stack2.push(typeA, { mergeGroupKey: "img:content" });
    stack2.push(typeBack, { mergeGroupKey: "img:content" });
    assert.equal(stack2.snapshot().past.length, 0);
    assert.equal(stack2.snapshot().future.length, 0);
});

test("removing 场景优先检查实时节点任务状态，实时运行中阻断撤销", () => {
    const before = project({ nodes: [] });
    const createdIdle = project({
        nodes: [{ id: "gen-1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "idle" } }],
    });
    const createPatch = createCanvasHistoryPatch(before, createdIdle);
    // 历史快照里的节点状态是 idle，但当前画布中的实时节点已进入 loading
    const liveRunning = project({
        nodes: [{ ...createdIdle.nodes[0]!, metadata: { status: "loading" } }],
    });
    const result = applyCanvasHistoryPatch(liveRunning, createPatch, "undo");
    assert.equal(result.ok, false);
    if (!result.ok) assert.match(result.conflict, /任务正在运行/);
});
