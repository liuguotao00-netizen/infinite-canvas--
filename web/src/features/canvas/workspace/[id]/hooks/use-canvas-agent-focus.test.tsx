import { browserViewport } from "@/features/canvas/viewport/browser";
import { ViewportController } from "@/features/canvas/viewport/controller";
import { InteractionCoordinator } from "@/features/canvas/interaction/coordinator";
import { bindInteractions } from "@/features/canvas/interaction/browser";
import { useEffect } from "react";
import { renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { useCanvasStore } from "@/features/canvas";
import { persistCanvasAgentCameraFollow } from "@/features/canvas/lib/canvas-agent-camera-follow";
import { agentNodeEntranceDelay, clearAgentCanvasEntrance } from "@/features/canvas/lib/canvas-agent-entrance";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasProject, type ViewportTransform } from "@/shared/types/canvas";
import { useCanvasAgentFocus } from "./use-canvas-agent-focus";

function node(id: string, x: number, y: number, extra: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return { id, type: CanvasNodeType.Text, title: id, position: { x, y }, width: 200, height: 120, metadata: {}, ...extra };
}

function setProject(projectId: string, nodes: CanvasNodeData[], connections: CanvasConnection[] = []) {
    const project = {
        id: projectId,
        title: "agent-focus",
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
        nodes,
        connections,
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
    } as unknown as CanvasProject;
    useCanvasStore.setState((state) => ({ projects: [...state.projects.filter((item) => item.id !== projectId), project] }));
}

function createPage(projectId: string, viewport: ViewportTransform) {
    const container = document.createElement("div");
    container.setAttribute("data-canvas-viewport", "");
    container.getBoundingClientRect = () => ({ left: 0, top: 0, right: 1000, bottom: 800, width: 1000, height: 800, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;
    document.body.append(container);
    const containerRef = { current: container };
    const viewportRef = { current: viewport };
    const nodesRef = { current: [] as CanvasNodeData[] };
    const setViewport = vi.fn();
    const setSelectedNodeIds = vi.fn();
    const setSelectedConnectionId = vi.fn();
    const setContextMenu = vi.fn();
    const setDialogNodeId = vi.fn();
    const setToolbarNodeId = vi.fn();
    const page = {
        controller: new ViewportController(new InteractionCoordinator(), browserViewport(containerRef, viewportRef, setViewport)),
        projectId,
        containerRef,
        viewportRef,
        nodesRef,
        setViewport,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setContextMenu,
        setDialogNodeId,
        setToolbarNodeId,
    };
    return { page, container, nodesRef, setViewport, setSelectedNodeIds, viewportRef };
}

beforeEach(() => {
    vi.useFakeTimers();
    window.localStorage.clear();
    clearAgentCanvasEntrance();
    useCanvasStore.setState({ projects: [] });
});
afterEach(() => {
    vi.useRealTimers();
    window.localStorage.clear();
    document.body.innerHTML = "";
    clearAgentCanvasEntrance();
    useCanvasStore.setState({ projects: [] });
});

test("Agent 新建节点后自动聚焦并选中", async () => {
    const a = node("a", 0, 0);
    setProject("p1", [a]);
    const { page, container, nodesRef, setViewport, setSelectedNodeIds } = createPage("p1", { x: 0, y: 0, k: 1 });
    nodesRef.current = [a];
    renderHook(() => useTestFocus(page));
    const created = node("created", 3000, 2000);
    nodesRef.current = [a, created];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => {
        setProject("p1", [a, created]);
    });
    expect(agentNodeEntranceDelay("created")).not.toBeNull();
    await vi.advanceTimersByTimeAsync(1500);
    expect(setViewport).toHaveBeenCalled();
    const target = setViewport.mock.calls[0][0] as ViewportTransform;
    expect(target.k).toBeGreaterThanOrEqual(0.05);
    expect(setSelectedNodeIds).toHaveBeenCalled();
    const firstSelection = setSelectedNodeIds.mock.calls[0][0] as Set<string>;
    expect([...firstSelection]).toEqual(["created"]);
    container.remove();
});

test("Agent 只更新可见节点与进度 metadata 时不移动镜头", async () => {
    const visible = node("a", 100, 100);
    setProject("p1", [visible]);
    const { page, container, nodesRef, setViewport, setSelectedNodeIds } = createPage("p1", { x: 0, y: 0, k: 1 });
    nodesRef.current = [visible];
    renderHook(() => useTestFocus(page));

    const progress = node("a", 100, 100, { metadata: { status: "loading", taskProgress: 80 } as CanvasNodeData["metadata"] });
    nodesRef.current = [progress];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => setProject("p1", [progress]));
    await vi.advanceTimersByTimeAsync(300);
    expect(setViewport).not.toHaveBeenCalled();
    expect(setSelectedNodeIds).not.toHaveBeenCalled();

    const renamed = { ...progress, title: "标题更新" };
    nodesRef.current = [renamed];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => setProject("p1", [renamed]));
    await vi.advanceTimersByTimeAsync(300);
    expect(setViewport).not.toHaveBeenCalled();
    container.remove();
});

