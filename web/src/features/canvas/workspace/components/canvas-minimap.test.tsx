import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { applyCanvasLiveViewport } from "@/features/canvas/viewport/live";
import type { ViewportController } from "@/features/canvas/viewport/controller";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/shared/types/canvas";
import { CanvasMinimap } from "./canvas-minimap";

function makeNode(id: string, x: number, y: number, overrides: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `节点-${id}`,
        position: { x, y },
        width: 240,
        height: 160,
        metadata: { status: "idle" },
        ...overrides,
    };
}

function makeController(): ViewportController {
    return {
        manual: vi.fn(() => ({
            lease: { pointerId: 1, cancel: vi.fn() },
            update: vi.fn(),
            finish: vi.fn(),
        })),
    } as unknown as ViewportController;
}

describe("CanvasMinimap", () => {
    let clearRect: ReturnType<typeof vi.fn>;
    let fillRect: ReturnType<typeof vi.fn>;
    let strokeRect: ReturnType<typeof vi.fn>;
    let getContextSpy: ReturnType<typeof vi.spyOn>;

    beforeEach(() => {
        useThemeStore.setState({ theme: "dark" });
        clearRect = vi.fn();
        fillRect = vi.fn();
        strokeRect = vi.fn();
        const mockCtx = {
            clearRect,
            fillRect,
            strokeRect,
            globalAlpha: 1,
            fillStyle: "",
            strokeStyle: "",
            lineWidth: 1,
        };
        getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(() => mockCtx as unknown as CanvasRenderingContext2D);
    });

    afterEach(() => {
        getContextSpy.mockRestore();
    });

    it("初始挂载仅绘制一次静态节点矩形，不重复绘制也不在 canvas 上画第二视口框", () => {
        const container = document.createElement("div");
        const canvasContainerRef = { current: container };
        const nodes = [makeNode("n1", 0, 0), makeNode("n2", 400, 200)];
        const viewport: ViewportTransform = { x: 0, y: 0, k: 1 };

        const { container: rendered } = render(
            <CanvasMinimap
                nodes={nodes}
                viewport={viewport}
                viewportSize={{ width: 1200, height: 800 }}
                canvasContainerRef={canvasContainerRef}
                controller={makeController()}
            />,
        );

        expect(clearRect).toHaveBeenCalledTimes(1);
        expect(fillRect).toHaveBeenCalledTimes(2);
        // 无分组节点时，canvas 上 0 次 strokeRect（彻底消除旧双视口框）
        expect(strokeRect).toHaveBeenCalledTimes(0);

        const box = rendered.querySelector<HTMLDivElement>("[data-minimap-viewport-box]");
        expect(box).not.toBeNull();
        expect(box!.style.transform).toContain("translate3d(");
        expect(parseFloat(box!.style.width)).toBeGreaterThan(0);
        expect(parseFloat(box!.style.height)).toBeGreaterThan(0);
    });

    it("平移与缩放预览期间只更新 DOM 视口框 style，零 canvas 重绘", () => {
        const container = document.createElement("div");
        const canvasContainerRef = { current: container };
        const nodes = [makeNode("n1", 0, 0), makeNode("n2", 500, 300)];
        const controller = makeController();

        const { container: rendered, rerender } = render(
            <CanvasMinimap
                nodes={nodes}
                viewport={{ x: 0, y: 0, k: 1 }}
                viewportSize={{ width: 1200, height: 800 }}
                canvasContainerRef={canvasContainerRef}
                controller={controller}
            />,
        );

        expect(clearRect).toHaveBeenCalledTimes(1);
        expect(fillRect).toHaveBeenCalledTimes(2);

        const box = rendered.querySelector<HTMLDivElement>("[data-minimap-viewport-box]")!;
        const initialTransform = box.style.transform;
        const initialWidth = box.style.width;

        // 连续派发多次实时平移与缩放预览事件
        act(() => {
            applyCanvasLiveViewport(container, { x: -300, y: -150, k: 1 });
            applyCanvasLiveViewport(container, { x: -600, y: -320, k: 2 });
            applyCanvasLiveViewport(container, { x: 180, y: 90, k: 0.5 });
        });

        expect(box.style.transform).not.toBe(initialTransform);
        expect(box.style.width).not.toBe(initialWidth);
        expect(clearRect).toHaveBeenCalledTimes(1);
        expect(fillRect).toHaveBeenCalledTimes(2);
        expect(strokeRect).toHaveBeenCalledTimes(0);

        // React 提交新 viewport 或仅更新节点非几何字段（title/status）仍 0 canvas 重绘
        const nonGeomChangedNodes = [
            makeNode("n1", 0, 0, { title: "仅改标题", metadata: { status: "loading" } }),
            makeNode("n2", 500, 300),
        ];
        rerender(
            <CanvasMinimap
                nodes={nonGeomChangedNodes}
                viewport={{ x: 180, y: 90, k: 0.5 }}
                viewportSize={{ width: 1200, height: 800 }}
                canvasContainerRef={canvasContainerRef}
                controller={controller}
            />,
        );
        expect(clearRect).toHaveBeenCalledTimes(1);
        expect(fillRect).toHaveBeenCalledTimes(2);

        // 节点几何变化或主题变化时，才重绘一次静态节点层
        const movedNodes = [makeNode("n1", 120, 40), makeNode("n2", 500, 300)];
        rerender(
            <CanvasMinimap
                nodes={movedNodes}
                viewport={{ x: 180, y: 90, k: 0.5 }}
                viewportSize={{ width: 1200, height: 800 }}
                canvasContainerRef={canvasContainerRef}
                controller={controller}
            />,
        );
        expect(clearRect).toHaveBeenCalledTimes(2);
        expect(fillRect).toHaveBeenCalledTimes(4);

        act(() => {
            useThemeStore.setState({ theme: "light" });
        });
        expect(clearRect).toHaveBeenCalledTimes(3);
        expect(fillRect).toHaveBeenCalledTimes(6);
    });

    it("统一过滤折叠分组与折叠批次内的隐藏子节点，绝不在小地图中画出已折叠组内节点", () => {
        const container = document.createElement("div");
        const canvasContainerRef = { current: container };
        const group = makeNode("g1", 0, 0, { type: CanvasNodeType.Group, width: 400, height: 56, metadata: { collapsed: true } });
        const hiddenChild1 = makeNode("hc1", 20, 80, { metadata: { groupId: "g1" } });
        const hiddenChild2 = makeNode("hc2", 180, 200, { metadata: { groupId: "g1" } });
        const visibleNode = makeNode("v1", 600, 100);

        render(
            <CanvasMinimap
                nodes={[group, hiddenChild1, hiddenChild2, visibleNode]}
                viewport={{ x: 0, y: 0, k: 1 }}
                viewportSize={{ width: 1200, height: 800 }}
                canvasContainerRef={canvasContainerRef}
                controller={makeController()}
            />,
        );

        // 仅绘制 1 个分组框（strokeRect）+ 1 个可见普通节点（fillRect），绝不画 2 个折叠组隐藏子节点
        expect(strokeRect).toHaveBeenCalledTimes(1);
        expect(fillRect).toHaveBeenCalledTimes(1);
    });
});
