import { act, render } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const motionMock = vi.hoisted(() => ({
    options: null as { onUpdate?: (progress: number) => void; onComplete?: () => void } | null,
    stop: vi.fn(),
}));

vi.mock("motion", () => ({
    animate: (_from: number, _to: number, options: { onUpdate?: (progress: number) => void; onComplete?: () => void }) => {
        motionMock.options = options;
        return { stop: motionMock.stop };
    },
}));

import { CanvasNodeResizeMotionProvider, useCanvasNodeResizeStyle } from "./canvas-node-resize-motion";

function node(id: string, size: string, width: number, height: number): CanvasNodeData {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width, height, metadata: { size } };
}

function Probe({ data }: { data: CanvasNodeData }) {
    const ref = useRef<HTMLDivElement>(null);
    useCanvasNodeResizeStyle(ref, data);
    return <div ref={ref} data-testid="probe" />;
}

afterEach(() => {
    vi.unstubAllGlobals();
    motionMock.options = null;
    motionMock.stop.mockClear();
});

test("页面隐藏时结束 resize 动画并恢复提交后的几何，卸载时停止动画", () => {
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: () => undefined, removeEventListener: () => undefined }));
    const first = node("n1", "1:1", 200, 200);
    const resized = node("n1", "16:9", 300, 200);
    const view = render(
        <CanvasNodeResizeMotionProvider nodes={[first]}>
            <Probe data={first} />
        </CanvasNodeResizeMotionProvider>,
    );
    view.rerender(
        <CanvasNodeResizeMotionProvider nodes={[first, resized]}>
            <Probe data={resized} />
        </CanvasNodeResizeMotionProvider>,
    );
    const probe = view.getByTestId("probe");
    expect(probe.style.width).toBe("200px");

    act(() => {
        Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
        document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(probe.style.width).toBe("300px");
    Object.defineProperty(document, "hidden", { configurable: true, get: () => false });

    // 再次启动后卸载 provider，应通过 reset 停止动画。
    const firstAgain = node("n2", "1:1", 200, 200);
    const resizedAgain = node("n2", "16:9", 300, 200);
    const second = render(
        <CanvasNodeResizeMotionProvider nodes={[firstAgain]}>
            <Probe data={firstAgain} />
        </CanvasNodeResizeMotionProvider>,
    );
    second.rerender(
        <CanvasNodeResizeMotionProvider nodes={[firstAgain, resizedAgain]}>
            <Probe data={resizedAgain} />
        </CanvasNodeResizeMotionProvider>,
    );
    second.unmount();
    expect(motionMock.stop).toHaveBeenCalled();
});
