// @vitest-environment jsdom
import React from "react";
import { act, fireEvent, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { InteractionCoordinator } from "@/features/canvas/interaction/coordinator";
import { subscribeCanvasAlignmentGuides } from "@/features/canvas/viewport/live";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasAlignmentOverlay } from "../utils/canvas-alignment";
import {
    CanvasAlignmentQueryProvider,
    useCanvasAlignmentQueryPort,
    type CanvasAlignmentQueryPort,
    type CanvasAlignmentQuerySnapshot,
} from "./canvas-alignment-query-context";
import { CanvasInteractionContext } from "./mfncanvas";
import { useCanvasNodeResize } from "./use-canvas-node-resize";

function makeNode(id: string, x: number, y: number, width = 240, height = 160, type = CanvasNodeType.Text): CanvasNodeData {
    return { id, type, title: id, position: { x, y }, width, height, metadata: {} };
}

describe("CanvasAlignmentQueryProvider & useCanvasNodeResize", () => {
    beforeEach(() => {
        vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
            cb(16);
            return 1;
        });
        vi.spyOn(window, "cancelAnimationFrame").mockImplementation(() => undefined);
    });

    afterEach(() => {
        vi.restoreAllMocks();
    });

    test("CanvasAlignmentQueryProvider 保持 Object.is 永久恒等引用，snapshot 频繁刷新不触发 memo 子树重渲染", () => {
        let childRenderCount = 0;
        const ports: Array<CanvasAlignmentQueryPort | null> = [];

        const MemoChild = React.memo(function MemoChild() {
            childRenderCount += 1;
            const port = useCanvasAlignmentQueryPort();
            ports.push(port);
            return <div data-testid="child" />;
        });

        const node1 = makeNode("n1", 0, 0);
        const node2 = makeNode("n2", 500, 0);
        const container = document.createElement("div");

        const snap1: CanvasAlignmentQuerySnapshot = {
            nodes: [node1],
            viewport: { x: 0, y: 0, k: 1 },
            size: { width: 1000, height: 800 },
            container,
        };
        const snap2: CanvasAlignmentQuerySnapshot = {
            nodes: [node1, node2],
            viewport: { x: 100, y: 50, k: 1.5 },
            size: { width: 1200, height: 900 },
            container,
        };

        const { rerender } = render(
            <CanvasAlignmentQueryProvider snapshot={snap1}>
                <MemoChild />
            </CanvasAlignmentQueryProvider>,
        );
        expect(childRenderCount).toBe(1);
        expect(ports[0]?.readSnapshot()).toBe(snap1);

        rerender(
            <CanvasAlignmentQueryProvider snapshot={snap2}>
                <MemoChild />
            </CanvasAlignmentQueryProvider>,
        );
        // Context value 恒等，memo 子组件 0 次额外重渲染，但按需 readSnapshot 读到最新 snap2！
        expect(childRenderCount).toBe(1);
        expect(ports[0]?.readSnapshot()).toBe(snap2);
    });

    test("缩放期间启用吸附与 Leafer 实时参考线，按 Alt 实时取消且松手零回弹", () => {
        const interaction = new InteractionCoordinator();
        const container = document.createElement("div");
        document.body.append(container);
        const active = makeNode("m", 0, 0, 240, 160);
        const peer = makeNode("p", 300, 0, 100, 160); // left = 300
        const onResize = vi.fn();
        const receivedOverlays: Array<CanvasAlignmentOverlay | null> = [];
        const unsubscribe = subscribeCanvasAlignmentGuides(container, (overlay) => receivedOverlays.push(overlay));

        function Harness() {
            const handleResizeDown = useCanvasNodeResize(active, 1, onResize, false);
            return (
                <div data-node-id={active.id} style={{ width: "240px", height: "160px", transform: "translate(0px, 0px)" }}>
                    <button
                        type="button"
                        data-testid="handle-br"
                        onPointerDown={(e) => handleResizeDown(e, "bottom-right")}
                    />
                </div>
            );
        }

        const snapshot: CanvasAlignmentQuerySnapshot = {
            nodes: [active, peer],
            viewport: { x: 0, y: 0, k: 1 },
            size: { width: 1000, height: 800 },
            container,
        };

        const { getByTestId, unmount } = render(
            <CanvasInteractionContext value={interaction}>
                <CanvasAlignmentQueryProvider snapshot={snapshot}>
                    <Harness />
                </CanvasAlignmentQueryProvider>
            </CanvasInteractionContext>,
        );

        const handle = getByTestId("handle-br");
        const nodeEl = handle.closest<HTMLElement>("[data-node-id]")!;

        // 1. 拖动 bottom-right 增加 57px（raw width=297，距 peer.left=300 差 3px <= 7px）=> 吸附到 width=300
        fireEvent.pointerDown(handle, { button: 0, isPrimary: true, pointerId: 1, clientX: 240, clientY: 160 });
        act(() => {
            interaction.pointer("move", { pointerId: 1, x: 297, y: 160, altKey: false });
        });
        expect(nodeEl.style.width).toBe("300px");
        expect(receivedOverlays.at(-1)?.lines.some((l) => l.orientation === "vertical" && l.position === 300)).toBe(true);

        // 2. 鼠标静止时按下 Alt => 立即取消吸附（回到 297px）并清空参考线
        act(() => {
            window.dispatchEvent(new KeyboardEvent("keydown", { key: "Alt" }));
        });
        expect(nodeEl.style.width).toBe("297px");
        expect(receivedOverlays.at(-1)).toBeNull();

        // 3. 松开 Alt => 立即恢复吸附到 300px 并重新推送参考线
        act(() => {
            window.dispatchEvent(new KeyboardEvent("keyup", { key: "Alt" }));
        });
        expect(nodeEl.style.width).toBe("300px");
        expect(receivedOverlays.at(-1)?.lines.some((l) => l.position === 300)).toBe(true);

        // 4. 再次按住 Alt 并直接松手提交 => 严格提交 297px（零回弹！）并清空参考线
        act(() => {
            window.dispatchEvent(new KeyboardEvent("keydown", { key: "Alt" }));
            interaction.pointer("up", { pointerId: 1, x: 297, y: 160, altKey: true });
        });
        expect(onResize).toHaveBeenCalledWith("m", 297, 160, { x: 0, y: 0 });
        expect(receivedOverlays.at(-1)).toBeNull();

        // 5. 不按 Alt 正常松手提交 => 提交吸附后的精确 300px
        onResize.mockClear();
        fireEvent.pointerDown(handle, { button: 0, isPrimary: true, pointerId: 2, clientX: 240, clientY: 160 });
        act(() => {
            interaction.pointer("move", { pointerId: 2, x: 297, y: 160, altKey: false });
            interaction.pointer("up", { pointerId: 2, x: 297, y: 160, altKey: false });
        });
        expect(onResize).toHaveBeenCalledWith("m", 300, 160, { x: 0, y: 0 });
        expect(receivedOverlays.at(-1)).toBeNull();

        unsubscribe();
        unmount();
        container.remove();
    });
});
