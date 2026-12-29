import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasNodeSearchModal } from "./canvas-node-search-modal";

const sampleNodes: CanvasNodeData[] = [
    {
        id: "node-text-1",
        type: CanvasNodeType.Text,
        title: "开场分镜脚本",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: {
            content: "雨夜赛博朋克街头霓虹闪烁",
        },
    },
    {
        id: "node-img-1",
        type: CanvasNodeType.Image,
        title: "主角定妆照",
        position: { x: 400, y: 0 },
        width: 400,
        height: 400,
        metadata: {
            prompt: "silver hair cyberpunk detective portrait",
            model: "flux-pro-1.1",
        },
    },
    {
        id: "node-video-1",
        type: CanvasNodeType.Video,
        title: "追逐镜头",
        position: { x: 850, y: 0 },
        width: 480,
        height: 270,
        metadata: {
            prompt: "high speed drone chase",
            model: "kling-v2",
        },
    },
];

describe("CanvasNodeSearchModal", () => {
    beforeEach(() => {
        Element.prototype.scrollIntoView = vi.fn();
    });

    test("关闭状态下不渲染弹窗", () => {
        const { container } = render(
            <CanvasNodeSearchModal open={false} nodes={sampleNodes} onSelectNode={vi.fn()} onClose={vi.fn()} />,
        );
        expect(container.firstChild).toBeNull();
    });

    test("支持按标题、类型、正文/提示词与模型实时模糊检索", () => {
        render(
            <CanvasNodeSearchModal open={true} nodes={sampleNodes} onSelectNode={vi.fn()} onClose={vi.fn()} />,
        );
        const input = screen.getByLabelText("搜索画布节点输入框");

        // 默认展示全部 3 个节点
        expect(screen.getAllByRole("option")).toHaveLength(3);

        // 按正文内容检索
        fireEvent.change(input, { target: { value: "霓虹" } });
        expect(screen.getAllByRole("option")).toHaveLength(1);
        expect(screen.getByText("开场分镜脚本")).toBeTruthy();

        // 按模型检索
        fireEvent.change(input, { target: { value: "flux-pro" } });
        expect(screen.getAllByRole("option")).toHaveLength(1);
        expect(screen.getByText("主角定妆照")).toBeTruthy();

        // 按类型检索
        fireEvent.change(input, { target: { value: "视频" } });
        expect(screen.getAllByRole("option")).toHaveLength(1);
        expect(screen.getByText("追逐镜头")).toBeTruthy();

        // 无匹配结果
        fireEvent.change(input, { target: { value: "不存在的关键字xyz" } });
        expect(screen.queryAllByRole("option")).toHaveLength(0);
        expect(screen.getByText("未找到匹配的画布节点")).toBeTruthy();
    });

    test("支持上下方向键切换高亮并回车触发 onSelectNode 与 onClose", () => {
        const onSelectNode = vi.fn();
        const onClose = vi.fn();
        render(
            <CanvasNodeSearchModal open={true} nodes={sampleNodes} onSelectNode={onSelectNode} onClose={onClose} />,
        );

        const dialog = screen.getByRole("dialog", { name: "搜索画布节点" });
        const options = screen.getAllByRole("option");
        expect(options[0]).toHaveAttribute("aria-selected", "true");

        fireEvent.keyDown(dialog, { key: "ArrowDown" });
        expect(screen.getAllByRole("option")[1]).toHaveAttribute("aria-selected", "true");

        fireEvent.keyDown(dialog, { key: "ArrowDown" });
        expect(screen.getAllByRole("option")[2]).toHaveAttribute("aria-selected", "true");

        fireEvent.keyDown(dialog, { key: "ArrowUp" });
        expect(screen.getAllByRole("option")[1]).toHaveAttribute("aria-selected", "true");

        fireEvent.keyDown(dialog, { key: "Enter" });
        expect(onSelectNode).toHaveBeenCalledWith("node-img-1");
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    test("点击搜索结果行可触发 onSelectNode 与 onClose", () => {
        const onSelectNode = vi.fn();
        const onClose = vi.fn();
        render(
            <CanvasNodeSearchModal open={true} nodes={sampleNodes} onSelectNode={onSelectNode} onClose={onClose} />,
        );

        const targetOption = screen.getByRole("option", { name: /追逐镜头/ });
        fireEvent.mouseEnter(targetOption);
        fireEvent.click(targetOption);

        expect(onSelectNode).toHaveBeenCalledWith("node-video-1");
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    test("按下 Escape（含焦点不在弹窗内）关闭弹窗并阻断冒泡，且无硬编码黑色类名", () => {
        const onClose = vi.fn();
        const bubbleSpy = vi.fn();
        window.addEventListener("keydown", bubbleSpy);
        try {
            const { container } = render(
                <CanvasNodeSearchModal open={true} nodes={sampleNodes} onSelectNode={vi.fn()} onClose={onClose} />,
            );
            expect(container.innerHTML).not.toMatch(/\bbg-black\b/);

            const dialog = screen.getByRole("dialog", { name: "搜索画布节点" });
            fireEvent.keyDown(dialog, { key: "Escape" });
            expect(onClose).toHaveBeenCalledTimes(1);
            expect(bubbleSpy).not.toHaveBeenCalled();

            // 焦点回落到 document.body 时仍可通过捕获阶段 Escape 关闭
            fireEvent.keyDown(document.body, { key: "Escape" });
            expect(onClose).toHaveBeenCalledTimes(2);
            expect(bubbleSpy).not.toHaveBeenCalled();
        } finally {
            window.removeEventListener("keydown", bubbleSpy);
        }
    });
});
