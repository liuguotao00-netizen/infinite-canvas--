import assert from "node:assert/strict";
import test from "node:test";

import { canvasEditLeaseConflictNodeIds, projectCanvasJournalStagedProjection } from "./canvas-sync-journal-projection";
import { CanvasNodeType, type CanvasProject } from "../../types/canvas";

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

test("journal staged projection replays localPrepared after remote content hash changes", () => {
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
    const projected = projectCanvasJournalStagedProjection({ rebaseSource, localPrepared }, current);
    assert.ok(projected);
    assert.equal(projected.nodes[0]?.metadata?.content, "https://cdn.example/a.png");
    assert.equal(projected.nodes[0]?.metadata?.assetId, "asset-1");
    assert.deepEqual(projected.nodes[0]?.metadata?.generationEffectKeys, ["task-1:n1"]);
});

test("canvasEditLeaseConflictNodeIds returns node ids from edit proofs", () => {
    const ids = canvasEditLeaseConflictNodeIds([
        { nodeId: "n1", sessionId: "s1", token: "t1" },
        { nodeId: "n2", sessionId: "s1", token: "t2" },
    ]);
    assert.deepEqual(ids && [...ids].sort(), ["n1", "n2"]);
    assert.equal(canvasEditLeaseConflictNodeIds(undefined), undefined);
});