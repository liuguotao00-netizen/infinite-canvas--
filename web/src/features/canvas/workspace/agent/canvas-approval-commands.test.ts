import { beforeEach, describe, expect, test, vi } from "vitest";

const api = vi.hoisted(() => ({ decideAgentAction: vi.fn(), requoteAgentAction: vi.fn() }));
vi.mock("@/features/canvas/services/api/agent-control", () => api);

import type { CanvasAgentActionCard as ActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { resolveCanvasInteraction, type CanvasApprovalScope } from "./canvas-approval-policy";
import { requoteCanvasApproval, submitCanvasApproval, undoRequest, type CanvasApprovalFacts } from "./canvas-approval-commands";

const scope: CanvasApprovalScope = { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" };

function pendingCard(): ActionCard {
    return {
        intent: {
            projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1",
            tool: "generate_video", stage: "media", version: 1, digest: "digest-1", revision: 2,
            command: JSON.stringify({
                operations: [{ type: "create_node", node: { id: "draft-1", title: "广告视频" } }],
                request: { NodeID: "draft-1", Prompt: "生成广告", Options: { seconds: 5 } },
                price: { model: "video-model", amountMicrocredits: 2_000_000, version: 1, channel: "ch-1" },
            }),
        },
        approval: { approvalId: "ap-1", state: "pending", expiresAt: "2030-01-01T00:00:00Z" },
        attempt: { state: "waiting" },
    };
}

function validFacts(): CanvasApprovalFacts {
    return {
        account: "u1", projectId: "p1", conversationId: "c1",
        work: { version: 3, waiting: { id: "w1", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false } },
        actions: [pendingCard()],
        run: {
            runId: "run-1", projectId: "p1", conversationId: "c1",
            waitingCall: { waitingCallId: "w1", runtime: "api", kind: "approval", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting" },
            toolEvents: [{ id: "call-1", name: "generate_video", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w1", formVersion: 1 }],
        },
    };
}

describe("canvas-approval-commands", () => {
    beforeEach(() => {
        api.decideAgentAction.mockReset();
        api.requoteAgentAction.mockReset();
        api.decideAgentAction.mockResolvedValue(pendingCard());
        api.requoteAgentAction.mockResolvedValue(pendingCard());
    });

    test("首次决定按原阶段与 `${approvalId}:${decision}` 幂等键只提交一次", async () => {
        const facts = validFacts();
        const identity = resolveCanvasInteraction({ scope, work: facts.work, actions: facts.actions, run: facts.run }).pending!.identity!;
        await submitCanvasApproval({ scope, request: { purpose: "first", identity, decision: "rejected", reason: "暂不需要" }, readFacts: () => facts });
        expect(api.decideAgentAction).toHaveBeenCalledWith({
            projectId: "p1", conversationId: "c1", approvalId: "ap-1", version: 1, digest: "digest-1",
            idempotencyKey: "ap-1:rejected", decision: "rejected", reason: "暂不需要",
        });
        expect(api.requoteAgentAction).not.toHaveBeenCalled();
    });

    test("阶段摘要/版本过期、跨账号/范围或重复候选时零请求拒绝", async () => {
        const facts = validFacts();
        const identity = resolveCanvasInteraction({ scope, work: facts.work, actions: facts.actions, run: facts.run }).pending!.identity!;
        await expect(submitCanvasApproval({ scope, request: { purpose: "first", identity: { ...identity, digest: "old" }, decision: "approved" }, readFacts: () => facts })).rejects.toThrow(/阶段|同步/);
        await expect(submitCanvasApproval({ scope: { ...scope, account: "u2" }, request: { purpose: "first", identity, decision: "approved" }, readFacts: () => facts })).rejects.toThrow(/账号/);
        await expect(submitCanvasApproval({ scope, request: { purpose: "first", identity, decision: "approved" }, readFacts: () => ({ ...facts, actions: [pendingCard(), pendingCard()] }) })).rejects.toThrow(/多个审批候选/);
        await expect(submitCanvasApproval({ scope, request: { purpose: "first", identity, decision: "approved" }, readFacts: () => ({ ...facts, run: null }) })).rejects.toThrow(/同步|投影|审批/);
        expect(api.decideAgentAction).not.toHaveBeenCalled();
    });

    test("冻结撤销身份后，最近记录或原版本变化均零请求", async () => {
        const base = pendingCard();
        const original = { ...base, intent: { ...base.intent, stage: "canvas", tool: "update_node" }, approval: { ...base.approval, state: "approved" }, attempt: { state: "completed" } };
        const request = undoRequest(scope, original);
        for (const patch of [{ runId: "r2" }, { callId: "c2" }, { version: 2 }, { digest: "changed" }]) {
            const changed = { ...original, intent: { ...original.intent, ...patch } };
            await expect(submitCanvasApproval({ scope, request, readFacts: () => ({ ...validFacts(), actions: [changed] }) })).rejects.toThrow(/不可撤销/);
        }
        const newer = { ...original, approval: { ...original.approval, approvalId: "newer" } };
        await expect(submitCanvasApproval({ scope, request, readFacts: () => ({ ...validFacts(), actions: [newer, original] }) })).rejects.toThrow(/不可撤销/);
        expect(api.decideAgentAction).not.toHaveBeenCalled();
    });

    test("继续已批准、核对与撤销使用共享命令且不触碰首次批准回调", async () => {
        const base = pendingCard();
        const work: CanvasAgentWork = { version: 3 };
        const resume = { ...base, approval: { ...base.approval, approvalId: "ap-ready", state: "approved" }, attempt: { state: "ready" } };
        const facts: CanvasApprovalFacts = { account: "u1", projectId: "p1", conversationId: "c1", work, actions: [resume] };
        await submitCanvasApproval({ scope, request: { purpose: "resume", approvalId: "ap-ready" }, readFacts: () => facts });
        expect(api.decideAgentAction).toHaveBeenCalledWith(expect.objectContaining({ approvalId: "ap-ready", decision: "approved", idempotencyKey: "ap-ready:approved" }));
        await expect(submitCanvasApproval({ scope, request: { purpose: "resume", approvalId: "missing" }, readFacts: () => facts })).rejects.toThrow(/没有可继续/);
        await expect(submitCanvasApproval({ scope, request: { purpose: "observe", approvalId: "ap-ready" }, readFacts: () => facts })).rejects.toThrow(/无需核对/);
        await expect(submitCanvasApproval({ scope, request: undoRequest(scope, resume), readFacts: () => facts })).rejects.toThrow(/不可撤销/);
        expect(api.decideAgentAction).toHaveBeenCalledTimes(1);
    });

    test("重新报价只允许当前 pending 的媒体阶段且不会自动批准", async () => {
        const facts = validFacts();
        await requoteCanvasApproval({
            scope,
            requote: { approvalId: "ap-1", version: 1, digest: "digest-1", args: { prompt: "新提示词" }, selection: { modelKey: "video-model" } },
            readFacts: () => facts,
        });
        expect(api.requoteAgentAction).toHaveBeenCalledWith({ approvalId: "ap-1", version: 1, digest: "digest-1", args: { prompt: "新提示词" }, selection: { modelKey: "video-model" }, projectId: "p1", conversationId: "c1" });
        expect(api.decideAgentAction).not.toHaveBeenCalled();
        await expect(requoteCanvasApproval({
            scope,
            requote: { approvalId: "ap-1", version: 2, digest: "digest-1", args: {}, selection: {} },
            readFacts: () => facts,
        })).rejects.toThrow(/版本已变化/);
        const canvasFacts: CanvasApprovalFacts = { ...facts, actions: [{ ...pendingCard(), intent: { ...pendingCard().intent, stage: "canvas" } }] };
        await expect(requoteCanvasApproval({
            scope,
            requote: { approvalId: "ap-1", version: 1, digest: "digest-1", args: {}, selection: {} },
            readFacts: () => canvasFacts,
        })).rejects.toThrow(/不支持重新报价/);
        expect(api.requoteAgentAction).toHaveBeenCalledTimes(1);
    });
});
