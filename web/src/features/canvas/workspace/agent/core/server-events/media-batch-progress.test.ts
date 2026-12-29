import { describe, expect, it } from "vitest";

import type { CanvasAgentMediaBatchProgress } from "@/shared/types/canvas-agent";
import type { CanvasAssistantMessage } from "@/shared/types/canvas-assistant-session";
import {
    agentMediaBatchPhaseLabel,
    latestAgentMediaBatch,
    mediaBatchModeLabel,
    mergeAgentMediaBatchProgress,
    summarizeMediaBatchProgress,
} from "./media-batch-progress";

describe("media-batch-progress", () => {
    it("全量快照应按 index 排序并标准化 delta=false", () => {
        const incoming: CanvasAgentMediaBatchProgress = {
            batchId: "b-1",
            mode: "image",
            phase: "running",
            concurrency: 3,
            total: 3,
            items: [
                { index: 2, nodeId: "n-2", status: "pending", title: "分镜3" },
                { index: 0, nodeId: "n-0", status: "succeeded", title: "分镜1", attempts: 1 },
                { index: 1, nodeId: "n-1", status: "submitted", title: "分镜2", attempts: 1 },
            ],
        };
        const merged = mergeAgentMediaBatchProgress(undefined, incoming);
        expect(merged.delta).toBe(false);
        expect(merged.items.map((item) => item.index)).toEqual([0, 1, 2]);
    });

    it("增量 delta=true 应按 index 合并保留已有条目并更新变化项，重试成功后清除旧 error", () => {
        const prev: CanvasAgentMediaBatchProgress = {
            batchId: "b-1",
            mode: "video",
            phase: "running",
            concurrency: 2,
            total: 3,
            items: [
                { index: 0, nodeId: "n-0", title: "正面", status: "failed", error: "首次超时", attempts: 1 },
                { index: 1, nodeId: "n-1", title: "侧面", status: "submitted", attempts: 1 },
                { index: 2, nodeId: "n-2", title: "背面", status: "pending" },
            ],
        };
        const delta: CanvasAgentMediaBatchProgress = {
            batchId: "b-1",
            mode: "video",
            phase: "done",
            concurrency: 2,
            total: 3,
            delta: true,
            items: [
                { index: 0, nodeId: "n-0", status: "succeeded", attempts: 2 },
                { index: 1, nodeId: "n-1", status: "failed", error: "上游超时", attempts: 2 },
            ],
        };
        const merged = mergeAgentMediaBatchProgress(prev, delta);
        expect(merged.delta).toBe(false);
        expect(merged.phase).toBe("done");
        expect(merged.items).toEqual([
            { index: 0, nodeId: "n-0", title: "正面", status: "succeeded", attempts: 2 },
            { index: 1, nodeId: "n-1", title: "侧面", status: "failed", error: "上游超时", attempts: 2 },
            { index: 2, nodeId: "n-2", title: "背面", status: "pending" },
        ]);
    });

    it("summarizeMediaBatchProgress 与阶段/模式标签严格对齐后端权威枚举", () => {
        const batch: CanvasAgentMediaBatchProgress = {
            batchId: "b-2",
            mode: "audio",
            phase: "done",
            concurrency: 2,
            total: 5,
            items: [
                { index: 0, nodeId: "n-0", status: "succeeded" },
                { index: 1, nodeId: "n-1", status: "succeeded" },
                { index: 2, nodeId: "n-2", status: "failed", error: "限流" },
                { index: 3, nodeId: "n-3", status: "cancelled" },
                { index: 4, nodeId: "n-4", status: "submitted" },
            ],
        };
        const messages: CanvasAssistantMessage[] = [
            { id: "u1", role: "user", text: "生成音频" },
            { id: "a1", role: "assistant", text: "好的", mediaBatch: batch },
        ];
        expect(latestAgentMediaBatch(messages)?.batchId).toBe("b-2");
        const summary = summarizeMediaBatchProgress(batch);
        expect(summary).toEqual({
            total: 5,
            succeeded: 2,
            failed: 1,
            submitted: 1,
            pending: 0,
            cancelled: 1,
            finished: 4,
            percent: 80,
            isTerminal: true,
        });
        expect(agentMediaBatchPhaseLabel("done", summary)).toBe("部分生成失败");
        expect(agentMediaBatchPhaseLabel("canary_done")).toBe("试跑完成，等待确认继续");
        expect(agentMediaBatchPhaseLabel("approval")).toBe("等待批量审批");
        expect(mediaBatchModeLabel("audio")).toBe("音频");
    });
});