test("用户手势立即中断镜头动画，不再提交目标视口", async () => {
    const a = node("a", 0, 0);
    setProject("p1", [a]);
    const { page, container, nodesRef, setViewport } = createPage("p1", { x: 0, y: 0, k: 1 });
    nodesRef.current = [a];
    renderHook(() => useTestFocus(page));
    const created = node("created", 3000, 2000);
    nodesRef.current = [a, created];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => setProject("p1", [a, created]));
    await vi.advanceTimersByTimeAsync(220);
    window.dispatchEvent(new PointerEvent("pointerdown"));
    const callsAfterCancel = setViewport.mock.calls.length;
    expect(callsAfterCancel).toBe(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(setViewport.mock.calls.length).toBe(callsAfterCancel);
    container.remove();
});

test("页面隐藏会清理镜头聚焦", async () => {
    const a = node("a", 0, 0);
    setProject("p1", [a]);
    const first = createPage("p1", { x: 0, y: 0, k: 1 });
    first.nodesRef.current = [a];
    renderHook(() => useTestFocus(first.page));
    const created = node("created", 3000, 2000);
    first.nodesRef.current = [a, created];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => setProject("p1", [a, created]));
    const hiddenDescriptor = Object.getOwnPropertyDescriptor(document, "hidden");
    Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(300);
    expect(first.setViewport).not.toHaveBeenCalled();
    Object.defineProperty(document, "hidden", hiddenDescriptor ?? { configurable: true, get: () => false });
    first.container.remove();
});

test("切换项目会清理未执行的镜头聚焦", async () => {
    const a = node("a", 0, 0);
    setProject("p1", [a]);
    const first = createPage("p1", { x: 0, y: 0, k: 1 });
    first.nodesRef.current = [a];
    const view = renderHook(() => useTestFocus(first.page));
    const created = node("created", 3000, 2000);
    first.nodesRef.current = [a, created];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => setProject("p1", [a, created]));
    first.page.projectId = "p2";
    view.rerender();
    await vi.advanceTimersByTimeAsync(300);
    expect(first.setViewport).not.toHaveBeenCalled();
    first.container.remove();
});

test("关闭镜头跟随开关后仅轻闪提示目标节点，不移动视口且不修改选区", async () => {
    persistCanvasAgentCameraFollow(false);
    const a = node("a", 0, 0);
    setProject("p1", [a]);
    const { page, container, nodesRef, setViewport, setSelectedNodeIds } = createPage("p1", { x: 0, y: 0, k: 1 });
    const createdEl = document.createElement("div");
    createdEl.setAttribute("data-node-id", "created");
    container.appendChild(createdEl);
    nodesRef.current = [a];
    renderHook(() => useTestFocus(page));

    const created = node("created", 3000, 2000);
    nodesRef.current = [a, created];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => {
        setProject("p1", [a, created]);
    });
    await vi.advanceTimersByTimeAsync(220);

    expect(setViewport).not.toHaveBeenCalled();
    expect(setSelectedNodeIds).not.toHaveBeenCalled();
    expect(createdEl.dataset.agentFocusPulse).toBe("true");

    await vi.advanceTimersByTimeAsync(1000);
    expect(createdEl.dataset.agentFocusPulse).toBeUndefined();
    container.remove();
});

test("镜头飞行途中关闭跟随开关会立即中断飞行", async () => {
    const a = node("a", 0, 0);
    setProject("p1", [a]);
    const { page, container, nodesRef, setViewport } = createPage("p1", { x: 0, y: 0, k: 1 });
    nodesRef.current = [a];
    renderHook(() => useTestFocus(page));

    const created = node("created", 3000, 2000);
    nodesRef.current = [a, created];
    runWithCanvasChangeOrigin({ kind: "agent" }, () => {
        setProject("p1", [a, created]);
    });
    await vi.advanceTimersByTimeAsync(220);
    persistCanvasAgentCameraFollow(false);
    const callsAfterDisable = setViewport.mock.calls.length;
    expect(callsAfterDisable).toBe(1);
    await vi.advanceTimersByTimeAsync(1000);
    expect(setViewport.mock.calls.length).toBe(callsAfterDisable);
    container.remove();
});

function useTestFocus(page: ReturnType<typeof createPage>["page"]) {
    useEffect(() => bindInteractions(page.controller.interaction), [page]);
    useCanvasAgentFocus(page as never, page.controller);
}
