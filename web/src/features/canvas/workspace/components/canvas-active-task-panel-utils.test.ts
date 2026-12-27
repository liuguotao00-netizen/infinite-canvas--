import { describe, expect, it } from "vitest";

import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { generationTaskNodeTitle, resolveGenerationTaskNodeId } from "./canvas-active-task-panel-utils";

const node = (id: string, extra: Partial<CanvasNodeData> = {}): CanvasNodeData =>
    ({
        id,
        type: "video",
        position: { x: 0, y: 0 },
        width: 100,
        height: 100,
        ...extra,
    }) as CanvasNodeData;

describe("resolveGenerationTaskNodeId", () => {
    it("prefers clientContext.nodeId when the node exists", () => {
        const task = { id: "t1", status: "running", clientContext: { nodeId: "n1" } } as GenerationTask;
        expect(resolveGenerationTaskNodeId(task, [node("n1")])).toBe("n1");
    });

    it("falls back to metadata.taskId on canvas nodes", () => {
        const task = { id: "t1", status: "running" } as GenerationTask;
        const nodes = [node("n2", { metadata: { taskId: "t1", status: "loading" } })];
        expect(resolveGenerationTaskNodeId(task, nodes)).toBe("n2");
    });

    it("parses nodeId from inputJson", () => {
        const task = { id: "t1", status: "queued", inputJson: JSON.stringify({ nodeId: "n3" }) } as GenerationTask;
        expect(resolveGenerationTaskNodeId(task, [node("n3")])).toBe("n3");
    });
});

describe("generationTaskNodeTitle", () => {
    it("uses node title when available", () => {
        const task = { id: "t1", status: "running", type: "canvas_video" } as GenerationTask;
        const nodes = [node("n1", { title: "海边镜头" })];
        expect(generationTaskNodeTitle(task, nodes, "n1")).toBe("海边镜头");
    });
});