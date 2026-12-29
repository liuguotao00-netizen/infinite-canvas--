import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { StrictMode, type ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { CanvasAgentActionCard as ActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import type { CanvasAssistantMessage } from "@/shared/types/canvas";

const api = vi.hoisted(() => ({
    acknowledgeAdviceStep: vi.fn(),
    answerAgentWork: vi.fn(),
    claimCodexWaiting: vi.fn(),
    completeCodexWaiting: vi.fn(),
    createAgentWork: vi.fn(),
    decideAgentAction: vi.fn(),
    fetchAgentWork: vi.fn(),
    listAgentActions: vi.fn(),
    proposePlatformAction: vi.fn(),
    queryPlatformAction: vi.fn(),
    releaseCodexWaiting: vi.fn(),
    requoteAgentAction: vi.fn(),
}));

vi.mock("@/features/canvas/services/api/agent-control", () => api);
vi.mock("@/features/canvas/services/api/agent-run", () => ({
    getCanvasAgentRun: vi.fn(),
    deleteCanvasAgentConversation: vi.fn(),
}));
vi.mock("@/shared/stores/use-user-store", () => {
    const state = { user: { id: "u1" } };
    const useUserStore = (selector: (value: { user?: { id: string } }) => unknown) => selector(state);
    return { useUserStore: Object.assign(useUserStore, { getState: () => state }) };
});

import { useCanvasInteraction } from "./use-canvas-interaction";

const scopeWork = { version: 3 };

function pendingCard(): ActionCard {
    return {
        intent: {
            projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1",
            tool: "generate_video", stage: "media", version: 1, digest: "digest-1", revision: 2,
            command: JSON.stringify({
                operations: [{ type: "create_node", node: { id: "draft-1", title: "广告视频" } }],
                request: { NodeID: "draft-1", Prompt: "生成广告", Options: { seconds: 5 } },
                price: { model: "video-model", amountMicrocredits: 1_000_000, version: 1, channel: "ch-1" },
            }),
        },
        approval: { approvalId: "ap-1", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: "waiting" },
    };
}

function waitingWork(): CanvasAgentWork {
    return {
        version: 3,
        waiting: { id: "w1", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false },
    };
}

function trustedMessages(): CanvasAssistantMessage[] {
    return [{
        id: "a1", role: "assistant", text: "", status: "waiting", runId: "run-1",
        waitingCall: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting" },
        toolEvents: [{ id: "call-1", name: "generate_video", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w1", formVersion: 1 }],
    }];
}

function setupWrapper() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } } });
    return function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    };
}

