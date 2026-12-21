import assert from "node:assert/strict";
import { test } from "vitest";

import { canvasContentHash, sameCanvasContent } from "./canvas-content";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

function project(partial: Partial<CanvasProject> = {}): CanvasProject {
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
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "标题", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "hello" } }],
        ...partial,
    };
}

test("undefined chat fields match omitted remote keys", async () => {
    const local = project({
        chatSessions: [
            {
                id: "chat-1",
                title: "对话",
                createdAt: "2026-12-18T00:00:00Z",
                updatedAt: "2026-12-18T00:00:00Z",
                agentState: { phase: "intake", approvedNodeIds: [], referenceNodeIds: [], pendingTaskIds: [], completedTaskIds: [] },
                protocolMessages: [],
                messages: [{ id: "m1", role: "user", text: "你好", activity: undefined, references: undefined }],
            },
        ],
    });
    const remote = project({
        chatSessions: [
            {
                id: "chat-1",
                title: "对话",
                createdAt: "2026-12-18T00:00:00Z",
                updatedAt: "2026-12-18T00:00:00Z",
                agentState: { phase: "intake", approvedNodeIds: [], referenceNodeIds: [], pendingTaskIds: [], completedTaskIds: [] },
                protocolMessages: [],
                messages: [{ id: "m1", role: "user", text: "你好" }],
            },
        ],
    });
    assert.equal(sameCanvasContent(local, remote), true);
    assert.equal(await canvasContentHash(local), await canvasContentHash(remote));
});


test("content comparison and hash reflect in-place metadata mutation", async () => {
    const local = project();
    const remote = project();
    assert.equal(sameCanvasContent(local, remote), true);
    const before = await canvasContentHash(local);
    local.nodes[0]!.metadata!.content = "changed";
    assert.equal(sameCanvasContent(local, remote), false);
    assert.notEqual(await canvasContentHash(local), before);
});
