import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasImageLayerTaskPanel } from "./canvas-image-layer-task";

test("图层拆分后台进度条支持取消、完成定位、失败重试与关闭，无工程黑话", () => {
    const onCancel = vi.fn();
    const onRetry = vi.fn();
    const onDismiss = vi.fn();
    const onView = vi.fn();

    const { rerender } = render(
        <CanvasImageLayerTaskPanel
            task={{
                id: "run-1",
                sourceNodeId: "source",
                title: "海报原图",
                status: "running",
                progress: 45,
                stage: "extract",
                detail: "正在处理第 1/2 层...",
                resultIds: [],
            }}
            onCancel={onCancel}
            onRetry={onRetry}
            onDismiss={onDismiss}
            onView={onView}
        />,
    );

    expect(screen.getByText("图层拆分中")).toBeInTheDocument();
    expect(screen.getByText("正在处理第 1/2 层...")).toBeInTheDocument();
    expect(screen.getByText("45%")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(onCancel).toHaveBeenCalledOnce();

    rerender(
        <CanvasImageLayerTaskPanel
            task={{
                id: "run-1",
                sourceNodeId: "source",
                title: "海报原图",
                status: "succeeded",
                progress: 100,
                stage: "extract",
                detail: "已生成 2 个图层",
                resultIds: ["root-1", "root-1:layer:0"],
            }}
            onCancel={onCancel}
            onRetry={onRetry}
            onDismiss={onDismiss}
            onView={onView}
        />,
    );

    expect(screen.getByText("图层拆分完成")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "查看结果" }));
    expect(onView).toHaveBeenCalledWith("root-1");
    fireEvent.click(screen.getByRole("button", { name: "关闭图层拆分提示" }));
    expect(onDismiss).toHaveBeenCalledOnce();

    rerender(
        <CanvasImageLayerTaskPanel
            task={{
                id: "run-1",
                sourceNodeId: "source",
                title: "海报原图",
                status: "failed",
                progress: 35,
                stage: "extract",
                detail: "上游失败",
                resultIds: [],
            }}
            onCancel={onCancel}
            onRetry={onRetry}
            onDismiss={onDismiss}
            onView={onView}
        />,
    );

    expect(screen.getByText("图层拆分未完成")).toBeInTheDocument();
    expect(screen.getByText("上游失败")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "重试" }));
    expect(onRetry).toHaveBeenCalledOnce();
    expect(document.body.textContent || "").not.toMatch(/规划费|受保护步骤|待核对账单|微算力|执行报价/);
});
