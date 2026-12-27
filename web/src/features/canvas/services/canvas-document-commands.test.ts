import assert from "node:assert/strict";
import { test } from "vitest";

import type { CanvasProject } from "@/shared/types/canvas";
import type { CanvasMediaBindResult } from "./canvas-media-assets";
import { createCanvasDocumentCommands, subscribeCanvasDocumentChanges } from "./canvas-document-commands";
import type { CanvasDocumentChange } from "@/features/canvas/lib/canvas-change-origin";
import { runWithCanvasChangeOrigin } from "./canvas-change-context";

function project(id: string, title = "画布"): CanvasProject {
    return {
        id,
        title,
        revision: 3,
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

test("单动作一次发布并携带动作 ID/会话/基线与实际改动路径，文档写入边界自动绑定媒体", () => {
    let store = project("c1");
    const mediaCalls: Array<{ source: string; allowRegister?: boolean }> = [];
    const media = {
        bindNodes: (input: { nodes: CanvasProject["nodes"]; source: string; allowRegister?: boolean }) => {
            mediaCalls.push({ source: input.source, allowRegister: input.allowRegister });
            const nodes = input.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, assetId: node.id === "n1" ? "asset-bound" : node.metadata?.assetId } }));
            return {
                nodes,
                changedNodeIds: input.nodes.filter((node) => node.id === "n1").map((node) => node.id),
                registeredAssetIds: ["asset-bound"],
                pendingVerificationIds: [],
                pendingVerificationNodeIds: [],
                pendingMaterializationNodeIds: [],
                blocked: [],
            } satisfies CanvasMediaBindResult;
        },
    } as never;
    const commands = createCanvasDocumentCommands({
        readProject: (id) => (store.id === id ? store : undefined),
        writeProject: (_id, patch) => {
            store = { ...store, ...patch };
        },
        mediaAssets: media,
        sessionId: () => "session-1",
        newActionId: () => "action-1",
    });
    const changes: CanvasDocumentChange[] = [];
    const unsubscribe = subscribeCanvasDocumentChanges("c1", (change) => changes.push(change));
    const node = { id: "n1", type: "image", title: "新节点", position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { storageKey: "resource:r1", content: "/api/resources/r1/file" } } as CanvasProject["nodes"][number];
    const result = commands.commitNodes("c1", [node]);
    assert.ok(result);
    assert.equal(changes.length, 1);
    assert.equal(changes[0]?.actionId, "action-1");
    assert.equal(changes[0]?.sessionId, "session-1");
    assert.equal(changes[0]?.baseRevision, 3);
    assert.deepEqual(changes[0]?.changedPaths.nodeIds, ["n1"]);
    assert.equal(changes[0]?.origin.kind, "local-structure");
    assert.equal(store.nodes[0]?.metadata?.assetId, "asset-bound");
    assert.deepEqual(mediaCalls, [{ source: "canvas-upload", allowRegister: true }]);

    // 同引用无变化不发布；显式来源透传到变更上下文。
    assert.equal(commands.commitNodes("c1", (current) => current), null);
    runWithCanvasChangeOrigin({ kind: "author-input", nodeId: "n1", field: "title" }, () => {
        commands.commitNodes("c1", (current) => current.map((item) => ({ ...item, title: "本地标题" })));
    });
    assert.equal(changes.length, 2);
    assert.equal(changes[1]?.origin.kind, "author-input");
    assert.equal(changes[1]?.changedPaths.nodeIds.includes("n1"), true);
    unsubscribe();
    commands.commit("c1", { backgroundMode: "dots" });
    assert.equal(changes.length, 2);
});

test("恢复/远端来源不写本地历史来源标记，视口展示字段不触发文档内容事件", () => {
    let store = project("c1");
    const commands = createCanvasDocumentCommands({
        readProject: (id) => (store.id === id ? store : undefined),
        writeProject: (_id, patch) => {
            store = { ...store, ...patch };
        },
    });
    const changes: CanvasDocumentChange[] = [];
    const unsubscribe = subscribeCanvasDocumentChanges("c1", (change) => changes.push(change));
    runWithCanvasChangeOrigin({ kind: "restore" }, () => {
        commands.commit("c1", { nodes: [] }, { origin: { kind: "restore" } });
    });
    assert.equal(changes[0]?.origin.kind, "restore");
    assert.ok(commands.commit("c1", { viewport: { x: 1, y: 2, k: 2 } }, { origin: { kind: "preview" } }));
    assert.equal(changes.length, 1);
    unsubscribe();
});
