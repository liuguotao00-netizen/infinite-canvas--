import pRetry, { AbortError as PRetryAbortError } from "p-retry";

import { generationTaskTerminalStatus } from "@/shared/lib/generation-task-status";

const PENDING_TASK_SENTINEL = "__generation_task_pending__";

type TaskPollingOptions<TResult> = {
    taskId: string;
    fetchTask: (taskId: string, signal: AbortSignal) => Promise<TResult>;
    status: (result: TResult) => string | undefined;
    isTerminal?: (status: string | undefined) => boolean;
    /** 每次轮询拿到响应后回调，便于调用方同步最新任务进度。 */
    onPoll?: (result: TResult) => void;
    signal?: AbortSignal;
    attempts?: number;
    intervalMs?: number;
    timeoutMs?: number;
};

/**
 * 共享任务轮询循环（p-retry 固定间隔，AbortSignal 立即取消，终态直接返回）：
 * 统一替代各 API/页面自持的轮询循环。
 */
export async function pollTaskUntilTerminal<TResult>(options: TaskPollingOptions<TResult>): Promise<TResult> {
    const attempts = Math.max(1, options.attempts ?? 120);
    const intervalMs = Math.max(0, options.intervalMs ?? 2000);
    const timeoutMs = options.timeoutMs ?? attempts * intervalMs + 10_000;
    const isTerminal = options.isTerminal ?? ((status?: string) => generationTaskTerminalStatus(status));
    const sourceSignal = options.signal;
    const timeoutController = new AbortController();
    const deadlineMs = Date.now() + timeoutMs;
    const timer = setTimeout(() => timeoutController.abort(), Math.max(0, timeoutMs));
    const mergedSignal = sourceSignal ? AbortSignal.any([sourceSignal, timeoutController.signal]) : timeoutController.signal;
    let normalPolls = 0;
    try {
        return await pRetry(
            async () => {
                if (sourceSignal?.aborted) throw new PRetryAbortError(new DOMException("Aborted", "AbortError"));
                if (timeoutController.signal.aborted) throw new PRetryAbortError(new Error(PENDING_TASK_SENTINEL));
                const current = await options.fetchTask(options.taskId, mergedSignal);
                options.onPoll?.(current);
                if (isTerminal(options.status(current))) return current;
                normalPolls += 1;
                if (normalPolls >= attempts || Date.now() >= deadlineMs) {
                    throw new PRetryAbortError(new Error(PENDING_TASK_SENTINEL));
                }
                throw new Error(PENDING_TASK_SENTINEL);
            },
            {
                retries: Math.max(0, attempts - 1),
                minTimeout: intervalMs,
                maxTimeout: intervalMs,
                factor: 1,
                signal: mergedSignal,
                shouldRetry: ({ error }) => {
                    if (sourceSignal?.aborted || timeoutController.signal.aborted) return false;
                    if (error.message === PENDING_TASK_SENTINEL) return true;
                    const status = Number((error as { status?: number }).status || 0);
                    return status === 0 || status === 429 || status >= 500;
                },
            },
        );
    } catch (error) {
        if (sourceSignal?.aborted) throw new DOMException("Aborted", "AbortError");
        if (timeoutController.signal.aborted) throw new Error("任务轮询超时，请稍后刷新任务状态");
        if ((error instanceof DOMException && error.name === "AbortError") || (error instanceof PRetryAbortError && (error.originalError as DOMException)?.name === "AbortError")) {
            throw new DOMException("Aborted", "AbortError");
        }
        if (
            (error instanceof Error && error.message === PENDING_TASK_SENTINEL) ||
            (error instanceof PRetryAbortError && error.originalError instanceof Error && error.originalError.message === PENDING_TASK_SENTINEL)
        ) {
            throw new Error("任务轮询超时，请稍后刷新任务状态");
        }
        throw error;
    } finally {
        clearTimeout(timer);
    }
}
