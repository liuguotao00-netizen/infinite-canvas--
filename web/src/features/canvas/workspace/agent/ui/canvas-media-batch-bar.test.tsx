import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { CanvasAgentMediaBatchProgress } from "@/shared/types/canvas-agent";
import { CanvasMediaBatchBar } from "./canvas-media-batch-bar";

afterEach(cleanup);

describe("CanvasMediaBatchBar", () => {
    it("渲染新协议进度与方块网格，点击方块定位节点，展开失败明细并在 done 终态关闭", () => {
        const onFocusNode = vi.fn();
        const onDismiss = vi.fn();
        const batch: CanvasAgentMediaBatchProgress = {
            batchId: "batch-1",
            mode: "image",
            phase: "done",
            concurrency: 3,
            total: 3,
            items: [
                { index: 0, nodeId: "node-1", title: "分镜1", status: "succeeded", attempts: 1 },
                { index: 1, nodeId: "node-2", title: "分镜2", status: "succeeded", attempts: 1 },
                { index: 2, nodeId: "node-3", title: "分镜3", status: "failed", error: "配额不足", attempts: 2 },
            ],
        };

        render(<CanvasMediaBatchBar batch={batch} onFocusNode={onFocusNode} onDismiss={onDismiss} />);

        expect(screen.getByText("批量图片 · 部分生成失败")).toBeTruthy();
        expect(screen.getByText("3/3")).toBeTruthy();

        const squares = screen.getAllByRole("listitem");
        expect(squares).toHaveLength(3);
        fireEvent.click(squares[0]!);
        expect(onFocusNode).toHaveBeenCalledWith("node-1");

        // 展开失败明细并点击定位
        fireEvent.click(screen.getByText("失败 1"));
        expect(screen.getByText(/配额不足/)).toBeTruthy();
        fireEvent.click(screen.getByText("定位"));
        expect(onFocusNode).toHaveBeenCalledWith("node-3");

        // done 终态可关闭
        fireEvent.click(screen.getByLabelText("关闭批量进度条"));
        expect(onDismiss).toHaveBeenCalledTimes(1);
    });

    it("canary_done 阶段补齐缺省 pending 方格并展示继续/取消快捷操作按钮", () => {
        const onContinueBatch = vi.fn();
        const onCancelBatch = vi.fn();
        const batch: CanvasAgentMediaBatchProgress = {
            batchId: "batch-canary",
            mode: "video",
            phase: "canary_done",
            concurrency: 2,
            total: 4,
            items: [
                { index: 0, nodeId: "node-1", title: "试跑项", status: "succeeded", attempts: 1 },
                { index: 1, nodeId: "node-2", status: "pending" },
            ],
        };

        render(
            <CanvasMediaBatchBar
                batch={batch}
                onDismiss={vi.fn()}
                onContinueBatch={onContinueBatch}
                onCancelBatch={onCancelBatch}
            />,
        );

        expect(screen.getByText("批量视频 · 试跑完成，等待确认继续")).toBeTruthy();
        expect(screen.getByText("1/4")).toBeTruthy();
        expect(screen.queryByLabelText("关闭批量进度条")).toBeNull();
        // items 仅 2 项但 total 为 4，应补齐 2 个 pending 占位方格
        expect(screen.getAllByRole("listitem")).toHaveLength(4);

        fireEvent.click(screen.getByRole("button", { name: "继续生成剩余批次" }));
        expect(onContinueBatch).toHaveBeenCalledWith("batch-canary");

        fireEvent.click(screen.getByRole("button", { name: "取消未提交批次" }));
        expect(onCancelBatch).toHaveBeenCalledWith("batch-canary");
    });
});
