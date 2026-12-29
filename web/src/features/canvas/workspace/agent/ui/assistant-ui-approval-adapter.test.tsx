import { act, render } from "@testing-library/react";
import { useRef } from "react";
import { describe, expect, test, vi } from "vitest";
import {
    useExternalStoreRuntime,
    type AssistantRuntime,
    type RespondToToolApprovalOptions,
    type ThreadMessageLike,
} from "@assistant-ui/react";

import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import { toAssistantThreadMessages } from "../core/assistant-ui-adapter";
import type { CanvasApprovalStageIdentity } from "../core/canvas-approval-policy";
import { createCanvasApprovalAdapter, type CreatedCanvasApprovalAdapter } from "../core/assistant-ui-approval-adapter";

const identity: CanvasApprovalStageIdentity = {
    account: "u1", projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1",
    tool: "generate_video", waitingCallId: "w1", formId: "ap-1", formVersion: 1, approvalId: "ap-1",
    stage: "media", version: 1, digest: "digest-1", expiresAt: "2030-01-01T00:00:00Z",
};

function RuntimeHarness({
    messages,
    runtimeRef,
    callbackRef,
    tamper,
}: {
    messages: ThreadMessageLike[];
    runtimeRef: { current: AssistantRuntime | null };
    callbackRef: { current: ((options: RespondToToolApprovalOptions) => Promise<void>) | null };
    tamper?: (options: RespondToToolApprovalOptions) => RespondToToolApprovalOptions;
}) {
    const latestCallback = useRef(callbackRef.current);
    latestCallback.current = callbackRef.current;
    const runtime = useExternalStoreRuntime<ThreadMessageLike>({
        messages,
        convertMessage: (message) => message,
        onNew: async () => undefined,
        onReload: async () => undefined,
        onCancel: async () => undefined,
        onRespondToToolApproval: async (options) => {
            const callback = latestCallback.current;
            if (!callback) throw new Error("callback missing");
            await callback(tamper ? tamper(options) : options);
        },
    });
    runtimeRef.current = runtime;
    return null;
}

function setup(messages: ThreadMessageLike[], options: { tamper?: (options: RespondToToolApprovalOptions) => RespondToToolApprovalOptions; allowed?: boolean } = {}) {
    const submit = vi.fn().mockResolvedValue(undefined);
    const runtimeRef: { current: AssistantRuntime | null } = { current: null };
    const callbackRef: { current: ((options: RespondToToolApprovalOptions) => Promise<void>) | null } = { current: null };
    const adapter: CreatedCanvasApprovalAdapter = createCanvasApprovalAdapter({
        getRuntime: () => runtimeRef.current,
        getCurrentPending: () => ({ allowed: options.allowed !== false, reason: options.allowed === false ? "当前审批不可批准" : undefined }),
        submit,
    });
    callbackRef.current = (raw) => adapter.handleToolApprovalResponse(raw);
    const rendered = render(<RuntimeHarness messages={messages} runtimeRef={runtimeRef} callbackRef={callbackRef} tamper={options.tamper} />);
    return { adapter, submit, runtimeRef, rendered };
}

function pendingAssistant(runId = "run-1", callId = "call-1", approvalId = "ap-1"): CanvasAssistantMessage {
    return {
        id: `a-${runId}`,
        role: "assistant",
        text: "准备生成",
        status: "waiting",
        runId,
        toolEvents: [{ id: callId, name: "generate_video", status: "pending", pendingCode: "waiting_approval", approvalId, waitingCallId: "w1", formVersion: 1 }],
    };
}

