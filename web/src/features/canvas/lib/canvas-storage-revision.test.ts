import assert from "node:assert/strict";
import { test } from "vitest";

import { parseCanvasStorageDocument, rebaseCanvasProjects, serializeCanvasStorageDocument } from "./merge";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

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

test("严格解析当前存储文档并拒绝旧版持久化格式", () => {
    assert.throws(
        () => parseCanvasStorageDocument(JSON.stringify({ state: { projects: [project()] }, version: 0 })),
        /缺少版本信息/,
    );
    const document = parseCanvasStorageDocument(
        serializeCanvasStorageDocument({
            state: { projects: [project()] },
            version: 0,
            storageRevision: 2,
            tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
        }),
    );
    assert.equal(document.state.projects[0]?.id, "canvas-1");
    assert.equal(document.storageRevision, 2);
});

test("rebase keeps a local node edit when durable is unchanged", () => {
    const base = project({
        nodes: [{ id: "node-1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "a" } }],
    });
    const local = project({
        nodes: [{ id: "node-1", type: CanvasNodeType.Image, title: "图", position: { x: 20, y: 0 }, width: 100, height: 80, metadata: { content: "a" } }],
    });
    const durable = parseCanvasStorageDocument(serializeCanvasStorageDocument({
        state: { projects: [base] },
        version: 0,
        storageRevision: 1,
        tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
    }));
    const rebased = rebaseCanvasProjects({ document: durable, baseProjects: [base], localProjects: [local], baseRevision: 1 });
    assert.equal(rebased.document.state.projects[0]?.nodes[0]?.position.x, 20);
    assert.equal(rebased.document.storageRevision, 2);
});

test("当前 schema 解析保留节点字段，不再维护旧字段拒绝清单", () => {
    const legacy = project({
        nodes: [{
            id: "node-legacy",
            type: CanvasNodeType.Image,
            title: "旧节点",
            position: { x: 0, y: 0 },
            width: 100,
            height: 80,
            metadata: { content: "a", imageTaskId: "task-legacy" },
        } as never],
    });
    const parsed = parseCanvasStorageDocument(
        JSON.stringify({
            state: { projects: [legacy] },
            version: 0,
            storageRevision: 1,
            tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
        }),
    );
    const metadata = parsed.state.projects[0]?.nodes[0]?.metadata as Record<string, unknown> | undefined;
    assert.equal(metadata?.imageTaskId, "task-legacy");
});
