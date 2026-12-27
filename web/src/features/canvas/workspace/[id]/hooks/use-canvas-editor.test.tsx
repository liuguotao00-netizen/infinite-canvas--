import { StrictMode } from "react";
import { act, renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";
import { useCanvasEditor } from "./use-canvas-editor";
import type { CanvasPageState } from "./use-canvas-page-state";

function page(id: string) {
    const project = { id, nodes: [{ id: "a", type: CanvasNodeType.Image, metadata: { storageKey: "resource:a" } }], connections: [] } as unknown as CanvasProject;
    return {
        projectId: id, currentProject: project, projectLoaded: true, hydrated: true, authReady: true, authUser: { id: "user" },
        readCurrentProject: () => project, commitProjectPatch: vi.fn(() => null),
        containerRef: { current: document.createElement("div") }, viewportRef: { current: { x: 0, y: 0, k: 1 } },
        setViewport: vi.fn(), historyPausedRef: { current: false }, selectedNodeIdsRef: { current: new Set(["a"]) },
    };
}

test("StrictMode 只激活加载完成的项目，复用最新端口，切换销毁后旧手势、异步回调与相机不再提交", async () => {
    const a = page("a");
    const b = page("b");
    const { result, rerender, unmount } = renderHook((props: typeof a) => useCanvasEditor(props as unknown as CanvasPageState), {
        wrapper: StrictMode, initialProps: { ...a, projectLoaded: false },
    });
    expect(result.current).toBeNull();
    rerender(a);
    const first = result.current!;
    const latest = page("a");
    rerender(latest);
    expect(result.current).toBe(first);
    first.editor.tools.run("lock");
    expect(a.commitProjectPatch).not.toHaveBeenCalled();
    expect(latest.commitProjectPatch).toHaveBeenCalledOnce();
    const cancel = vi.fn();
    const old = first.editor.interaction.begin("drag", 3, { cancel })!;
    const late = Promise.resolve().then(() => first.editor.appendDerived(a.currentProject.nodes[0], [{ ...a.currentProject.nodes[0], id: "child" }]));
    rerender(b);
    expect(first.signal.aborted).toBe(true);
    expect(cancel).toHaveBeenCalledOnce();
    expect(await late).toBe(false);
    expect(first.editor.viewport.set({ x: 1, y: 1, k: 1 })).toBe(false);
    expect(first.editor.tools.run("lock")).toBe(false);
    expect(latest.commitProjectPatch).toHaveBeenCalledOnce();
    const second = result.current!;
    const lease = second.editor.interaction.begin("drag", 3, { cancel })!;
    expect(old.cancel()).toBe(false);
    expect(lease.active()).toBe(true);
    act(() => { window.dispatchEvent(new Event("blur")); });
    expect(lease.active()).toBe(false);
    expect(cancel).toHaveBeenCalledTimes(2);
    rerender({ ...b, projectLoaded: false });
    expect(result.current).toBeNull();
    expect(second.editor.tools.run("lock")).toBe(false);
    rerender(b);
    const final = result.current!;
    expect(final.editor).not.toBe(second.editor);
    unmount();
    expect(final.signal.aborted).toBe(true);
    expect(final.editor.tools.run("lock")).toBe(false);
    expect(b.commitProjectPatch).not.toHaveBeenCalled();
});
