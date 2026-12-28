import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { beforeEach, expect, test, vi } from "vitest";

import type { CanvasHistoryList, CanvasRestoreHistoryResult } from "@/shared/api/canvas-history";

const apiMocks = vi.hoisted(() => ({
    listCanvasHistory: vi.fn(),
    restoreCanvasHistory: vi.fn(),
}));

vi.mock("@/shared/api/canvas-history", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/api/canvas-history")>();
    return {
        ...actual,
        listCanvasHistory: apiMocks.listCanvasHistory,
        restoreCanvasHistory: apiMocks.restoreCanvasHistory,
    };
});

import { CanvasHistoryDrawer } from "./canvas-history-drawer";

function renderDrawer(props: Partial<Parameters<typeof CanvasHistoryDrawer>[0]> = {}) {
    const queryClient = new QueryClient({
        defaultOptions: {
            queries: { retry: false },
        },
    });
    const onClose = props.onClose ?? vi.fn();
    const onRestored = props.onRestored ?? vi.fn();
    return {
        onClose,
        onRestored,
        ...render(
            <QueryClientProvider client={queryClient}>
                <App>
                    <CanvasHistoryDrawer
                        canvasId={props.canvasId ?? "canvas-1"}
                        open={props.open ?? true}
                        isDraft={props.isDraft ?? false}
                        currentRevision={props.currentRevision ?? 12}
                        onClose={onClose}
                        onRestored={onRestored}
                    />
                </App>
            </QueryClientProvider>,
        ),
    };
}

const sampleHistory: CanvasHistoryList = {
    currentRevision: 12,
    snapshots: [
        {
            id: "snap-3",
            canvasId: "canvas-1",
            revision: 11,
            reason: "before_restore",
            title: "分镜脚本 v11",
            nodeCount: 9,
            storageBytes: 2048,
            createdAt: "2026-12-27T10:20:00Z",
        },
        {
            id: "snap-2",
            canvasId: "canvas-1",
            revision: 9,
            reason: "before_resource_repair",
            title: "分镜脚本 v9",
            nodeCount: 7,
            storageBytes: 1800,
            createdAt: "2026-12-27T10:10:00Z",
        },
        {
            id: "snap-1",
            canvasId: "canvas-1",
            revision: 5,
            reason: "auto",
            title: "分镜脚本 v5",
            nodeCount: 4,
            storageBytes: 1024,
            createdAt: "2026-12-27T10:00:00Z",
        },
    ],
};

beforeEach(() => {
    apiMocks.listCanvasHistory.mockReset().mockResolvedValue(sampleHistory);
    apiMocks.restoreCanvasHistory.mockReset();
});

test("打开抽屉后展示快照列表、版本号、节点数与中文原因标签", async () => {
    renderDrawer();

    expect(await screen.findByText("v11")).toBeInTheDocument();
    expect(screen.getByText("回滚前备份")).toBeInTheDocument();
    expect(screen.getByText("9 个节点")).toBeInTheDocument();

    expect(screen.getByText("v9")).toBeInTheDocument();
    expect(screen.getByText("修复前备份")).toBeInTheDocument();
    expect(screen.getByText("7 个节点")).toBeInTheDocument();

    expect(screen.getByText("v5")).toBeInTheDocument();
    expect(screen.getByText("自动快照")).toBeInTheDocument();
    expect(screen.getByText("4 个节点")).toBeInTheDocument();

    expect(apiMocks.listCanvasHistory).toHaveBeenCalledWith("canvas-1", expect.any(AbortSignal));
});

test("二次确认回滚后调用恢复接口并触发 onRestored 与 onClose", async () => {
    const restoreResult: CanvasRestoreHistoryResult = {
        revision: 13,
    };
    apiMocks.restoreCanvasHistory.mockResolvedValue(restoreResult);
    const { onRestored, onClose } = renderDrawer({ currentRevision: 12 });

    const restoreButtons = await screen.findAllByRole("button", { name: /回滚到此版本/ });
    fireEvent.click(restoreButtons[0]!);

    const confirmButton = await screen.findByRole("button", { name: "确认回滚" });
    fireEvent.click(confirmButton);

    await waitFor(() => {
        expect(apiMocks.restoreCanvasHistory).toHaveBeenCalledWith("canvas-1", "snap-3", 12);
    });
    await waitFor(() => {
        expect(onRestored).toHaveBeenCalledWith(restoreResult);
        expect(onClose).toHaveBeenCalledTimes(1);
    });
});

test("回滚遇到 409 版本冲突时提示刷新且不关闭抽屉", async () => {
    apiMocks.restoreCanvasHistory.mockRejectedValue(
        Object.assign(new Error("画布版本已变化"), { status: 409, reason: "canvas_concurrent_write" }),
    );
    const { onRestored, onClose } = renderDrawer({ currentRevision: 12 });

    const restoreButtons = await screen.findAllByRole("button", { name: /回滚到此版本/ });
    fireEvent.click(restoreButtons[2]!);

    const confirmButton = await screen.findByRole("button", { name: "确认回滚" });
    fireEvent.click(confirmButton);

    await waitFor(() => {
        expect(apiMocks.restoreCanvasHistory).toHaveBeenCalledWith("canvas-1", "snap-1", 12);
    });
    expect(await screen.findByText(/画布版本已变更，请先刷新画布后再重试回滚/)).toBeInTheDocument();
    expect(onRestored).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
});

test("空白草稿态打开历史抽屉时零网络请求并展示草稿未保存空态", () => {
    renderDrawer({ isDraft: true, currentRevision: 0 });

    expect(screen.getByText(/空白草稿尚未保存/)).toBeInTheDocument();
    expect(apiMocks.listCanvasHistory).not.toHaveBeenCalled();
    // 抽屉根容器必须携带 data-canvas-no-zoom 防止 Delete / Mod+A 快捷键穿透到画布。
    const titleEl = screen.getByText("历史版本");
    expect(titleEl.closest("[data-canvas-no-zoom]")).not.toBeNull();
});
