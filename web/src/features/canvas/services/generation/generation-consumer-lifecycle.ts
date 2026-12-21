

type ActiveGenerationConsumer = {
    controller: AbortController;
    settled: Promise<unknown>;
};



const activeGenerationConsumers = new Set<ActiveGenerationConsumer>();
let pausedTransitions = 0;
// 会话切换暂停/恢复生成消费的串行队列，避免手写 Promise 尾链。


function abortError(): DOMException {
    return new DOMException("The operation was aborted", "AbortError");
}



export function runGenerationConsumer<T>(signal: AbortSignal | undefined, operation: (signal: AbortSignal) => Promise<T>): Promise<T> {
    if (pausedTransitions > 0) return Promise.reject(abortError());

    const controller = new AbortController();
    const abort = () => controller.abort();
    if (signal?.aborted) abort();
    else signal?.addEventListener("abort", abort, { once: true });

    const active = {} as ActiveGenerationConsumer;
    const result = Promise.resolve().then(async () => {
        if (controller.signal.aborted) throw abortError();
        return operation(controller.signal);
    });
    active.controller = controller;
    active.settled = result.finally(() => {
        signal?.removeEventListener("abort", abort);
        activeGenerationConsumers.delete(active);
    });
    activeGenerationConsumers.add(active);
    return active.settled as Promise<T>;
}








