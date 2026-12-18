function anyAbortSignal(signals: AbortSignal[]): AbortSignal {
    const candidate = AbortSignal as typeof AbortSignal & { any?: (inputs: AbortSignal[]) => AbortSignal };
    if (typeof candidate.any === "function") return candidate.any(signals);

    const controller = new AbortController();
    const cleanups: Array<() => void> = [];
    const dispose = () => cleanups.splice(0).forEach((cleanup) => cleanup());
    const abortFrom = (signal: AbortSignal) => {
        dispose();
        controller.abort(signal.reason);
    };
    for (const signal of signals) {
        if (signal.aborted) {
            abortFrom(signal);
            return controller.signal;
        }
        const listener = () => abortFrom(signal);
        signal.addEventListener("abort", listener, { once: true });
        cleanups.push(() => signal.removeEventListener("abort", listener));
    }
    return controller.signal;
}

export function createLinkedAbortSignal(signals: AbortSignal[]): { signal: AbortSignal; dispose: () => void } {
    const active = signals.filter(Boolean);
    if (!active.length) return { signal: new AbortController().signal, dispose: () => undefined };
    if (active.length === 1) return { signal: active[0]!, dispose: () => undefined };
    const candidate = AbortSignal as typeof AbortSignal & { any?: (inputs: AbortSignal[]) => AbortSignal };
    if (typeof candidate.any === "function") return { signal: candidate.any(active), dispose: () => undefined };
    const controller = new AbortController();
    const cleanups: Array<() => void> = [];
    const dispose = () => cleanups.splice(0).forEach((cleanup) => cleanup());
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

export function mergeAbortSignals(...signals: AbortSignal[]): AbortSignal {
    const active = signals.filter(Boolean);
    if (!active.length) return new AbortController().signal;
    if (active.length === 1) return active[0]!;
    return anyAbortSignal(active);
}