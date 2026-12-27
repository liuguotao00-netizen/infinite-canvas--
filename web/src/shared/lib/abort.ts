/**
 * 唯一 AbortSignal 合并工具：
 * - 优先使用标准 AbortSignal.any；
 * - 兼容环境自动绑定事件监听器并提供显式 dispose() 防止长生命周期 signal 内存泄漏。
 */
export function createLinkedAbortSignal(signals: ReadonlyArray<AbortSignal | undefined>): {
    signal: AbortSignal;
    dispose: () => void;
} {
    const active = signals.filter((item): item is AbortSignal => Boolean(item));
    if (!active.length) return { signal: new AbortController().signal, dispose: () => undefined };
    if (active.length === 1) return { signal: active[0]!, dispose: () => undefined };

    const candidate = AbortSignal as typeof AbortSignal & { any?: (inputs: AbortSignal[]) => AbortSignal };
    if (typeof candidate.any === "function") {
        return { signal: candidate.any(active), dispose: () => undefined };
    }

    const controller = new AbortController();
    const cleanups: Array<() => void> = [];
    const dispose = () => {
        for (const cleanup of cleanups.splice(0)) cleanup();
    };
    const abortFrom = (signal: AbortSignal) => {
        dispose();
        controller.abort(signal.reason);
    };
    for (const signal of active) {
        if (signal.aborted) {
            abortFrom(signal);
            return { signal: controller.signal, dispose };
        }
        const listener = () => abortFrom(signal);
        signal.addEventListener("abort", listener, { once: true });
        cleanups.push(() => signal.removeEventListener("abort", listener));
    }
    return { signal: controller.signal, dispose };
}

/** 合并多个 AbortSignal（调用方无需手动释放时的快捷入口）。 */
export function mergeAbortSignals(...signals: Array<AbortSignal | undefined>): AbortSignal {
    return createLinkedAbortSignal(signals).signal;
}
