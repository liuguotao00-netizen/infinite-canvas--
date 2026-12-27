import assert from "node:assert/strict";
import { test } from "vitest";

import { canvasEditLeaseConflictNodeIds, loadCanvasTextMerger, projectCanvasJournalStagedProjection, rebaseCanvasLocalEdits, rebaseCanvasProjects } from "./merge";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

function project(partial: Partial<CanvasProject> & Pick<CanvasProject, "nodes">): CanvasProject {
    return {
        id: "canvas-1",
        title: "画布",
        createdAt: "2026-12-18T00:00:00Z",
        updatedAt: "2026-12-18T00:00:00Z",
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

test("rebase keeps local title edits on top of a newer remote revision", async () => {
    const textMerger = await loadCanvasTextMerger();
    const baseline = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "旧标题", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "hello" } }],
    });
    const remote = project({
        revision: 2,
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "旧标题", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "hello remote" } }],
    });
    const local = project({
        revision: 1,
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "本地标题", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "hello" } }],
    });
    const merged = rebaseCanvasLocalEdits(baseline, remote, local, textMerger);
    assert.equal(merged.revision, 2);
    assert.equal(merged.nodes[0]?.title, "本地标题");
    assert.equal(merged.nodes[0]?.metadata?.content, "hello remote");
});

test("merge.ts 提供 journal staged projection：远端 hash 变化时重放本地准备结果", async () => {
    const textMerger = await loadCanvasTextMerger();
    const rebaseSource = project({
        remoteContentHash: "hash-1",
        nodes: [
            {
                id: "n1",
                type: CanvasNodeType.Image,
                title: "图",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { status: "loading", taskId: "task-1", prompt: "本地 prompt" },
            },
        ],
    });
    const localPrepared = project({
        remoteContentHash: "hash-1",
        nodes: [
            {
                id: "n1",
                type: CanvasNodeType.Image,
                title: "图",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: {
                    status: "success",
                    taskId: "task-1",
                    content: "https://cdn.example/a.png",
                    assetId: "asset-1",
                    generationEffectKeys: ["task-1:n1"],
                    prompt: "本地 prompt",
                },
            },
        ],
    });
    const current = project({
        remoteContentHash: "hash-2",
        revision: 4,
        nodes: [
            {
                id: "n1",
                type: CanvasNodeType.Image,
                title: "图",
                position: { x: 0, y: 0 },
                width: 100,
                height: 100,
                metadata: { status: "loading", taskId: "task-1" },
            },
        ],
    });
    const projected = projectCanvasJournalStagedProjection({ rebaseSource, localPrepared }, current, textMerger);
    assert.ok(projected);
    assert.equal(projected.nodes[0]?.metadata?.content, "https://cdn.example/a.png");
    assert.equal(projected.nodes[0]?.metadata?.assetId, "asset-1");
    assert.deepEqual(projected.nodes[0]?.metadata?.generationEffectKeys, ["task-1:n1"]);
});

test("merge.ts 提供 canvasEditLeaseConflictNodeIds：从编辑证明提取节点 ID", () => {
    const ids = canvasEditLeaseConflictNodeIds([
        { nodeId: "n1", sessionId: "s1", token: "t1" },
        { nodeId: "n2", sessionId: "s1", token: "t2" },
    ]);
    assert.deepEqual(ids && [...ids].sort(), ["n1", "n2"]);
    assert.equal(canvasEditLeaseConflictNodeIds(undefined), undefined);
});
test("统一核心：本地编辑重放在字段冲突时保留本地、远端新增保留并跟随 remoteContentHash", async () => {
    const textMerger = await loadCanvasTextMerger();
    const baseline = project({
        revision: 1,
        title: "旧标题",
        remoteContentHash: "hash-old",
        nodes: [
            { id: "n1", type: CanvasNodeType.Text, title: "旧标题", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { prompt: "旧提示", content: "hello" } },
            { id: "deleted-by-remote", type: CanvasNodeType.Text, title: "远端已删", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "x" } },
        ],
    });
    const remote = project({
        revision: 3,
        title: "远端标题",
        remoteContentHash: "hash-new",
        nodes: [
            { id: "n1", type: CanvasNodeType.Text, title: "远端标题", position: { x: 40, y: 0 }, width: 100, height: 80, metadata: { prompt: "远端提示", content: "hello remote" } },
            { id: "remote-new", type: CanvasNodeType.Text, title: "远端新增", position: { x: 200, y: 0 }, width: 100, height: 80, metadata: { content: "new" } },
        ],
    });
    const local = project({
        revision: 1,
        title: "本地标题",
        remoteContentHash: "hash-old",
        nodes: [
            { id: "n1", type: CanvasNodeType.Text, title: "本地标题", position: { x: 0, y: 20 }, width: 100, height: 80, metadata: { prompt: "本地提示", content: "hello local" } },
            { id: "deleted-by-remote", type: CanvasNodeType.Text, title: "远端已删-本地编辑", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "y" } },
        ],
    });
    const merged = rebaseCanvasLocalEdits(baseline, remote, local, textMerger);
    assert.equal(merged.revision, 3);
    assert.equal(merged.remoteContentHash, "hash-new");
    assert.equal(merged.title, "本地标题");
    const n1 = merged.nodes.find((node) => node.id === "n1");
    assert.ok(n1?.title.includes("本地"));
    assert.equal(n1?.position.x, 40);
    assert.equal(n1?.position.y, 20);
    assert.ok(n1?.metadata?.content?.includes("hello remote"));
    assert.ok(n1?.metadata?.content?.includes("local"));
    assert.ok(merged.nodes.some((node) => node.id === "remote-new"));
    // 服务端已删除的节点不会因本地迟到编辑而复活。
    assert.equal(merged.nodes.some((node) => node.id === "deleted-by-remote"), false);
});

test("统一核心：文档合并按墓碑处理并发删除/重建并记录字段冲突", () => {
    const base = project({
        revision: 1,
        title: "旧标题",
        nodes: [
            { id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "a" } },
            { id: "n2", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "remove-me" } },
        ],
    });
    const durable = {
        state: {
            projects: [project({
                revision: 2,
                title: "远端标题",
                nodes: [
                    { id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 30, y: 0 }, width: 100, height: 80, metadata: { content: "a" } },
                    { id: "n2", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "remote-edit" } },
                ],
            })],
        },
        version: 0,
        storageRevision: 2,
        tombstones: { projects: {}, nodes: { "canvas-1": { n2: 2 } }, connections: {}, sessions: {}, messages: {} },
    };
    const local = project({
        revision: 1,
        title: "本地标题",
        nodes: [
            { id: "n1", type: CanvasNodeType.Image, title: "图", position: { x: 10, y: 0 }, width: 100, height: 80, metadata: { content: "a" } },
            // 本地删除 n2，而远端有并发修改：保留远端节点并记录冲突。
        ],
    });
    const { document, conflicts } = rebaseCanvasProjects({ document: durable as never, baseProjects: [base], localProjects: [local], baseRevision: 1 });
    const mergedProject = document.state.projects[0]!;
    // document 策略字段冲突保留 durable 并记录 conflict。
    assert.equal(mergedProject.title, "远端标题");
    assert.equal(mergedProject.nodes.find((node) => node.id === "n1")?.position.x, 30);
    assert.ok(mergedProject.nodes.some((node) => node.id === "n2"));
    assert.ok(conflicts.some((conflict) => conflict.kind === "node" && conflict.id === "n2"));
    assert.equal(conflicts.some((conflict) => conflict.kind === "project" && conflict.reason === "concurrent-update"), true);
    assert.equal(document.storageRevision, 3);
});
