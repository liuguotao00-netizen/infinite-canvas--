import assert from "node:assert/strict";
import test from "node:test";

import { CanvasNodeType, type CanvasProject } from "../types/canvas";
import { buildCanvasOperations, repairPendingCanvasMutationRequest } from "./user-data-sync";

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

test("incremental create emits create_canvas when no baseline exists", () => {
    const next = project({
        nodes: [{ id: "n1", type: CanvasNodeType.Text, title: "文本", position: { x: 0, y: 0 }, width: 100, height: 80 }],
    });
    const operations = buildCanvasOperations(undefined, next);
    assert.equal(operations[0]?.type, "create_canvas");
    if (operations[0]?.type === "create_canvas") {
        assert.equal(Object.prototype.hasOwnProperty.call(operations[0].patch, "createdAt"), false);
        assert.equal(Object.prototype.hasOwnProperty.call(operations[0].patch, "updatedAt"), false);
        assert.equal(operations[0].patch?.title, "画布");
    }
    assert.equal(operations.some((operation) => operation.type === "create_node"), true);
});

test("journal repair fills missing set_field values and drops create_canvas duplicates", () => {
    const baseline = project({ title: "旧标题" });
    const prepared = project({ title: "新标题" });
    const repaired = repairPendingCanvasMutationRequest(
        {
            mutationId: "mut-1",
            operations: [
                { type: "create_canvas", id: "canvas-1", patch: { title: "新标题" } },
                { type: "set_field", field: "title", value: undefined as unknown as string, beforeValue: undefined as unknown as string },
            ],
        },
        baseline,
        prepared,
    );
    assert.deepEqual(
        repaired.operations.map((operation) => operation.type),
        ["create_canvas"],
    );

    const filled = repairPendingCanvasMutationRequest(
        {
            mutationId: "mut-2",
            operations: [{ type: "set_field", field: "title", value: undefined as unknown as string, beforeValue: undefined as unknown as string }],
        },
        baseline,
        prepared,
    );
    assert.equal(filled.operations[0]?.type, "set_field");
    if (filled.operations[0]?.type === "set_field") {
        assert.equal(filled.operations[0].value, "新标题");
        assert.equal(filled.operations[0].beforeValue, "旧标题");
    }
});
