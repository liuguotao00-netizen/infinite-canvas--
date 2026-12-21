class CanvasSyncPendingError extends Error {
    readonly retryable = true;
    constructor(message = "云端仍在处理，当前编辑可继续") {
        super(message);
        this.name = "CanvasSyncPendingError";
    }
}

// A deadline bounds the caller, not the transaction. Never unlock a writer or
// change its mutation identity while its network/storage outcome is unknown.
export function waitForCanvasSync<T>(operation: Promise<T>, timeoutMs = 15_000): Promise<T> {
    return new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new CanvasSyncPendingError()), timeoutMs);
        operation.then(
            (value) => {
                clearTimeout(timer);
                resolve(value);
            },
            (error) => {
                clearTimeout(timer);
                reject(error);
            },
        );
    });
}
