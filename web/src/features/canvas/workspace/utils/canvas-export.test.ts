import assert from "node:assert/strict";
import { test } from "vitest";

import { parseCanvasExportFile } from "./canvas-export";

function project(id = "canvas-1", metadata: Record<string, unknown> = {}) {
    return {
        id,
        title: "画布",
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
        nodes: [{ id: "node-1", type: "image", title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata }],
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

test("画布压缩包仅接受 v3 合同、资源路径与严格 metadata", () => {
    const valid = parseCanvasExportFile({
        app: "mfncanvas",
        version: 3,
        exportedAt: "2026-01-01T00:00:00.000Z",
        projects: [{
            project: project(),
            files: [{ storageKey: "image:user-1:abc", path: "projects/canvas-1/files/image__user-1__abc.png", mimeType: "image/png", bytes: 12 }],
        }],
    });
    assert.equal(valid.version, 3);
    assert.equal(valid.projects[0]?.files.length, 1);

    assert.throws(() => parseCanvasExportFile({ app: "mfncanvas", version: 2, projects: [] }), /版本不受支持/);
    const accepted = parseCanvasExportFile({ app: "mfncanvas", version: 3, projects: [{ project: project("canvas-1", { imageTaskId: "legacy" }), files: [] }] });
    assert.equal(accepted.projects[0]?.project.id, "canvas-1");
    assert.throws(
        () => parseCanvasExportFile({
            app: "mfncanvas",
            version: 3,
            projects: [{ project: project(), files: [{ storageKey: "image:user-1:abc", path: "projects/canvas-1/files/../../evil.png", mimeType: "image/png", bytes: 12 }] }],
        }),
        /路径无效/,
    );
});
