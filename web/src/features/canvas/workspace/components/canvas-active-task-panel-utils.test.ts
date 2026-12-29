import { describe, expect, it } from "vitest";

import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import type { CanvasNodeData } from "@/shared/types/canvas";
import {
    canCancelGenerationTask,
    formatTaskBillingSummary,
    formatTaskElapsed,
    generationTaskNodeTitle,
    generationTaskStageLabel,
    resolveGenerationTaskNodeId,
} from "./canvas-active-task-panel-utils";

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

    it("falls back to metadata.taskId, clientTaskId and videoDraftSourceTaskId on canvas nodes", () => {
        const task1 = { id: "t1", status: "running" } as GenerationTask;
        expect(resolveGenerationTaskNodeId(task1, [node("n2", { metadata: { taskId: "t1", status: "loading" } })])).toBe("n2");

        const task2 = { id: "client_video_task_9", status: "running" } as GenerationTask;
        expect(resolveGenerationTaskNodeId(task2, [node("n3", { metadata: { clientTaskId: "client_video_task_9", status: "loading" } })])).toBe("n3");

        const task3 = { id: "draft-1", status: "running" } as GenerationTask;
        expect(resolveGenerationTaskNodeId(task3, [node("n4", { metadata: { videoDraftSourceTaskId: "draft-1" } })])).toBe("n4");
    });

    it("resolves derived nodeId suffixes and batchId fallbacks", () => {
        const detectTask = { id: "t-detect", status: "running", clientContext: { nodeId: "img-1-text-detect" } } as GenerationTask;
        expect(resolveGenerationTaskNodeId(detectTask, [node("img-1")])).toBe("img-1");

        const batchTask = { id: "t-batch", status: "running", clientContext: { nodeId: "gone-child", batchId: "batch-root" } } as GenerationTask;
        expect(resolveGenerationTaskNodeId(batchTask, [node("batch-root")])).toBe("batch-root");
    });

    it("parses nodeId from top-level, metadata or _exec in inputJson", () => {
        const topTask = { id: "t1", status: "queued", inputJson: JSON.stringify({ nodeId: "n3" }) } as GenerationTask;
        expect(resolveGenerationTaskNodeId(topTask, [node("n3")])).toBe("n3");

        const metaTask = { id: "t2", status: "queued", inputJson: JSON.stringify({ metadata: { nodeId: "n4" } }) } as GenerationTask;
        expect(resolveGenerationTaskNodeId(metaTask, [node("n4")])).toBe("n4");

        const execTask = { id: "t3", status: "queued", inputJson: JSON.stringify({ _exec: { nodeId: "n5" } }) } as GenerationTask;
        expect(resolveGenerationTaskNodeId(execTask, [node("n5")])).toBe("n5");
    });

    it("never returns ghost clientContext.nodeId when node was removed from canvas", () => {
        const ghostTask = { id: "t-ghost", status: "running", clientContext: { nodeId: "deleted-node" } } as GenerationTask;
        expect(resolveGenerationTaskNodeId(ghostTask, [node("n1")])).toBeUndefined();
    });
});

describe("generationTaskNodeTitle", () => {
    it("uses node title when available", () => {
        const task = { id: "t1", status: "running", type: "canvas_video" } as GenerationTask;
        const nodes = [node("n1", { title: "海边镜头" })];
        expect(generationTaskNodeTitle(task, nodes, "n1")).toBe("海边镜头");
    });
});

describe("active task panel cancel, stage, elapsed and billing helpers", () => {
    it("only allows cancelling queued or running tasks", () => {
        expect(canCancelGenerationTask({ status: "queued" })).toBe(true);
        expect(canCancelGenerationTask({ status: "running" })).toBe(true);
        expect(canCancelGenerationTask({ status: "stopping" })).toBe(false);
        expect(canCancelGenerationTask({ status: "succeeded" })).toBe(false);
    });

    it("formats stage labels, elapsed clock and billing summaries", () => {
        expect(generationTaskStageLabel({ status: "running", stage: "generating" })).toBe("模型生成中");
        expect(generationTaskStageLabel({ status: "running", mediaStage: "materializing" })).toBe("保存成品");
        expect(formatTaskElapsed("2026-12-29T00:00:00.000Z", undefined, Date.parse("2026-12-29T00:02:05.000Z"))).toBe("02:05");
        expect(formatTaskElapsed("2026-12-29T00:00:00.000Z", undefined, Date.parse("2026-12-29T01:02:05.000Z"))).toBe("1:02:05");
        expect(
            formatTaskBillingSummary({
                amountMicrocredits: 12_000_000,
                reservedMicrocredits: 12_000_000,
                refundedMicrocredits: 0,
                status: "reserved",
            }),
        ).toBe("预扣 12 积分");
        expect(
            formatTaskBillingSummary({
                amountMicrocredits: 12_000_000,
                reservedMicrocredits: 12_000_000,
                refundedMicrocredits: 0,
                status: "uncertain",
            }),
        ).toBe("计费待核对");
    });
});