describe("useCanvasInteraction", () => {
    beforeEach(() => {
        for (const fn of Object.values(api)) fn.mockReset();
        api.listAgentActions.mockResolvedValue([]);
        api.fetchAgentWork.mockResolvedValue(scopeWork);
        api.decideAgentAction.mockResolvedValue(pendingCard());
        api.requoteAgentAction.mockResolvedValue(pendingCard());
    });

    test("回答必须携带 waitingCallId 与表单版本并提交后刷新权威查询", async () => {
        const formWork: CanvasAgentWork = {
            version: 3,
            form: { id: "form-1", version: 2, state: "waiting_input", fields: [{ id: "color", label: "颜色", kind: "single", options: ["蓝", "红"] }], expires: "2030-01-01T00:00:00Z" },
            waiting: { id: "wait-1", runtime: "api", kind: "form", runId: "run-1", callId: "c1", tool: "present_choices", formId: "form-1", formVersion: 2, status: "waiting", canResume: false },
        };
        api.fetchAgentWork.mockResolvedValue(formWork);
        api.answerAgentWork.mockResolvedValue({ ...formWork, version: 4, form: { ...formWork.form!, state: "answered", answers: { color: "蓝" } } });
        const { result } = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api" }), { wrapper: setupWrapper() });
        await waitFor(() => expect(result.current.resolution.canAnswerForm).toBe(true));
        await act(async () => { await result.current.submitAnswers({ answers: { color: "蓝" } }); });
        expect(api.answerAgentWork).toHaveBeenCalledWith(expect.objectContaining({
            projectId: "p1", conversationId: "c1", version: 3, waitingCallId: "wait-1", formId: "form-1", formVersion: 2, answers: { color: "蓝" },
        }));
        await waitFor(() => expect(api.answerAgentWork).toHaveBeenCalledTimes(1));
    });

    test("已回答表单禁止再次提交且零请求", async () => {
        api.fetchAgentWork.mockResolvedValue({
            version: 4,
            form: { id: "form-1", version: 2, state: "answered", fields: [], answers: { color: "蓝" }, expires: "2030-01-01T00:00:00Z" },
            waiting: { id: "wait-1", runtime: "api", kind: "form", runId: "run-1", callId: "c1", tool: "present_choices", formId: "form-1", formVersion: 2, status: "resumed", canResume: false },
        });
        const { result } = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api" }), { wrapper: setupWrapper() });
        await waitFor(() => expect(result.current.work?.version).toBe(4));
        await expect(result.current.submitAnswers({ answers: { color: "红" } })).rejects.toThrow(/已回答|失效/);
        expect(api.answerAgentWork).not.toHaveBeenCalled();
    });

    test("首次批准在可信阶段精确提交一次，使用原摘要与 `${approvalId}:${decision}` 幂等键", async () => {
        const messages = trustedMessages();
        api.fetchAgentWork.mockResolvedValue(waitingWork());
        api.listAgentActions.mockResolvedValue([pendingCard()]);
        api.decideAgentAction.mockImplementation(async () => {
            api.fetchAgentWork.mockResolvedValue({ version: 4 });
            api.listAgentActions.mockResolvedValue([{ ...pendingCard(), approval: { ...pendingCard().approval, state: "approved" }, attempt: { state: "completed" } }]);
            return pendingCard();
        });
        const { result } = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", messages }), { wrapper: setupWrapper() });
        await waitFor(() => expect(result.current.resolution.status).toBe("ready"));
        const identity = result.current.resolution.pending!.identity!;
        expect(identity).toMatchObject({ approvalId: "ap-1", runId: "run-1", callId: "call-1", version: 1, digest: "digest-1" });
        await act(async () => {
            await result.current.submitDecision({ purpose: "first", identity, decision: "approved", reason: "同意" });
        });
        expect(api.decideAgentAction).toHaveBeenCalledTimes(1);
        expect(api.decideAgentAction).toHaveBeenCalledWith({
            projectId: "p1", conversationId: "c1", approvalId: "ap-1", version: 1, digest: "digest-1",
            idempotencyKey: "ap-1:approved", decision: "approved", reason: "同意",
        });
    });

    test("旧阶段、跨范围或缺失 Run 投影时零决定请求", async () => {
        api.fetchAgentWork.mockResolvedValue(waitingWork());
        api.listAgentActions.mockResolvedValue([pendingCard()]);
        const noProjection = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", messages: [] }), { wrapper: setupWrapper() });
        await waitFor(() => expect(noProjection.result.current.work?.version).toBe(3));
        expect(noProjection.result.current.resolution.pending).toBeUndefined();
        await expect(noProjection.result.current.submitDecision({
            purpose: "first",
            identity: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1", tool: "generate_video", waitingCallId: "w1", formId: "ap-1", formVersion: 1, approvalId: "ap-1", stage: "media", version: 1, digest: "digest-1", expiresAt: "2030-01-01T00:00:00Z" },
            decision: "approved",
        })).rejects.toThrow(/同步|状态/);
        expect(api.decideAgentAction).not.toHaveBeenCalled();
        noProjection.unmount();

        const messages = trustedMessages();
        const withProjection = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", messages }), { wrapper: setupWrapper() });
        await waitFor(() => expect(withProjection.result.current.resolution.status).toBe("ready"));
        const current = withProjection.result.current.resolution.pending!.identity!;
        await expect(withProjection.result.current.submitDecision({ purpose: "first", identity: { ...current, version: 2 }, decision: "approved" })).rejects.toThrow(/同步|阶段/);
        await expect(withProjection.result.current.submitDecision({ purpose: "first", identity: { ...current, projectId: "other" }, decision: "approved" })).rejects.toThrow(/不属于当前会话|同步|阶段/);
        expect(api.decideAgentAction).not.toHaveBeenCalled();
    });

    test("提交失败先回读；确认仍为同一 pending 才允许原键显式重试，回读失败进入待核对", async () => {
        const messages = trustedMessages();
        api.fetchAgentWork.mockResolvedValue(waitingWork());
        api.listAgentActions.mockResolvedValue([pendingCard()]);
        const networkError = new Error("网络中断");
        api.decideAgentAction.mockRejectedValueOnce(networkError);
        const { result } = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", messages }), { wrapper: setupWrapper() });
        await waitFor(() => expect(result.current.resolution.status).toBe("ready"));
        const identity = result.current.resolution.pending!.identity!;
        await act(async () => {
            await expect(result.current.submitDecision({ purpose: "first", identity, decision: "approved", reason: "同意" })).rejects.toThrow("网络中断");
        });
        expect(api.decideAgentAction).toHaveBeenCalledTimes(1);
        expect(result.current.decisionUnknown).toBe(false);
        await act(async () => {
            await result.current.submitDecision({ purpose: "first", identity, decision: "approved", reason: "同意" });
        });
        expect(api.decideAgentAction).toHaveBeenCalledTimes(2);
        expect(api.decideAgentAction.mock.calls[1]?.[0]?.idempotencyKey).toBe("ap-1:approved");
    });

    test("提交后回读失败进入仅核对状态，核对确认原阶段仍 pending 后才解除", async () => {
        const messages = trustedMessages();
        api.fetchAgentWork.mockResolvedValue(waitingWork());
        api.listAgentActions.mockResolvedValue([pendingCard()]);
        api.decideAgentAction.mockRejectedValueOnce(new Error("响应丢失"));
        const { result } = renderHook(() => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", messages }), { wrapper: setupWrapper() });
        await waitFor(() => expect(result.current.resolution.status).toBe("ready"));
        const identity = result.current.resolution.pending!.identity!;
        api.fetchAgentWork.mockRejectedValueOnce(new Error("回读失败"));
        await act(async () => {
            await expect(result.current.submitDecision({ purpose: "first", identity, decision: "approved" })).rejects.toThrow("响应丢失");
        });
        await waitFor(() => expect(result.current.decisionUnknown).toBe(true));
        await act(async () => {
            await expect(result.current.submitDecision({ purpose: "first", identity, decision: "approved" })).rejects.toThrow(/待核对/);
        });
        expect(api.decideAgentAction).toHaveBeenCalledTimes(1);
        await act(async () => { await result.current.recheckDecision(); });
        await waitFor(() => expect(result.current.decisionUnknown).toBe(false));
    });

    test("提交审批成功后切走作用域或切到 history 时不误写 unknownDecision", async () => {
        const messages = trustedMessages();
        api.fetchAgentWork.mockResolvedValue(waitingWork());
        api.listAgentActions.mockResolvedValue([pendingCard()]);
        let resolveDecide!: (card: ActionCard) => void;
        api.decideAgentAction.mockImplementationOnce(() => new Promise<ActionCard>((resolve) => {
            resolveDecide = resolve;
        }));
        const wrapper = setupWrapper();
        const { result, rerender } = renderHook(
            ({ enabled }: { enabled: boolean }) => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", enabled, messages }),
            { initialProps: { enabled: true }, wrapper },
        );
        await waitFor(() => expect(result.current.resolution.status).toBe("ready"));
        const identity = result.current.resolution.pending!.identity!;

        let submitting!: Promise<ActionCard>;
        act(() => {
            submitting = result.current.submitDecision({ purpose: "first", identity, decision: "approved" });
        });
        // 切到 history（enabled=false）导致作用域失效
        rerender({ enabled: false });
        await act(async () => {
            resolveDecide(pendingCard());
            await submitting;
        });
        // 切回 chat 后绝不能残留误判的 decisionUnknown
        rerender({ enabled: true });
        expect(result.current.decisionUnknown).toBe(false);
    });

    test("空白草稿态 (isDraftProject=true) 禁用 fetchAgentWork 与 listAgentActions 查询及轮询（零 404），物化后自动恢复", async () => {
        const wrapper = setupWrapper();
        const { rerender } = renderHook(
            ({ isDraftProject }: { isDraftProject: boolean }) =>
                useCanvasInteraction({ projectId: "draft-1", conversationId: "c1", runtime: "api", enabled: true, isDraftProject }),
            { initialProps: { isDraftProject: true }, wrapper },
        );

        await Promise.resolve();
        expect(api.fetchAgentWork).not.toHaveBeenCalled();
        expect(api.listAgentActions).not.toHaveBeenCalled();

        rerender({ isDraftProject: false });
        await waitFor(() => {
            expect(api.fetchAgentWork).toHaveBeenCalledTimes(1);
            expect(api.listAgentActions).toHaveBeenCalledTimes(1);
        });
    });

    test("React StrictMode 双挂载后装配全新 ScopedActionRunner，点击同意正常发出请求且绝不误报正在处理中", async () => {
        api.fetchAgentWork.mockResolvedValue(waitingWork());
        api.listAgentActions.mockResolvedValue([pendingCard()]);
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } } });
        const strictWrapper = ({ children }: { children: ReactNode }) => (
            <StrictMode>
                <QueryClientProvider client={client}>{children}</QueryClientProvider>
            </StrictMode>
        );

        const { result } = renderHook(
            () => useCanvasInteraction({ projectId: "p1", conversationId: "c1", runtime: "api", messages: trustedMessages() }),
            { wrapper: strictWrapper },
        );

        await waitFor(() => expect(result.current.resolution.status).toBe("ready"));
        const identity = result.current.resolution.pending!.identity!;

        await act(async () => {
            await result.current.submitDecision({ purpose: "first", identity, decision: "approved" });
        });

        expect(api.decideAgentAction).toHaveBeenCalledTimes(1);
        expect(api.decideAgentAction).toHaveBeenCalledWith(expect.objectContaining({
            approvalId: "ap-1",
            decision: "approved",
            idempotencyKey: "ap-1:approved",
        }));
    });
});
