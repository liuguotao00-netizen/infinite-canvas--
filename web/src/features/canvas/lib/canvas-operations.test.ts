import { describe, expect, test } from "vitest";

import type { CanvasProject } from "@/shared/types/canvas";
import { applyCanvasOperationsToProject, buildCanvasOperations } from "./canvas-operations";

function makeProject(overrides: Partial<CanvasProject> = {}): CanvasProject {
    return {
        id: "p1",
        title: "测试画布",
        revision: 1,
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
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
        ...overrides,
    };
}

describe("applyCanvasOperationsToProject", () => {
    test("set_field(connectionStyle: null) 严格删除 connectionStyle 键而非写入 null，对齐服务端规范化", () => {
        const styled = makeProject({ connectionStyle: "step" });
        const defaultStyled = makeProject();
        delete defaultStyled.connectionStyle;

        const ops = buildCanvasOperations(styled, defaultStyled);
        expect(ops).toEqual([
            {
                type: "set_field",
                field: "connectionStyle",
                value: null,
                beforeValue: "step",
            },
        ]);

        const replayed = applyCanvasOperationsToProject(styled, ops, 2);
        expect(replayed.revision).toBe(2);
        expect(Object.prototype.hasOwnProperty.call(replayed, "connectionStyle")).toBe(false);
        expect(replayed.connectionStyle).toBeUndefined();
    });
});
