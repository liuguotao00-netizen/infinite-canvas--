import type { InteractionCoordinator } from "./coordinator";

/** 一个画布宿主只装配一次全局终止事件，先处理当前操作，再允许页面快捷键。 */
export function bindInteractions(interaction: InteractionCoordinator) {
    const listeners = new AbortController();
    const options = { capture: true, signal: listeners.signal };
    const cancel = () => { interaction.cancel(); };
    const interrupt = () => {
        const kind = interaction.current?.kind;
        if (kind === "camera" || kind === "agent") cancel();
    };
    for (const action of ["move", "up", "cancel"] as const) {
        window.addEventListener(`pointer${action}` as "pointermove", (event) => {
            interaction.pointer(action, {
                pointerId: event.pointerId,
                x: event.clientX,
                y: event.clientY,
                altKey: event.altKey,
                shiftKey: event.shiftKey,
            });
        }, options);
    }
    window.addEventListener("pointerdown", (event) => {
        interrupt();
        if (interaction.current?.kind === "connection-menu" && !(event.target instanceof Element && event.target.closest("[data-connection-create-menu]"))) cancel();
    }, options);
    window.addEventListener("wheel", interrupt, options);
    window.addEventListener("keydown", (event) => {
        if (event.key === "Escape" && interaction.cancel()) {
            event.preventDefault();
            event.stopImmediatePropagation();
        }
    }, options);
    for (const event of ["offline", "blur", "pagehide"]) window.addEventListener(event, cancel, options);
    document.addEventListener("visibilitychange", () => { if (document.hidden) cancel(); }, options);
    return () => { listeners.abort(); cancel(); };
}
