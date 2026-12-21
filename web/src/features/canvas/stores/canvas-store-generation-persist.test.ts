import assert from "node:assert/strict";
import { test } from "vitest";

import { projectsForOrdinaryCanvasPersistence } from "@/features/canvas/lib/canvas-ordinary-generation-snapshot";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

function project(nodes: CanvasProject["nodes"]): CanvasProject {
    return {
        id: "canvas-1",
        title: "画布",
        createdAt: "2026-12-18T00:00:00Z",
        updatedAt: "2026-12-18T00:00:00Z",
        nodes,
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

test("ordinary canvas persistence omits unconfirmed generationEffectKeys", () => {
    const durableNode = {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: { status: "loading" as const },
    };
    const memoryNode = {
        ...durableNode,
        metadata: {
            status: "success" as const,
            content: "https://cdn.example/a.png",
            generationEffectKeys: ["task-1:node-1"],
        },
    };
    const [snapshot] = projectsForOrdinaryCanvasPersistence([project([memoryNode])], [project([durableNode])]);
    assert.equal(snapshot?.nodes[0]?.metadata?.content, undefined);
    assert.equal(snapshot?.nodes[0]?.metadata?.status, "loading");
    assert.equal(snapshot?.nodes[0]?.metadata?.generationEffectKeys, undefined);
});

test("ordinary canvas persistence keeps confirmed generation keys aligned with durable", () => {
    const keys = ["task-1:node-1"];
    const node = {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "图",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        metadata: {
            status: "success" as const,
            content: "https://cdn.example/a.png",
            generationEffectKeys: keys,
        },
    };
    const [snapshot] = projectsForOrdinaryCanvasPersistence([project([node])], [project([{ ...node }])]);
    assert.equal(snapshot?.nodes[0]?.metadata?.content, "https://cdn.example/a.png");
    assert.deepEqual(snapshot?.nodes[0]?.metadata?.generationEffectKeys, keys);
});