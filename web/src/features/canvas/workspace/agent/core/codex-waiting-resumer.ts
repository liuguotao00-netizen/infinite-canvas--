import { isAbortError } from "@/shared/lib/abort-error";
import {
    claimCodexWaiting,
    completeCodexWaiting,
    fetchAgentWork,
    releaseCodexWaiting,
    resumableCodexWaiting,
    type CanvasAgentWork,
} from "./canvas-agent-work";

type CanvasAgentWorkWaiting = NonNullable<CanvasAgentWork["waiting"]>;

type CodexWaitingResumeContext = {
    projectId: string;
    sessionId: string;
    enabled: boolean;
    isSessionRunning: (sessionId: string) => boolean;
    isActiveSession: (sessionId: string) => boolean;
    hasActiveAbort: (sessionId: string) => boolean;
};

type CodexWaitingResumerOptions = {
    pollIntervalMs?: number;
    /** 可选组件级持久化集合：跨 resumer 重建保留用户手动停止过的 waitingCallId，杜绝 2.5s 复活。 */
    stoppedWaitingIds?: Set<string>;
    getContext: () => CodexWaitingResumeContext | null;
    /** 真正执行单次等待调用恢复；返回是否因用户主动停止而中止。 */
    onResume: (input: {
        projectId: string;
        sessionId: string;
        waiting: CanvasAgentWorkWaiting;
        claimed: CanvasAgentWork;
        signal: AbortSignal;
    }) => Promise<void>;
    onResumeError?: (input: {
        sessionId: string;
        error: unknown;
        stoppedByUser: boolean;
    }) => void;
    onSessionBusyChange?: (sessionId: string, controller: AbortController | null) => void;
};

/**
 * Codex 本地模式等待调用恢复器（L2 纯控制器，无 React 依赖）：
 * 1. 每次轮询通过 `getContext()` 实时读取最新会话/模型/选中节点，彻底消除 stale closure；
 * 2. 每次轮询挂载独立 `AbortController` 传给 `fetchAgentWork`，停止或销毁时立刻中止在途请求；
 * 3. 手动停止将当前 `waitingCallId` 记入 `userStoppedWaitingIds`，绝不调用 `releaseCodexWaiting`，根治 2.5s 自动复活。
 */
export class CodexWaitingResumer {
    private readonly pollIntervalMs: number;
    private readonly options: CodexWaitingResumerOptions;
    private readonly userStoppedWaitingIds: Set<string>;
    private timer: ReturnType<typeof setInterval> | null = null;
    private pollAbort: AbortController | null = null;
    private resumeAbort: AbortController | null = null;
    private activeWaitingId: string | null = null;
    private activeSessionId: string | null = null;
    private resuming = false;
    private disposed = false;

    constructor(options: CodexWaitingResumerOptions) {
        this.pollIntervalMs = options.pollIntervalMs ?? 2500;
        this.options = options;
        this.userStoppedWaitingIds = options.stoppedWaitingIds ?? new Set<string>();
    }

    /** 启动周期轮询（幂等；重复调用不产生多个定时器）。 */
    start() {
        if (this.disposed || this.timer !== null) return;
        void this.pollOnce();
        this.timer = setInterval(() => {
            void this.pollOnce();
        }, this.pollIntervalMs);
    }

    /** 暂停轮询并中止在途 `fetchAgentWork` 探测请求（不取消正在执行的手动恢复）。 */
    stopPolling() {
        if (this.timer !== null) {
            clearInterval(this.timer);
            this.timer = null;
        }
        if (this.pollAbort) {
            this.pollAbort.abort(new DOMException("轮询已停止", "AbortError"));
            this.pollAbort = null;
        }
    }

    /**
     * 标记指定会话的当前等待调用已被用户手动停止：
     * - 记录 `waitingCallId` 到 `userStoppedWaitingIds` 防止 2.5s 后再次领取复活；
     * - 中止正在执行的恢复请求且不调用 `releaseCodexWaiting`。
     */
    markUserStopped(sessionId: string, waitingId?: string) {
        if (waitingId) {
            this.userStoppedWaitingIds.add(waitingId);
        }
        if (this.activeSessionId === sessionId && this.activeWaitingId) {
            this.userStoppedWaitingIds.add(this.activeWaitingId);
        }
        if (this.activeSessionId === sessionId && this.resumeAbort && !this.resumeAbort.signal.aborted) {
            this.resumeAbort.abort(new DOMException("用户手动停止恢复", "AbortError"));
        }
    }

    /** 查询指定 waitingId 是否已被用户手动停止。 */
    isUserStopped(waitingId: string): boolean {
        return this.userStoppedWaitingIds.has(waitingId);
    }

