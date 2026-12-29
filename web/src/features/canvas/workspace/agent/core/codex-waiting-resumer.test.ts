import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchAgentWorkMock = vi.fn();
const claimCodexWaitingMock = vi.fn();
const completeCodexWaitingMock = vi.fn();
const releaseCodexWaitingMock = vi.fn();

vi.mock("./canvas-agent-work", () => ({
    fetchAgentWork: (...args: unknown[]) => fetchAgentWorkMock(...args),
    claimCodexWaiting: (...args: unknown[]) => claimCodexWaitingMock(...args),
    completeCodexWaiting: (...args: unknown[]) => completeCodexWaitingMock(...args),
    releaseCodexWaiting: (...args: unknown[]) => releaseCodexWaitingMock(...args),
    resumableCodexWaiting: (work: { waiting?: { id: string; status: string } }) =>
        work?.waiting?.status === "ready" ? work.waiting : undefined,
}));

import { CodexWaitingResumer } from "./codex-waiting-resumer";

describe("CodexWaitingResumer", () => {
    beforeEach(() => {
        vi.clearAllMocks();
    });

    it("每次轮询透传 AbortSignal 给 fetchAgentWork 且手动停止后不调用 releaseCodexWaiting、不再复活", async () => {
        const waiting = { id: "wait-1", status: "ready", resumeEpoch: 1, resume: { answers: { a: "1" } } };
        fetchAgentWorkMock.mockResolvedValue({ version: 1, waiting });
        claimCodexWaitingMock.mockResolvedValue({ version: 2, waiting });

        let rejectResume!: (err: Error) => void;
        const onResume = vi.fn(
            ({ signal }: { signal: AbortSignal }) =>
                new Promise<void>((_resolve, reject) => {
                    rejectResume = reject;
                    signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")), { once: true });
                }),
        );
        const onResumeError = vi.fn();

        const resumer = new CodexWaitingResumer({
            getContext: () => ({
                projectId: "proj-1",
                sessionId: "sess-1",
                enabled: true,
                isSessionRunning: () => false,
                isActiveSession: () => true,
                hasActiveAbort: () => false,
            }),
            onResume,
            onResumeError,
        });

        const pollPromise = resumer.pollOnce();
        await vi.waitFor(() => expect(onResume).toHaveBeenCalledTimes(1));

        // 验证 fetchAgentWork 收到了 AbortSignal
        expect(fetchAgentWorkMock.mock.calls[0]?.[1]).toBeInstanceOf(AbortSignal);

        // 用户手动停止
        resumer.markUserStopped("sess-1");
        rejectResume(new DOMException("aborted", "AbortError"));
        await pollPromise;

        expect(resumer.isUserStopped("wait-1")).toBe(true);
        expect(releaseCodexWaitingMock).not.toHaveBeenCalled();
        expect(onResumeError).toHaveBeenCalledWith(expect.objectContaining({ stoppedByUser: true }));

        // 再次轮询，绝不再领取复活
        await resumer.pollOnce();
        expect(claimCodexWaitingMock).toHaveBeenCalledTimes(1);
    });

    it("dispose() 触发中止时严格区分用户手动停止：必须调用 releaseCodexWaiting 归还服务端等待权且不误报 onResumeError", async () => {
        const waiting = { id: "wait-dispose", status: "ready", resumeEpoch: 3, resume: { answers: { a: "1" } } };
        fetchAgentWorkMock.mockResolvedValue({ version: 1, waiting });
        claimCodexWaitingMock.mockResolvedValue({ version: 2, waiting });
        releaseCodexWaitingMock.mockResolvedValue({ version: 3 });

        const onResume = vi.fn(
            ({ signal }: { signal: AbortSignal }) =>
                new Promise<void>((_resolve, reject) => {
                    signal.addEventListener("abort", () => reject(new DOMException("disposed", "AbortError")), { once: true });
                }),
        );
        const onResumeError = vi.fn();

        const resumer = new CodexWaitingResumer({
            getContext: () => ({
                projectId: "proj-1",
                sessionId: "sess-1",
                enabled: true,
                isSessionRunning: () => false,
                isActiveSession: () => true,
                hasActiveAbort: () => false,
            }),
            onResume,
            onResumeError,
        });

        const pollPromise = resumer.pollOnce();
        await vi.waitFor(() => expect(onResume).toHaveBeenCalledTimes(1));

        // 模拟切会话/组件卸载触发 dispose()
        resumer.dispose();
        await pollPromise;

        expect(resumer.isUserStopped("wait-dispose")).toBe(false);
        expect(releaseCodexWaitingMock).toHaveBeenCalledTimes(1);
        expect(releaseCodexWaitingMock).toHaveBeenCalledWith({
            projectId: "proj-1",
            conversationId: "sess-1",
            waitingCallId: "wait-dispose",
            resumeEpoch: 3,
        });
        expect(onResumeError).not.toHaveBeenCalled();
    });
});
