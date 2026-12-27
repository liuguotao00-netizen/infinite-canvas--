import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { ViewportTransform } from "@/shared/types/canvas";
import { ViewportController } from "./controller";
import { browserViewport } from "./browser";
import { InteractionCoordinator } from "../interaction/coordinator";
import { bindInteractions } from "../interaction/browser";
import { useEffect } from "react";

function setup() {
    const container = document.createElement("div");
    document.body.append(container);
    const containerRef = { current: container };
    const viewportRef = { current: { x: 0, y: 0, k: 1 } as ViewportTransform };
    const onCommit = vi.fn();
    const controller = new ViewportController(new InteractionCoordinator(), browserViewport(containerRef, viewportRef, onCommit));
    const hook = renderHook(() => {
        useEffect(() => bindInteractions(controller.interaction), []);
        return controller;
    });
    return { container, containerRef, viewportRef, onCommit, hook };
}

beforeEach(() => {
    vi.useFakeTimers();
});

afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = "";
    vi.unstubAllGlobals();
});

test("视口过渡逐帧预览，只在结束时 commit 目标视口", async () => {
    const { container, viewportRef, onCommit, hook } = setup();
    act(() => hook.result.current.transition({ x: 200, y: 100, k: 2 }, { duration: 30 }));
    expect(onCommit).not.toHaveBeenCalled();
    expect(container.dataset.canvasViewportInteracting).toBe("true");
    await vi.advanceTimersByTimeAsync(100);
    expect(onCommit).toHaveBeenCalledTimes(1);
    expect(viewportRef.current).toEqual({ x: 200, y: 100, k: 2 });
    expect(container.dataset.canvasViewportInteracting).toBeUndefined();
    hook.unmount();
});

test("reduced-motion 直接提交，不启动逐帧动画", () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    const { viewportRef, onCommit, hook } = setup();
    act(() => hook.result.current.transition({ x: 50, y: 60, k: 1.5 }, { duration: 500 }));
    expect(onCommit).toHaveBeenCalledWith({ x: 50, y: 60, k: 1.5 });
    expect(viewportRef.current).toEqual({ x: 50, y: 60, k: 1.5 });
    hook.unmount();
});

test("用户手势中断动画并提交当前 live 视口", async () => {
    const { viewportRef, onCommit, hook } = setup();
    act(() => hook.result.current.transition({ x: 1000, y: 0, k: 1 }, { duration: 500 }));
    await vi.advanceTimersByTimeAsync(64);
    act(() => {
        window.dispatchEvent(new PointerEvent("pointerdown"));
    });
    expect(onCommit).toHaveBeenCalledTimes(1);
    expect(viewportRef.current.x).toBeLessThan(1000);
    const committedX = viewportRef.current.x;
    await vi.advanceTimersByTimeAsync(600);
    expect(onCommit).toHaveBeenCalledTimes(1);
    expect(viewportRef.current.x).toBe(committedX);
    hook.unmount();
});

test("新命令覆盖 Agent 镜头，迟到帧不能抢回镜头，默认 220ms 结束", () => {
    const frames: FrameRequestCallback[] = [];
    const commit = vi.fn();
    let view = { x: 0, y: 0, k: 1 };
    const controller = new ViewportController(new InteractionCoordinator(), {
        read: () => view,
        preview: (next) => { view = next; },
        commit,
        frame: (callback) => { frames.push(callback); return vi.fn(); },
    });
    const target = { x: -100, y: 50, k: 2 };
    controller.transition({ ...view, x: 100 }, { agent: true });
    const late = frames.shift()!;
    controller.transition(target);
    frames.shift()!(40);
    frames.shift()!(259);
    late(800);
    expect(commit).not.toHaveBeenCalled();
    expect(view.x).toBeLessThan(0);
    frames.shift()!(260);
    expect(commit).toHaveBeenCalledExactlyOnceWith(target);
    controller.transition({ ...target, x: 100 });
    const pan = controller.manual("pan", 4, vi.fn())!;
    pan.update({ ...target, x: 30 });
    pan.finish();
    for (const frame of frames) frame(999);
    expect(view.x).toBe(30);
    expect(controller.interaction.current).toBeUndefined();
});
