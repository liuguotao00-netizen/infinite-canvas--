import type { CanvasChangeOrigin } from "../lib/canvas-change-origin";

/**
 * 进程内画布变更来源上下文：只影响本次提交的来源判定，不进入项目 JSON、不授予权限。
 */
let activeOrigin: CanvasChangeOrigin | null = null;

export function runWithCanvasChangeOrigin<T>(origin: CanvasChangeOrigin, operation: () => T): T {
    const previous = activeOrigin;
    activeOrigin = origin;
    try {
        return operation();
    } finally {
        activeOrigin = previous;
    }
}

export function currentCanvasChangeOrigin(fallback: CanvasChangeOrigin = { kind: "local-structure" }): CanvasChangeOrigin {
    return activeOrigin ?? fallback;
}
