// @vitest-environment jsdom
import { createRef } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasSelectionToolbar } from "./canvas-selection-toolbar";

function makeNode(id: string, type: CanvasNodeType = CanvasNodeType.Text, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id,
        type,
        title: id,
        position: { x: 100, y: 100 },
        width: 200,
        height: 120,
        metadata,
    };
}

afterEach(() => {
    cleanup();
});

describe("CanvasSelectionToolbar（方案 A 极简收敛 + 显示名称）", () => {
    test("多选节点按 4 区收口并显示中文名称，点击对齐/排列弹层可触发对应动作", () => {
        const containerRef = createRef<HTMLDivElement>();
        const onAlign = vi.fn();
        const onArrange = vi.fn();
        const onSpread = vi.fn();
        const onCreateGroup = vi.fn();
        const onSetLocked = vi.fn();
        const onDelete = vi.fn();
        const onCompareImages = vi.fn();
        const onCreateCollage = vi.fn();
        const nodes = [
            makeNode("n1", CanvasNodeType.Image, { storageKey: "resource:img1" }),
            makeNode("n2", CanvasNodeType.Image, { storageKey: "resource:img2" }),
            makeNode("n3", CanvasNodeType.Text, { content: "hello" }),
        ];

        render(
            <div ref={containerRef}>
                <CanvasSelectionToolbar
                    containerRef={containerRef}
                    nodes={nodes}
                    selectedNodeIds={new Set(["n1", "n2", "n3"])}
                    viewport={{ x: 0, y: 0, k: 1 }}
                    hidden={false}
                    onAlign={onAlign}
                    onArrange={onArrange}
                    onSpread={onSpread}
                    onCreateGroup={onCreateGroup}
                    onSetLocked={onSetLocked}
                    onDelete={onDelete}
                    onCompareImages={onCompareImages}
                    onCreateCollage={onCreateCollage}
                />
            </div>,
        );

        expect(screen.getByText("已选 3")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "对比" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "拼图" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "创建组" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "锁定" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "删除" })).toBeInTheDocument();

        // 确认不再输出浏览器原生 title 属性
        expect(screen.getByRole("button", { name: "创建组" }).getAttribute("title")).toBeNull();

        fireEvent.click(screen.getByRole("button", { name: "创建组" }));
        expect(onCreateGroup).toHaveBeenCalledTimes(1);

        // 展开对齐下拉并触发左对齐
        fireEvent.click(document.querySelector('[data-selection-action="align-menu"]')!);
        fireEvent.click(screen.getByText("左对齐"));
        expect(onAlign).toHaveBeenCalledWith("left");

        // 展开排列下拉并触发宫格排列
        fireEvent.click(document.querySelector('[data-selection-action="arrange-menu"]')!);
        fireEvent.click(screen.getByText("宫格排列"));
        expect(onArrange).toHaveBeenCalledWith("grid");
    });

    test("仅选中 2 个节点时等距分布按钮自动置灰", () => {
        const containerRef = createRef<HTMLDivElement>();
        const nodes = [makeNode("n1"), makeNode("n2")];

        render(
            <div ref={containerRef}>
                <CanvasSelectionToolbar
                    containerRef={containerRef}
                    nodes={nodes}
                    selectedNodeIds={new Set(["n1", "n2"])}
                    viewport={{ x: 0, y: 0, k: 1 }}
                    hidden={false}
                    onAlign={vi.fn()}
                    onArrange={vi.fn()}
                    onSpread={vi.fn()}
                    onCreateGroup={vi.fn()}
                    onSetLocked={vi.fn()}
                    onDelete={vi.fn()}
                />
            </div>,
        );

        fireEvent.click(document.querySelector('[data-selection-action="align-menu"]')!);
        const distributeX = document.querySelector<HTMLButtonElement>('[data-selection-action="distribute-x"]');
        const distributeY = document.querySelector<HTMLButtonElement>('[data-selection-action="distribute-y"]');
        expect(distributeX?.disabled).toBe(true);
        expect(distributeY?.disabled).toBe(true);
    });
});
