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



export function mergeAbortSignals(...signals: AbortSignal[]): AbortSignal {
    const active = signals.filter(Boolean);
    if (!active.length) return new AbortController().signal;
    if (active.length === 1) return active[0]!;
    return anyAbortSignal(active);
}