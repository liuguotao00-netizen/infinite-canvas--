import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

const getCanvasAgentRun = vi.hoisted(() => vi.fn());
vi.mock("@/features/canvas/services/api/agent-run", () => ({ getCanvasAgentRun }));

import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import type { CanvasWorkWaiting } from "@/features/canvas/types/canvas-agent-work";
import { CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION } from "@/shared/types/canvas-agent";
import { fixedInteraction } from "../core/canvas-interaction-projection";
import { resolveCanvasInteraction } from "../core/canvas-approval-policy";
import { useCanvasApprovalRecovery } from "./canvas-approval-recovery";

const waiting: CanvasWorkWaiting = { id: "w1", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };

function snapshot(overrides: Record<string, unknown> = {}) {
    return {
        id: "run-1", projectId: "p1", conversationId: "c1", status: "waiting_approval", revision: 2, latestEventSeq: 4,
        projection: {
            version: CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION, eventWatermark: 4,
            waitingCall: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting" },
            tools: [{ kind: "tool_pending", payload: { callId: "call-1", name: "generate_video", code: "waiting_approval", summary: "待确认", approvalId: "ap-1", waitingCallId: "w1", formId: "ap-1", formVersion: 1 } }],
            contextUsage: [],
        },
        ...overrides,
    };
}

function wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>;
}

describe("useCanvasApprovalRecovery", () => {
    beforeEach(() => getCanvasAgentRun.mockReset());

    test("本地消息已带可信等待指针与工具投影时直接使用且不请求 Run 快照", () => {
        const messages: CanvasAssistantMessage[] = [{
            id: "a1", role: "assistant", text: "", status: "waiting", runId: "run-1",
            waitingCall: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting" },
            toolEvents: [{ id: "call-1", name: "generate_video", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w1", formVersion: 1 }],
        }];
        const { result } = renderHook(() => useCanvasApprovalRecovery({ account: "u1", projectId: "p1", conversationId: "c1", enabled: true, messages, waiting }), { wrapper });
        expect(getCanvasAgentRun).not.toHaveBeenCalled();
        expect(result.current.runProjections).toHaveLength(1);
        expect(result.current.recoveredTool).toBeUndefined();
        expect(result.current.runProjections[0]?.runId).toBe("run-1");
    });

    test("本地无宿主时按 Run ID 恢复快照投影并暴露恢复工具事实", async () => {
        getCanvasAgentRun.mockResolvedValue(snapshot());
        const { result } = renderHook(() => useCanvasApprovalRecovery({ account: "u1", projectId: "p1", conversationId: "c1", enabled: true, messages: [], waiting }), { wrapper });
        await waitFor(() => expect(result.current.recoveredTool?.id).toBe("call-1"));
        expect(getCanvasAgentRun).toHaveBeenCalledWith("run-1", expect.any(AbortSignal));
        const projection = result.current.runProjections[0];
        expect(projection?.waitingCall?.waitingCallId).toBe("w1");
        expect(projection?.toolEvents[0]).toMatchObject({ id: "call-1", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1" });
        expect(result.current.recoveredTool?.approvalId).toBe("ap-1");
    });

    test("原 Run 已结束或归属冲突时返回只读不可用原因且不冒充可批准阶段", async () => {
        const card = {
            intent: { projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1", tool: "generate_video", stage: "media", version: 1, digest: "d", revision: 2, command: "{}" },
            approval: { approvalId: "ap-1", state: "pending", expiresAt: "2030-01-01T00:00:00Z" }, attempt: { state: "waiting" },
        };
        getCanvasAgentRun.mockResolvedValue(snapshot({ status: "completed" }));
        const terminal = renderHook(() => useCanvasApprovalRecovery({ account: "u1", projectId: "p1", conversationId: "c1", enabled: true, messages: [], waiting }), { wrapper });
        await waitFor(() => expect(terminal.result.current.runProjections[0]?.unavailableReason).toContain("原 Run 已结束"));
        const terminalResolution = resolveCanvasInteraction({
            scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" },
            work: { version: 2, waiting }, actions: [card], run: terminal.result.current.runProjections[0] || null,
        });
        expect(terminalResolution.pending).toBeUndefined();
        expect(terminalResolution.status).toBe("blocked");
        const facts = { scope: { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" as const }, work: { version: 2, waiting }, actions: [card] };
        expect(fixedInteraction({ ...facts, resolution: terminalResolution }).visible).toBe(false);
        expect(terminalResolution.blockedCode).toBe("run_terminal");
        terminal.unmount();

        getCanvasAgentRun.mockResolvedValue(snapshot({ projectId: "other" }));
        const foreign = renderHook(() => useCanvasApprovalRecovery({ account: "u1", projectId: "p1", conversationId: "c1", enabled: true, messages: [], waiting }), { wrapper });
        await waitFor(() => expect(foreign.result.current.runProjections[0]?.unavailableReason).toContain("归属与当前会话不一致"));
    });

    test("读取失败给出重新同步入口且 resync 重新回读", async () => {
        getCanvasAgentRun.mockRejectedValueOnce(new Error("网络错误"));
        const { result } = renderHook(() => useCanvasApprovalRecovery({ account: "u1", projectId: "p1", conversationId: "c1", enabled: true, messages: [], waiting }), { wrapper });
        await waitFor(() => expect(result.current.runProjections[0]?.unavailableReason).toContain("网络错误"));
        getCanvasAgentRun.mockResolvedValue(snapshot());
        await act(async () => { result.current.resync(); });
        await waitFor(() => expect(result.current.recoveredTool?.id).toBe("call-1"));
        expect(getCanvasAgentRun).toHaveBeenCalledTimes(2);
    });
});
