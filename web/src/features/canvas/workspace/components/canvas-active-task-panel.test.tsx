import { fireEvent, render, screen } from "@testing-library/react";
import { App } from "antd";
import { beforeEach, expect, test, vi } from "vitest";

const deleteTask = vi.fn();
const setHoverHighlight = vi.fn();

vi.mock("@/shared/api/generation-task/generation-task", () => ({
    deleteGenerationTask: (...args: unknown[]) => deleteTask(...args),
}));

vi.mock("../shared/canvas-agent-hover-highlight", () => ({
    setCanvasAgentHoverHighlight: (...args: unknown[]) => setHoverHighlight(...args),
}));

import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { CanvasActiveTaskPanel } from "./canvas-active-task-panel";

const nodes = [
    { id: "node-1", type: "text", title: "脚本节点", position: { x: 0, y: 0 }, width: 120, height: 80, metadata: {} },
    { id: "node-2", type: "image", title: "画面节点", position: { x: 200, y: 0 }, width: 120, height: 80, metadata: {} },
] as CanvasNodeData[];

beforeEach(() => {
    deleteTask.mockReset();
    setHoverHighlight.mockReset();
});

test("展示精简微条与单行任务清单，支持悬停高亮与点击定位关联节点", () => {
    const onFocusNode = vi.fn();
    const tasks: GenerationTask[] = [
        {
            id: "task-1",
            type: "canvas_text",
            status: "running",
            progress: 45,
            prompt: "写一段脚本",
            clientContext: { nodeId: "node-1" },
        },
        {
            id: "task-2",
            type: "canvas_image",
            status: "queued",
            prompt: "画一幅画",
            clientContext: { nodeId: "node-2" },
        },
    ];
    render(
        <App>
            <CanvasActiveTaskPanel tasks={tasks} nodes={nodes} onFocusNode={onFocusNode} />
        </App>,
    );

    const toggleButton = screen.getByRole("button", { name: /2 个进行中任务/ });
    expect(toggleButton).toHaveAttribute("aria-expanded", "false");
    expect(toggleButton).toHaveTextContent("2 个任务进行中");

    fireEvent.click(toggleButton);
    expect(toggleButton).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("脚本节点")).toBeInTheDocument();
    expect(screen.getByText("45%")).toBeInTheDocument();
    expect(screen.getByText("画面节点")).toBeInTheDocument();
    expect(screen.getByText("排队中")).toBeInTheDocument();

    const firstRowButton = screen.getByRole("button", { name: /脚本节点/ });
    fireEvent.mouseEnter(firstRowButton.closest("li")!);
    expect(setHoverHighlight).toHaveBeenCalledWith("node-1");

    fireEvent.click(firstRowButton);
    expect(onFocusNode).toHaveBeenCalledWith("node-1");
    expect(toggleButton).toHaveAttribute("aria-expanded", "false");
});

test("单任务带进度时在微条透出百分比；已移除节点显示为已移除且禁用定位", () => {
    const onFocusNode = vi.fn();
    const singleRunning: GenerationTask[] = [
        {
            id: "task-single",
            type: "canvas_video",
            status: "running",
            progress: 15,
            prompt: "鹈鹕骑车",
            clientContext: { nodeId: "deleted-node" },
        },
    ];
    render(
        <App>
            <CanvasActiveTaskPanel tasks={singleRunning} nodes={nodes} onFocusNode={onFocusNode} />
        </App>,
    );

    const toggleButton = screen.getByRole("button", { name: /1 个进行中任务/ });
    expect(toggleButton).toHaveTextContent("生成中 · 15%");

    fireEvent.click(toggleButton);
    expect(screen.getByText("已移除")).toBeInTheDocument();
    const removedButton = screen.getByRole("button", { name: /鹈鹕骑车/ });
    expect(removedButton).toBeDisabled();
    fireEvent.click(removedButton);
    expect(onFocusNode).not.toHaveBeenCalled();
});

test("无进行中任务时不渲染面板", () => {
    render(
        <App>
            <CanvasActiveTaskPanel tasks={[]} nodes={nodes} onFocusNode={vi.fn()} />
        </App>,
    );
    expect(screen.queryByRole("group", { name: "当前画布生成任务" })).not.toBeInTheDocument();
});

test("展示任务阶段与耗时，并支持对进行中任务触发二次确认取消", async () => {
    const onCancelTask = vi.fn().mockResolvedValue(undefined);
    const startedAt = new Date(Date.now() - 65_000).toISOString();
    const tasks: GenerationTask[] = [
        {
            id: "task-cancel-1",
            type: "canvas_video",
            status: "running",
            stage: "generating",
            startedAt,
            clientContext: { nodeId: "node-2" },
        },
    ];
    render(
        <App>
            <CanvasActiveTaskPanel tasks={tasks} nodes={nodes} onFocusNode={vi.fn()} onCancelTask={onCancelTask} />
        </App>,
    );

    fireEvent.click(screen.getByRole("button", { name: /1 个进行中任务/ }));
    expect(screen.getByText(/模型生成中 · 01:0/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "取消任务" }));
    const confirmBtn = await screen.findByRole("button", { name: "确认取消任务" });
    fireEvent.click(confirmBtn);
    await vi.waitFor(() => expect(onCancelTask).toHaveBeenCalledWith(tasks[0]));
});
