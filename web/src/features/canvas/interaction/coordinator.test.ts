import { expect, test, vi } from "vitest";
import { InteractionCoordinator } from "./coordinator";
import { bindInteractions } from "./browser";
import { guardZoom, observeCanvasEditorWheelZoom } from "../viewport/browser";

test("互斥、不同项目隔离、错误指针和复用编号的旧回调不释放新手势", () => {
    const a = new InteractionCoordinator(), b = new InteractionCoordinator();
    const cancel = vi.fn();
    const drag = a.begin("drag", 2, { cancel })!;
    expect(a.begin("agent", null, { cancel })).toBeUndefined();
    expect(a.begin("resize", 3, { cancel })).toBeUndefined();
    const other = b.begin("connection", 2, { cancel })!;
    a.pointer("cancel", { pointerId: 3, x: 0, y: 0 });
    expect(drag.active()).toBe(true);
    a.pointer("cancel", { pointerId: 2, x: 0, y: 0 });
    const resize = a.begin("resize", 2, { cancel })!;
    expect(drag.cancel()).toBe(false);
    expect(drag.end()).toBe(false);
    expect(resize.active() && other.active()).toBe(true);
    expect(cancel).toHaveBeenCalledTimes(1);
});

test("Esc 被操作独占；失焦和卸载各清理一次，卸载后不响应", () => {
    const owner = new InteractionCoordinator();
    const unbind = bindInteractions(owner);
    const cancel = vi.fn();
    owner.begin("selection", 1, { cancel });
    const esc = () => window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }));
    expect(esc()).toBe(false);
    expect(esc()).toBe(true);
    owner.begin("pan", 3, { cancel });
    window.dispatchEvent(new Event("blur"));
    owner.begin("connection-menu", null, { cancel });
    unbind();
    owner.begin("drag", 1, { cancel });
    expect(esc()).toBe(true);
    expect(cancel).toHaveBeenCalledTimes(3);
});

test("子元素失焦（如关闭搜索弹窗/浮层）不误杀进行中的 camera 镜头动画，窗口自身失焦仍会取消", () => {
    const owner = new InteractionCoordinator();
    const unbind = bindInteractions(owner);
    const cancel = vi.fn();
    const input = document.createElement("input");
    document.body.appendChild(input);
    try {
        const lease = owner.begin("camera", null, { cancel })!;
        input.dispatchEvent(new FocusEvent("blur"));
        expect(lease.active()).toBe(true);
        expect(cancel).not.toHaveBeenCalled();

        window.dispatchEvent(new Event("blur"));
        expect(lease.active()).toBe(false);
        expect(cancel).toHaveBeenCalledTimes(1);
    } finally {
        input.remove();
        unbind();
    }
});

test.each(["textarea", "dialog"]) ("%s 中只拦截组合滚轮", (type) => {
    const el = document.createElement(type);
    if (type === "dialog") el.setAttribute("role", type);
    el.addEventListener("wheel", guardZoom);
    for (const key of ["metaKey", "ctrlKey"]) expect(el.dispatchEvent(new WheelEvent("wheel", { cancelable: true, [key]: true }))).toBe(false);
    expect(el.dispatchEvent(new WheelEvent("wheel", { cancelable: true }))).toBe(true);
});

test("guardZoom 不吞掉 data-canvas-wheel-intent 双指缩放；observeCanvasEditorWheelZoom 拦截放大弹窗误缩放", () => {
    const textPreview = document.createElement("div");
    textPreview.setAttribute("data-canvas-wheel-intent", "");
    document.body.appendChild(textPreview);
    const wheelOnText = new WheelEvent("wheel", { cancelable: true, ctrlKey: true, bubbles: true });
    Object.defineProperty(wheelOnText, "target", { value: textPreview });
    expect(guardZoom(wheelOnText)).toBe(false);
    textPreview.remove();

    const modal = document.createElement("div");
    modal.className = "canvas-prompt-editor-modal";
    const editor = document.createElement("div");
    modal.appendChild(editor);
    document.body.appendChild(modal);
    const stop = observeCanvasEditorWheelZoom(editor);
    expect(editor.dispatchEvent(new WheelEvent("wheel", { cancelable: true, metaKey: true, bubbles: true }))).toBe(false);
    expect(editor.dispatchEvent(new WheelEvent("wheel", { cancelable: true, bubbles: true }))).toBe(true);
    stop();
    modal.remove();
});
