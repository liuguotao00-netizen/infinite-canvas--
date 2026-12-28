// @vitest-environment jsdom
import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { buildCanvasConnectionPathD, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { canvasConnectionDraftPath, canvasConnectionPath, ConnectionPath } from "./canvas-connections";
import { CanvasZoomControls } from "./canvas-zoom-controls";

function makeNode(id: string, x: number, y: number): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: id,
        position: { x, y },
        width: 200,
        height: 100,
        metadata: {},
    };
}

describe("canvas-connections 三层渲染几何统一与端点重连手柄", () => {
    const from = makeNode("node-a", 0, 50);
    const to = makeNode("node-b", 400, 200);
    const connection: CanvasConnection = { id: "conn-1", fromNodeId: "node-a", toNodeId: "node-b" };

    it.each<CanvasConnectionStyle>(["bezier", "step", "straight"])(
        "canvasConnectionPath 与 canvasConnectionDraftPath 在 %s 线型下统一委派 buildCanvasConnectionPathD",
        (style) => {
            const expected = buildCanvasConnectionPathD(200, 100, 400, 250, style);
            expect(canvasConnectionPath(from, to, style).pathD).toBe(expected);
            expect(
                canvasConnectionDraftPath(from, { handleType: "source", worldX: 400, worldY: 250 }, to, style),
            ).toBe(expected);
            expect(
                canvasConnectionDraftPath(to, { handleType: "target", worldX: 200, worldY: 100 }, from, style),
            ).toBe(expected);
        },
    );

    it.each<CanvasConnectionStyle>(["bezier", "step", "straight"])(
        "ConnectionPath 按 %s 线型渲染对应 SVG path",
        (style) => {
            const expectedD = buildCanvasConnectionPathD(200, 100, 400, 250, style);
            const { container } = render(
                <svg>
                    <ConnectionPath
                        connection={connection}
                        from={from}
                        to={to}
                        active={false}
                        connectionStyle={style}
                        onSelect={vi.fn()}
                    />
                </svg>,
            );
            const paths = container.querySelectorAll('path[data-connection-id="conn-1"]');
            expect(paths.length).toBeGreaterThanOrEqual(2);
            paths.forEach((pathEl) => {
                expect(pathEl.getAttribute("d")).toBe(expectedD);
            });
        },
    );

    it("非只读选中边渲染 source 与 target 两个重连手柄，pointerDown 阻止冒泡并触发 onReconnectStart", () => {
        const onReconnectStart = vi.fn();
        const onOuterPointerDown = vi.fn();
        const { container } = render(
            <div onPointerDown={onOuterPointerDown}>
                <svg>
                    <ConnectionPath
                        connection={connection}
                        from={from}
                        to={to}
                        active
                        connectionStyle="step"
                        onSelect={vi.fn()}
                        onReconnectStart={onReconnectStart}
                    />
                </svg>
            </div>,
        );

        const sourceHandle = container.querySelector('[data-connection-reconnect-handle="source"]');
        const targetHandle = container.querySelector('[data-connection-reconnect-handle="target"]');
        expect(sourceHandle).not.toBeNull();
        expect(targetHandle).not.toBeNull();
        expect(sourceHandle?.getAttribute("cx")).toBe("200");
        expect(sourceHandle?.getAttribute("cy")).toBe("100");
        expect(targetHandle?.getAttribute("cx")).toBe("400");
        expect(targetHandle?.getAttribute("cy")).toBe("250");

        fireEvent.pointerDown(sourceHandle!);
        fireEvent.pointerDown(targetHandle!);

        expect(onOuterPointerDown).not.toHaveBeenCalled();
        expect(onReconnectStart).toHaveBeenCalledTimes(2);
        expect(onReconnectStart.mock.calls[0]?.[1]).toBe(connection);
        expect(onReconnectStart.mock.calls[0]?.[2]).toBe("source");
        expect(onReconnectStart.mock.calls[1]?.[1]).toBe(connection);
        expect(onReconnectStart.mock.calls[1]?.[2]).toBe("target");
    });

    it("reconnecting 态降级为半透明虚线提示（即使 hover-only），并隐藏光束与端点重连手柄", () => {
        const { container } = render(
            <svg>
                <ConnectionPath
                    connection={connection}
                    from={from}
                    to={to}
                    active
                    reconnecting
                    visualMode="hover-only"
                    connectionStyle="straight"
                    onSelect={vi.fn()}
                    onReconnectStart={vi.fn()}
                />
            </svg>,
        );

        const visualGroup = container.querySelector('[data-connection-visual][data-connection-reconnecting="true"]');
        expect(visualGroup).not.toBeNull();
        const visualPath = visualGroup?.querySelector('path[data-connection-id="conn-1"]');
        expect(visualPath?.getAttribute("stroke-opacity")).toBe("0.22");
        expect(visualPath?.getAttribute("stroke-dasharray")).toBe("4 4");
        expect(container.querySelector("[data-connection-beam]")).toBeNull();
        expect(container.querySelector("[data-connection-reconnect-handle]")).toBeNull();
    });

    it("只读态即使选中也不渲染端点重连手柄", () => {
        const { container } = render(
            <svg>
                <ConnectionPath
                    connection={connection}
                    from={from}
                    to={to}
                    active
                    readOnly
                    onSelect={vi.fn()}
                    onReconnectStart={vi.fn()}
                />
            </svg>,
        );

        expect(container.querySelector("[data-connection-reconnect-handle]")).toBeNull();
    });
});

describe("CanvasZoomControls 连线样式切换按钮", () => {
    it("点击连线样式按钮按 bezier -> step -> straight -> bezier 循环切换并更新提示", () => {
        const onChange = vi.fn();
        const { container, rerender } = render(
            <CanvasZoomControls
                scale={1}
                onScaleChange={vi.fn()}
                connectionStyle="bezier"
                onConnectionStyleChange={onChange}
            />,
        );

        const button = container.querySelector<HTMLButtonElement>("[data-canvas-connection-style]");
        expect(button).not.toBeNull();
        expect(button?.dataset.canvasConnectionStyle).toBe("bezier");
        expect(button?.getAttribute("aria-label")).toBe("连线样式：曲线（点击切换折线）");
        fireEvent.click(button!);
        expect(onChange).toHaveBeenLastCalledWith("step");

        rerender(
            <CanvasZoomControls
                scale={1}
                onScaleChange={vi.fn()}
                connectionStyle="step"
                onConnectionStyleChange={onChange}
            />,
        );
        expect(button?.dataset.canvasConnectionStyle).toBe("step");
        expect(button?.getAttribute("aria-label")).toBe("连线样式：折线（点击切换直线）");
        fireEvent.click(button!);
        expect(onChange).toHaveBeenLastCalledWith("straight");

        rerender(
            <CanvasZoomControls
                scale={1}
                onScaleChange={vi.fn()}
                connectionStyle="straight"
                onConnectionStyleChange={onChange}
            />,
        );
        expect(button?.dataset.canvasConnectionStyle).toBe("straight");
        expect(button?.getAttribute("aria-label")).toBe("连线样式：直线（点击切换曲线）");
        fireEvent.click(button!);
        expect(onChange).toHaveBeenLastCalledWith("bezier");
    });
});