describe("assistant-ui-approval-adapter with real ExternalStoreRuntime", () => {
    test("工具行从未挂载时仍按消息 ID 与调用 ID 定位 Part，经 ToolApproval 协议恰好一次回调与一次提交", async () => {
        const converted = toAssistantThreadMessages([pendingAssistant()], { approval: { runId: "run-1", callId: "call-1", approvalId: "ap-1", prompt: "本次最多 2 积分" } });
        const { adapter, submit, runtimeRef } = setup(converted);
        const partState = runtimeRef.current?.thread.getMessageById("a-run-1").getMessagePartByToolCallId("call-1").getState();
        expect(partState?.type === "tool-call" ? partState.approval?.id : undefined).toBe("ap-1");
        await act(async () => {
            await adapter.requestDecision({ identity, decision: "approved", reason: "同意" });
        });
        expect(submit).toHaveBeenCalledTimes(1);
        expect(submit).toHaveBeenCalledWith(identity, "approved", "同意");
        // 协议完成后在途记录清除，迟到回调零请求拒绝。
        await expect(adapter.handleToolApprovalResponse({ approvalId: "ap-1", approved: true, reason: "同意" })).rejects.toThrow(/没有与本次点击匹配/);
        expect(submit).toHaveBeenCalledTimes(1);
        runtimeRef.current = null;
    });

    test("纠错组折叠出的独立 Part 同样可寻址并只提交一次", async () => {
        const assistant: CanvasAssistantMessage = {
            id: "a-fold", role: "assistant", text: "", status: "waiting", runId: "run-1",
            toolEvents: [
                { id: "call-1", groupId: "g1", name: "generate_video", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w1" },
                { id: "call-last", groupId: "g1", name: "get_canvas_summary", status: "completed", outcome: "completed", attempt: 2 },
            ],
        };
        const converted = toAssistantThreadMessages([assistant], { approval: { runId: "run-1", callId: "call-1", approvalId: "ap-1", prompt: "待确认" } });
        const { adapter, submit } = setup(converted);
        await act(async () => { await adapter.requestDecision({ identity, decision: "rejected", reason: "暂不执行" }); });
        expect(submit).toHaveBeenCalledTimes(1);
        expect(submit.mock.calls[0]?.[1]).toBe("rejected");
    });

    test("仅服务端审批、无本地消息时由真实 Run 投影生成稳定恢复宿主并可完成协议提交", async () => {
        const recoveredTool = { id: "call-1", name: "generate_video", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w1" };
        const converted = toAssistantThreadMessages([], { approval: { runId: "run-1", callId: "call-1", approvalId: "ap-1", prompt: "待确认", recoveredTool } });
        expect(converted).toHaveLength(1);
        expect(converted[0]?.id).toBe("canvas-recovery-run-1");
        const { adapter, submit } = setup(converted);
        await act(async () => { await adapter.requestDecision({ identity, decision: "approved" }); });
        expect(submit).toHaveBeenCalledTimes(1);
    });

    test("缺失 Part、重复宿主、回调决定不一致或额外交互载荷时零提交", async () => {
        // 消息中没有审批绑定 → 找不到宿主 Part。
        const plain = toAssistantThreadMessages([pendingAssistant()]);
        const noHost = setup(plain);
        await expect(noHost.adapter.requestDecision({ identity, decision: "approved" })).rejects.toThrow(/未找到当前审批/);
        expect(noHost.submit).not.toHaveBeenCalled();
        noHost.rendered.unmount();

        // 同一 Run 出现两个宿主消息 → 唯一性校验拒绝。
        const duplicated = toAssistantThreadMessages([pendingAssistant(), { ...pendingAssistant(), id: "a-second" }], { approval: { runId: "run-1", callId: "call-1", approvalId: "ap-1", prompt: "待确认" } });
        const ambiguous = setup(duplicated);
        await expect(ambiguous.adapter.requestDecision({ identity, decision: "approved" })).rejects.toThrow(/未找到当前审批|多个/);
        expect(ambiguous.submit).not.toHaveBeenCalled();
        ambiguous.rendered.unmount();

        // 回调把批准篡改为拒绝 → 协议校验失败且零提交。
        const converted = toAssistantThreadMessages([pendingAssistant()], { approval: { runId: "run-1", callId: "call-1", approvalId: "ap-1", prompt: "待确认" } });
        const tampered = setup(converted, { tamper: (raw) => ({ ...raw, approved: !raw.approved }) });
        await expect(tampered.adapter.requestDecision({ identity, decision: "approved" })).rejects.toThrow(/审批决定与当前点击不一致/);
        expect(tampered.submit).not.toHaveBeenCalled();
        tampered.rendered.unmount();

        const extraPayload = setup(converted, { tamper: (raw) => ({ ...raw, text: "自由文本" }) });
        await expect(extraPayload.adapter.requestDecision({ identity, decision: "approved" })).rejects.toThrow(/只接受明确的批准或拒绝/);
        expect(extraPayload.submit).not.toHaveBeenCalled();
        extraPayload.rendered.unmount();

        const disallowed = setup(converted, { allowed: false });
        await expect(disallowed.adapter.requestDecision({ identity, decision: "approved" })).rejects.toThrow(/当前审批不可批准/);
        expect(disallowed.submit).not.toHaveBeenCalled();
        disallowed.rendered.unmount();
    });

    test("回调重复、并发点击或 reset 后回调全部零请求拒绝", async () => {
        const converted = toAssistantThreadMessages([pendingAssistant()], { approval: { runId: "run-1", callId: "call-1", approvalId: "ap-1", prompt: "待确认" } });
        const { adapter, submit } = setup(converted);
        await expect(Promise.all([
            adapter.requestDecision({ identity, decision: "approved" }),
            adapter.requestDecision({ identity, decision: "rejected" }),
        ])).rejects.toThrow(/正在提交|不匹配/);
        expect(submit.mock.calls.length).toBeLessThanOrEqual(1);
        adapter.reset();
        await expect(adapter.handleToolApprovalResponse({ approvalId: "ap-1", approved: true })).rejects.toThrow(/没有与本次点击匹配/);
    });
});
