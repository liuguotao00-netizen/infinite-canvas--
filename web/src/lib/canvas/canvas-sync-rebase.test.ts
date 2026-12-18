import assert from "node:assert/strict";
import test from "node:test";

import { rebaseCanvasLocalEdits } from "./canvas-sync-rebase";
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

test("rebase keeps local title edits on top of a newer remote revision", () => {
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
    const merged = rebaseCanvasLocalEdits(baseline, remote, local);
    assert.equal(merged.revision, 2);
    assert.equal(merged.nodes[0]?.title, "本地标题");
    assert.equal(merged.nodes[0]?.metadata?.content, "hello remote");
});
