import { expect, test, vi } from "vitest";
import { InteractionCoordinator } from "./coordinator";
import { bindInteractions } from "./browser";
import { guardZoom } from "../viewport/browser";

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

test.each(["textarea", "dialog"]) ("%s 中只拦截组合滚轮", (type) => {
    const el = document.createElement(type);
    if (type === "dialog") el.setAttribute("role", type);
    el.addEventListener("wheel", guardZoom);
    for (const key of ["metaKey", "ctrlKey"]) expect(el.dispatchEvent(new WheelEvent("wheel", { cancelable: true, [key]: true }))).toBe(false);
    expect(el.dispatchEvent(new WheelEvent("wheel", { cancelable: true }))).toBe(true);
});
