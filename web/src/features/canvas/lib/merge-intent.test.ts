import assert from "node:assert/strict";
import { test } from "vitest";

import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { applyCanvasHistoryPatch, createCanvasHistoryPatch } from "./canvas-history";
import { loadCanvasTextMerger, rebaseCanvasLocalEdits, rebaseCanvasProjects } from "./merge";
import { classifyMutationField, intentKindForField, resolveFieldConflictPolicy } from "./mutation-intent";

function project(partial: Partial<CanvasProject> & Pick<CanvasProject, "nodes">): CanvasProject {
    return {
        id: "canvas-1",
        title: "画布",
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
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

test("字段意图分类与 ConflictPolicy 明确区分布局、文案、版本与锁定", () => {
    assert.equal(classifyMutationField("position.x"), "layout");
    assert.equal(classifyMutationField("width"), "layout");
    assert.equal(classifyMutationField("title"), "text");
    assert.equal(classifyMutationField("metadata.prompt"), "text");
    assert.equal(classifyMutationField("metadata.generationSpec"), "generation");
    assert.equal(classifyMutationField("metadata.currentMediaVersionId"), "selection");
    assert.equal(classifyMutationField("metadata.storageKey"), "selection");
    assert.equal(classifyMutationField("metadata.locked"), "lock");
    assert.equal(intentKindForField("metadata.locked"), "lock");
    assert.equal(intentKindForField("metadata.currentMediaVersionId"), "version-switch");
    const selection = resolveFieldConflictPolicy("metadata.currentMediaVersionId", { policy: "document", preference: "durable" });
    assert.deepEqual(selection, { fieldClass: "selection", strategy: "conflict", requiresConflict: true, winner: "durable", intent: "version-switch" });
    const text = resolveFieldConflictPolicy("metadata.prompt", { policy: "local-edits", preference: "local" });
    assert.equal(text.strategy, "merge-text");
    assert.equal(text.requiresConflict, true);
    const layout = resolveFieldConflictPolicy("position", { policy: "local-edits", preference: "local" });
    assert.equal(layout.strategy, "independent-field");
});

test("布局移动与远端文案修改独立合并，互不覆盖", async () => {
    const textMerger = await loadCanvasTextMerger();
    const base = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { prompt: "旧提示", content: "a" } }],
    });
    const remote = project({
        revision: 2,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { prompt: "远端提示", content: "a" } }],
    });
    const local = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 10, y: 20 }, width: 100, height: 100, metadata: { prompt: "旧提示", content: "a" } }],
    });
    const merged = rebaseCanvasLocalEdits(base, remote, local, textMerger);
    assert.equal(merged.nodes[0]?.position.x, 10);
    assert.equal(merged.nodes[0]?.position.y, 20);
    assert.equal(merged.nodes[0]?.metadata?.prompt, "远端提示");
});

test("切版本与换源冲突记录字段类别与意图，不静默覆盖并保留双方候选版本", async () => {
    const textMerger = await loadCanvasTextMerger();
    const base = project({
        revision: 1,
        nodes: [
            {
                id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100,
                metadata: {
                    content: "https://cdn.example/a.png", storageKey: "resource:a", currentMediaVersionId: "v1",
                    mediaVersions: [{ id: "v1", number: 1, source: "generate", createdAt: "2026-01-01T00:00:00Z", media: { content: "https://cdn.example/a.png", storageKey: "resource:a" } }],
                },
            },
        ],
    });
    const remote = project({
        revision: 2,
        nodes: [
            {
                id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100,
                metadata: {
                    content: "https://cdn.example/b.png", storageKey: "resource:b", currentMediaVersionId: "v2",
                    mediaVersions: [
                        { id: "v1", number: 1, source: "generate", createdAt: "2026-01-01T00:00:00Z", media: { content: "https://cdn.example/a.png", storageKey: "resource:a" } },
                        { id: "v2", number: 2, source: "generate", createdAt: "2026-01-02T00:00:00Z", media: { content: "https://cdn.example/b.png", storageKey: "resource:b" } },
                    ],
                },
            },
        ],
    });
    const local = project({
        revision: 1,
        nodes: [
            {
                id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100,
                metadata: {
                    content: "https://cdn.example/c.png", storageKey: "resource:c", currentMediaVersionId: "v3",
                    mediaVersions: [
                        { id: "v1", number: 1, source: "generate", createdAt: "2026-01-01T00:00:00Z", media: { content: "https://cdn.example/a.png", storageKey: "resource:a" } },
                        { id: "v3", number: 3, source: "generate", createdAt: "2026-01-03T00:00:00Z", media: { content: "https://cdn.example/c.png", storageKey: "resource:c" } },
                    ],
                },
            },
        ],
    });
    const durable = { state: { projects: [remote] }, version: 0, storageRevision: 2, tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} } };
    const { document, conflicts } = rebaseCanvasProjects({ document: durable as never, baseProjects: [base], localProjects: [local], baseRevision: 1 });
    const merged = document.state.projects[0]!.nodes[0]!;
    // 版本列表双方新增均保留；当前选择指针冲突由 document 策略保留远端并记录具体字段。
    assert.deepEqual(merged.metadata?.mediaVersions?.map((item) => item.id).sort(), ["v1", "v2", "v3"]);
    assert.equal(merged.metadata?.currentMediaVersionId, "v2");
    const fieldConflict = conflicts.find((item) => item.kind === "node" && item.id === "n1");
    assert.ok(fieldConflict);
    assert.equal(fieldConflict.reason, "concurrent-update");
    assert.ok(fieldConflict.fields?.includes("metadata.content") || fieldConflict.fields?.includes("metadata.storageKey") || fieldConflict.fields?.includes("metadata.currentMediaVersionId"));
    assert.equal(fieldConflict.fieldClass, "selection");
    assert.equal(fieldConflict.intent, "version-switch");
    // local-edits 策略保留本地选择同时仍记录冲突。
    const localMerged = rebaseCanvasLocalEdits(base, remote, local, textMerger);
    assert.equal(localMerged.nodes[0]?.metadata?.currentMediaVersionId, "v3");
});

