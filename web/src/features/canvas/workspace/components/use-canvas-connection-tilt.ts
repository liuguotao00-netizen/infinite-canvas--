import { useLayoutEffect, type RefObject } from "react";

import { canvasConnectionTilt } from "@/features/canvas/lib/canvas-connection-tilt";

/** 目标节点被连线靠近时，用 rAF 直接写 CSS 变量做 3D 倾斜与高光，不触发 React 重渲染。 */
export function useCanvasConnectionTilt(nodeRef: RefObject<HTMLDivElement | null>, shellRef: RefObject<HTMLDivElement | null>, initial: ReturnType<typeof canvasConnectionTilt>) {
    const active = Boolean(initial);
    const rotateX = initial?.rotateX ?? 0;
    const rotateY = initial?.rotateY ?? 0;
    const glareX = initial?.glareX ?? "50%";
    const glareY = initial?.glareY ?? "50%";

    useLayoutEffect(() => {
        const node = nodeRef.current;
        const shell = shellRef.current;
        if (!node || !shell || !active) return;
        const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)");
        let frame: number | null = null;
        let pointer: { x: number; y: number } | null = null;
        const write = (tilt: NonNullable<typeof initial>) => {
            shell.style.setProperty("--connection-tilt-x", `${tilt.rotateX}deg`);
            shell.style.setProperty("--connection-tilt-y", `${tilt.rotateY}deg`);
            shell.style.setProperty("--connection-glare-x", tilt.glareX);
            shell.style.setProperty("--connection-glare-y", tilt.glareY);
        };
        const clear = () => {
            shell.style.removeProperty("--connection-tilt-x");
            shell.style.removeProperty("--connection-tilt-y");
            shell.style.removeProperty("--connection-glare-x");
            shell.style.removeProperty("--connection-glare-y");
        };
        const motionDisabled = () => Boolean(reducedMotion?.matches || node.closest(".no-motion"));
        const update = () => {
            frame = null;
            if (!pointer) return;
            if (motionDisabled()) {
                clear();
                return;
            }
            // 测量未旋转的外层节点，避免读取 shell 自身变换导致边缘抖动。
            const rect = node.getBoundingClientRect();
            const tilt = canvasConnectionTilt({ position: { x: rect.left, y: rect.top }, width: rect.width, height: rect.height }, pointer);
            if (tilt) write(tilt);
            else clear();
        };
        const syncMotionPreference = () => {
            if (motionDisabled()) {
                if (frame !== null) window.cancelAnimationFrame(frame);
                frame = null;
                clear();
                return;
            }
            if (pointer) {
                if (frame === null) frame = window.requestAnimationFrame(update);
                return;
            }
            write({ rotateX, rotateY, glareX, glareY });
        };
        syncMotionPreference();
        const move = (event: PointerEvent) => {
            if (!event.isPrimary) return;
            pointer = { x: event.clientX, y: event.clientY };
            if (motionDisabled()) {
                if (frame !== null) window.cancelAnimationFrame(frame);
                frame = null;
                clear();
                return;
            }
            if (frame === null) frame = window.requestAnimationFrame(update);
        };
        window.addEventListener("pointermove", move, { passive: true });
        reducedMotion?.addEventListener("change", syncMotionPreference);
        return () => {
            window.removeEventListener("pointermove", move);
            reducedMotion?.removeEventListener("change", syncMotionPreference);
            if (frame !== null) window.cancelAnimationFrame(frame);
            clear();
        };
    }, [nodeRef, shellRef, active, rotateX, rotateY, glareX, glareY]);
}
