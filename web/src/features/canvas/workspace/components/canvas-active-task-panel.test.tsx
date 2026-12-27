import { fireEvent, render, screen } from "@testing-library/react";
import { App } from "antd";
import { beforeEach, expect, test, vi } from "vitest";

const deleteTask = vi.fn();

vi.mock("@/shared/api/generation-task/generation-task", () => ({
    deleteGenerationTask: (...args: unknown[]) => deleteTask(...args),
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
});

test("展示进行中任务胶囊，展开后可展示进度并点击定位关联节点", () => {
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

    fireEvent.click(toggleButton);
    expect(toggleButton).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("脚本节点")).toBeInTheDocument();
    expect(screen.getByText(/45%/)).toBeInTheDocument();
    expect(screen.getByText("画面节点")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /脚本节点/ }));
    expect(onFocusNode).toHaveBeenCalledWith("node-1");
    expect(toggleButton).toHaveAttribute("aria-expanded", "false");
});

test("无进行中任务时不渲染面板", () => {
    render(
        <App>
            <CanvasActiveTaskPanel tasks={[]} nodes={nodes} onFocusNode={vi.fn()} />
        </App>,
    );
    expect(screen.queryByRole("group", { name: "当前画布生成任务" })).not.toBeInTheDocument();
});