test("锁定与删除/解锁冲突：受保护节点保留并记录锁定字段冲突", () => {
    const base = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { locked: true, content: "a" } }],
    });
    const remote = project({
        revision: 2,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { locked: false, content: "a" } }],
    });
    const local = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { content: "a" } }],
    });
    const durable = { state: { projects: [remote] }, version: 0, storageRevision: 2, tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} } };
    const { document, conflicts } = rebaseCanvasProjects({ document: durable as never, baseProjects: [base], localProjects: [local], baseRevision: 1 });
    const fieldConflict = conflicts.find((item) => item.kind === "node" && item.id === "n1");
    assert.ok(fieldConflict?.fields?.includes("metadata.locked"));
    assert.equal(fieldConflict?.fieldClass, "lock");
    assert.equal(document.state.projects[0]!.nodes[0]?.metadata?.locked, false);

    // 本地删除节点、远端刚锁定：保留节点并记录删除冲突。
    const deleteBase = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { locked: false, content: "a" } }],
    });
    const deleteRemote = project({
        revision: 2,
        nodes: [{ id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { locked: true, content: "a" } }],
    });
    const deleteLocal = project({ revision: 1, nodes: [] });
    const deleted = rebaseCanvasProjects({
        document: { state: { projects: [deleteRemote] }, version: 0, storageRevision: 2, tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} } } as never,
        baseProjects: [deleteBase],
        localProjects: [deleteLocal],
        baseRevision: 1,
    });
    assert.ok(deleted.document.state.projects[0]!.nodes.some((node) => node.id === "n1"));
    assert.ok(deleted.conflicts.some((item) => item.kind === "node" && item.id === "n1"));
});

test("撤销/重做只逆转本操作触及的字段，外部无关修改保留且同字段冲突整组失败", () => {
    const before = project({
        revision: 1,
        nodes: [
            { id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { prompt: "旧", size: "auto" } },
            { id: "n2", type: CanvasNodeType.Text, title: "文本", position: { x: 200, y: 0 }, width: 100, height: 80, metadata: { content: "正文" } },
        ],
    });
    const after = project({
        revision: 1,
        nodes: [
            { id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 12, y: 24 }, width: 140, height: 100, metadata: { prompt: "新", size: "auto" } },
            { id: "n2", type: CanvasNodeType.Text, title: "文本", position: { x: 200, y: 0 }, width: 100, height: 80, metadata: { content: "正文" } },
        ],
    });
    const patch = createCanvasHistoryPatch(before, after);
    assert.deepEqual(patch.nodes[0]?.fields?.map((field) => field.path).sort(), ["metadata.prompt", "position.x", "position.y", "width"]);
    // 生成 patch 后，另一处修改了无关字段（n1 的 metadata.size 与 n2 的位置）以及 n1 新增外部字段。
    const current = structuredClone(after);
    current.nodes[0]!.metadata = { ...current.nodes[0]!.metadata, size: "1024x1024", external: "keep" } as typeof current.nodes[number]["metadata"] & { external: string };
    current.nodes[1]!.position = { x: 260, y: 40 };
    const undone = applyCanvasHistoryPatch(current, patch, "undo");
    assert.equal(undone.ok, true);
    if (undone.ok) {
        const n1 = undone.project.nodes.find((node) => node.id === "n1")!;
        const n2 = undone.project.nodes.find((node) => node.id === "n2")!;
        assert.deepEqual(n1.position, { x: 0, y: 0 });
        assert.equal(n1.width, 100);
        assert.equal(n1.metadata?.prompt, "旧");
        assert.equal(n1.metadata?.size, "1024x1024");
        assert.equal((n1.metadata as { external?: string } | undefined)?.external, "keep");
        assert.deepEqual(n2.position, { x: 260, y: 40 });
    }
    // 同字段被外部再次修改：整组撤销失败，不产生半套逆操作。
    const conflictCurrent = structuredClone(after);
    conflictCurrent.nodes[0]!.position = { x: 99, y: 99 };
    const blocked = applyCanvasHistoryPatch(conflictCurrent, patch, "undo");
    assert.equal(blocked.ok, false);
    if (!blocked.ok) assert.ok(blocked.conflict.includes("同字段"));
});
