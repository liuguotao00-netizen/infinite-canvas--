import type { ViewportTransform } from "@/shared/types/canvas";
import { applyCanvasLiveViewport, setCanvasGestureActive } from "./live";
import type { ViewportPorts } from "./controller";

/** 浏览器只负责时钟和渲染，预览写入页面已有的实时坐标引用。 */
export function browserViewport(container: { current: HTMLDivElement | null }, view: { current: ViewportTransform }, commit: ViewportPorts["commit"]): ViewportPorts {
    let notified = 0;
    return {
        read: () => view.current,
        commit,
        reducedMotion: () => !container.current || Boolean(window.matchMedia?.("(prefers-reduced-motion: reduce)").matches),
        frame(callback) {
            const id = requestAnimationFrame(callback);
            return () => cancelAnimationFrame(id);
        },
        preview(next, active) {
            view.current = next;
            const now = performance.now();
            const notify = !active || now - notified >= 32;
            setCanvasGestureActive(container.current, "canvasViewportInteracting", active);
            applyCanvasLiveViewport(container.current, next, notify);
            if (notify) notified = now;
        },
    };
}

const protectedWheel = "input,textarea,select,[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom],[data-canvas-wheel-scroll],[data-canvas-resource-mention-menu],[role='textbox'],[role='dialog'],[role='menu'],[role='listbox'],.ant-modal-root,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown,.canvas-image-settings-popover";

const CANVAS_WHEEL_INTENT_SELECTOR = "[data-canvas-wheel-intent]";
const CANVAS_WHEEL_POPUP_SELECTOR = ".ant-modal,.ant-popover,.ant-dropdown,.ant-select-dropdown,.ant-picker-dropdown,[role='dialog'],[role='menu'],[role='listbox'],[data-canvas-resource-mention-menu]";
const CANVAS_EDITOR_ZOOM_SCOPE_SELECTOR = "[data-canvas-viewport],[data-canvas-node-panel],.canvas-prompt-editor-modal";

export function canvasWheelIntentTarget(target: Element | null) {
    if (target?.closest(CANVAS_WHEEL_POPUP_SELECTOR) || target?.closest("input,select")) return null;
    return target?.closest(CANVAS_WHEEL_INTENT_SELECTOR) ?? null;
}

/** 节点面板与视口同级，仅允许命中当前画布的面板。 */
export function canvasWheelBelongsToViewport(target: Element | null, viewport: HTMLElement) {
    if (!target) return false;
    if (viewport.contains(target)) return true;
    let host = target.closest("[data-canvas-node-panel]")?.parentElement;
    while (host) {
        const viewports = host.querySelectorAll("[data-canvas-viewport]");
        if (viewports.length) return viewports.length === 1 && viewports[0] === viewport;
        host = host.parentElement;
    }
    return false;
}

/** 在提示词和浮层上拦截浏览器缩放，不把组合滚轮交给画布或选中图片。 */
export function guardZoom(event: WheelEvent) {
    if (!(event.ctrlKey || event.metaKey) || !(event.target instanceof Element) || !event.target.closest(protectedWheel)) return false;
    event.preventDefault();
    return true;
}

/** Portal 挂载的提示词编辑器与放大弹窗同样需要非 passive 守卫，防止 Cmd/Ctrl+滚轮缩放整个网页。 */
export function observeCanvasEditorWheelZoom(container: HTMLElement) {
    const guard = (event: WheelEvent) => {
        if ((event.ctrlKey || event.metaKey) && container.closest(CANVAS_EDITOR_ZOOM_SCOPE_SELECTOR)) {
            event.preventDefault();
        }
    };
    container.addEventListener("wheel", guard, { passive: false, capture: true });
    return () => container.removeEventListener("wheel", guard, true);
}
