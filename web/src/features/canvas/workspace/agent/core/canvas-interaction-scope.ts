/**
 * 作用域动作执行器（L2 纯逻辑，零 React 依赖）：
 * - 统一防切换画布/会话后的异步串写（通过 scopeKey + generation 代次校验）；
 * - 统一按 `actionKey` 维护防重入锁，阻止重复点击并发提交；
 * - 切换作用域或销毁时自动中止所有在途 AbortController。
 */
export class ScopedActionRunner {
    private scopeKey = "";
    private generation = 0;
    private disposed = false;
    private readonly inFlightKeys = new Set<string>();
    private readonly controllers = new Set<AbortController>();

    constructor(initialScopeKey = "") {
        this.scopeKey = initialScopeKey;
    }

    /** 切换画布/会话作用域：代次递增并中止旧作用域的全部在途请求。 */
    setScope(nextScopeKey: string) {
        if (this.scopeKey === nextScopeKey) return;
        this.scopeKey = nextScopeKey;
        this.generation += 1;
        this.abortAll("作用域已切换");
        this.inFlightKeys.clear();
    }

    /** 判断指定动作键是否仍在执行中。 */
    isInFlight(actionKey: string): boolean {
        return this.inFlightKeys.has(actionKey);
    }

    /** 判断当前执行器是否已销毁（dispose 为不可逆终态，绝不复活已销毁实例）。 */
    isDisposed(): boolean {
        return this.disposed;
    }

    /**
     * 在当前作用域内带防重入锁执行异步动作：
     * - 同一 `actionKey` 已在途时直接忽略返回 `undefined`；
     * - 回调内通过 `isCurrent()` 校验 `await` 之后是否仍在原画布/原会话作用域。
     */
    async run<T>(
        actionKey: string,
        task: (ctx: { isCurrent: () => boolean; signal: AbortSignal }) => Promise<T>,
    ): Promise<T | undefined> {
        if (this.disposed || this.inFlightKeys.has(actionKey)) return undefined;
        const capturedGeneration = this.generation;
        const capturedScope = this.scopeKey;
        const controller = new AbortController();
        this.inFlightKeys.add(actionKey);
        this.controllers.add(controller);

        const isCurrent = () =>
            !this.disposed
            && !controller.signal.aborted
            && this.generation === capturedGeneration
            && this.scopeKey === capturedScope;

        try {
            return await task({ isCurrent, signal: controller.signal });
        } finally {
            this.controllers.delete(controller);
            if (this.generation === capturedGeneration && this.scopeKey === capturedScope) {
                this.inFlightKeys.delete(actionKey);
            }
        }
    }

    /** 销毁执行器，中止所有在途请求并禁止后续新动作。 */
    dispose() {
        this.disposed = true;
        this.generation += 1;
        this.abortAll("交互作用域已销毁");
        this.inFlightKeys.clear();
    }

    private abortAll(reason: string) {
        for (const controller of this.controllers) {
            if (!controller.signal.aborted) {
                controller.abort(new DOMException(reason, "AbortError"));
            }
        }
        this.controllers.clear();
    }
}