    /** 彻底销毁恢复器，清理定时器与所有在途请求。 */
    dispose() {
        this.disposed = true;
        this.stopPolling();
        if (this.resumeAbort && !this.resumeAbort.signal.aborted) {
            this.resumeAbort.abort(new DOMException("恢复器已销毁", "AbortError"));
        }
        this.resumeAbort = null;
    }

    /** 单次轮询探测与领取逻辑（公开以便单元测试确定性驱动）。 */
    async pollOnce(): Promise<void> {
        if (this.disposed || this.resuming) return;
        const ctx = this.options.getContext();
        if (!ctx || !ctx.enabled || !ctx.projectId || !ctx.sessionId) return;
        if (ctx.isSessionRunning(ctx.sessionId) || ctx.hasActiveAbort(ctx.sessionId)) return;

        if (this.pollAbort) {
            this.pollAbort.abort(new DOMException("新轮询替换旧探测", "AbortError"));
        }
        const pollController = new AbortController();
        this.pollAbort = pollController;

        let work: CanvasAgentWork;
        try {
            work = await fetchAgentWork({ projectId: ctx.projectId, conversationId: ctx.sessionId }, pollController.signal);
        } catch {
            return;
        } finally {
            if (this.pollAbort === pollController) this.pollAbort = null;
        }

        if (this.disposed || this.resuming) return;
        const waiting = resumableCodexWaiting(work);
        if (!waiting || this.userStoppedWaitingIds.has(waiting.id)) return;

        // 再次实时校验最新上下文，防止 await 期间已切换会话或开始运行。
        const latestCtx = this.options.getContext();
        if (
            !latestCtx
            || !latestCtx.enabled
            || latestCtx.projectId !== ctx.projectId
            || latestCtx.sessionId !== ctx.sessionId
            || !latestCtx.isActiveSession(ctx.sessionId)
            || latestCtx.isSessionRunning(ctx.sessionId)
            || latestCtx.hasActiveAbort(ctx.sessionId)
        ) {
            return;
        }

        this.resuming = true;
        const resumeController = new AbortController();
        this.resumeAbort = resumeController;
        this.activeWaitingId = waiting.id;
        this.activeSessionId = ctx.sessionId;
        this.options.onSessionBusyChange?.(ctx.sessionId, resumeController);

        let claimedId = "";
        let epoch = 0;
        const releaseClaimed = async () => {
            if (!claimedId) return;
            await releaseCodexWaiting({
                projectId: ctx.projectId,
                conversationId: ctx.sessionId,
                waitingCallId: claimedId,
                resumeEpoch: epoch,
            }).catch(() => undefined);
        };
        try {
            const claimed = await claimCodexWaiting(
                { projectId: ctx.projectId, conversationId: ctx.sessionId, waitingCallId: waiting.id },
                resumeController.signal,
            );
            if (!claimed.waiting?.resume) return;
            claimedId = claimed.waiting.id;
            epoch = claimed.waiting.resumeEpoch || 0;
            this.activeWaitingId = claimedId;

            if (this.userStoppedWaitingIds.has(claimedId)) {
                return;
            }
            // dispose() 触发的中止不是用户手动停止，必须归还服务端等待权以防卡死 resuming。
            if (this.disposed || resumeController.signal.aborted) {
                await releaseClaimed();
                return;
            }

            await this.options.onResume({
                projectId: ctx.projectId,
                sessionId: ctx.sessionId,
                waiting: claimed.waiting,
                claimed,
                signal: resumeController.signal,
            });

            if (this.userStoppedWaitingIds.has(claimedId)) {
                return;
            }
            if (this.disposed || resumeController.signal.aborted) {
                await releaseClaimed();
                return;
            }
            await completeCodexWaiting(
                { projectId: ctx.projectId, conversationId: ctx.sessionId, waitingCallId: claimedId, resumeEpoch: epoch },
                resumeController.signal,
            ).catch(() => undefined);
        } catch (error) {
            // 仅当用户显式手动停止（记入 userStoppedWaitingIds）时才跳过归还；dispose() 中止必须释放服务端等待权。
            const stoppedByUser =
                (claimedId ? this.userStoppedWaitingIds.has(claimedId) : false)
                || this.userStoppedWaitingIds.has(waiting.id);
            if (claimedId && !stoppedByUser) {
                await releaseClaimed();
            }
            if (!(this.disposed && !stoppedByUser && isAbortError(error))) {
                this.options.onResumeError?.({ sessionId: ctx.sessionId, error, stoppedByUser });
            }
        } finally {
            if (this.resumeAbort === resumeController) this.resumeAbort = null;
            this.activeWaitingId = null;
            this.activeSessionId = null;
            this.resuming = false;
            this.options.onSessionBusyChange?.(ctx.sessionId, null);
        }
    }
}
