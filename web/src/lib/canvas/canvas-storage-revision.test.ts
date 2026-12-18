import assert from "node:assert/strict";
import test from "node:test";

import { parseCanvasStorageDocument, rebaseCanvasProjects, serializeCanvasStorageDocument } from "./canvas-storage-revision";
import { CanvasNodeType, type CanvasProject } from "../../types/canvas";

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

test("legacy persist payloads still parse", () => {
    const document = parseCanvasStorageDocument(JSON.stringify({ state: { projects: [project()] }, version: 0 }));
    assert.equal(document.state.projects[0]?.id, "canvas-1");
    assert.equal(document.storageRevision, 0);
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
