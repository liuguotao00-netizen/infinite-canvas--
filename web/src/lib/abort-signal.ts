function anyAbortSignal(signals: AbortSignal[]): AbortSignal {
    const candidate = AbortSignal as typeof AbortSignal & { any?: (inputs: AbortSignal[]) => AbortSignal };
    if (typeof candidate.any === "function") return candidate.any(signals);

    const controller = new AbortController();
    const abortFrom = (signal: AbortSignal) => {
        controller.abort(signal.reason);
    };
    for (const signal of signals) {
        if (signal.aborted) {
            abortFrom(signal);
            return controller.signal;
        }
        signal.addEventListener("abort", () => abortFrom(signal), { once: true });
    }
    return controller.signal;
}

export function mergeAbortSignals(...signals: AbortSignal[]): AbortSignal {
    const active = signals.filter(Boolean);
    if (!active.length) return new AbortController().signal;
    if (active.length === 1) return active[0]!;
    return anyAbortSignal(active);
}