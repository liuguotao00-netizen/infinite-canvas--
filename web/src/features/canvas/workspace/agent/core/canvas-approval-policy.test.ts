import { describe, expect, test } from "vitest";

import type { CanvasAgentActionCard as ActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import {
    isTrustedApiApprovalProjection,
    parseCanvasApprovalCommand,
    resolveCanvasApprovalQuote,
    resolveCanvasInteraction,
    type CanvasApprovalRunProjection,
    type CanvasApprovalScope,
} from "./canvas-approval-policy";

const apiScope: CanvasApprovalScope = { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" };

function pendingCard(overrides: {
    intent?: Partial<ActionCard["intent"]>;
    approval?: Partial<ActionCard["approval"]>;
    attempt?: Partial<ActionCard["attempt"]>;
} = {}): ActionCard {
    return {
        intent: {
            projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1",
            tool: "generate_video", stage: "media", version: 1, digest: "digest-1", revision: 2,
            command: JSON.stringify({
                operations: [{ type: "create_node", node: { id: "draft-1", title: "洗衣粉广告" } }],
                request: { NodeID: "draft-1", Prompt: "生成视频", Options: { seconds: 5, size: "720p" } },
                price: { model: "video-model", amountMicrocredits: 2_000_000, version: 1, channel: "ch-1" },
            }),
            ...overrides.intent,
        },
        approval: { approvalId: "ap-1", state: "pending", expiresAt: "2030-01-01T00:00:00Z", ...overrides.approval },
        attempt: { state: "waiting", ...overrides.attempt },
    };
}

function waiting(overrides: Partial<NonNullable<CanvasAgentWork["waiting"]>> = {}): NonNullable<CanvasAgentWork["waiting"]> {
    return { id: "w1", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false, ...overrides };
}

function runProjection(waitingValue = waiting(), overrides: Partial<CanvasApprovalRunProjection> = {}): CanvasApprovalRunProjection {
    return {
        runId: "run-1", projectId: "p1", conversationId: "c1",
        waitingCall: { waitingCallId: waitingValue.id, runtime: "api", kind: "approval", callId: waitingValue.callId, tool: waitingValue.tool, formId: waitingValue.formId, formVersion: waitingValue.formVersion, status: "waiting" },
        toolEvents: [{ id: "call-1", name: "generate_video", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w1", formVersion: 1 }],
        ...overrides,
    };
}

describe("canvas-approval-policy", () => {
    test("完整匹配的作用域、唯一 pending 卡与可信 Run 投影生成可操作阶段", () => {
        const resolution = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard()], run: runProjection(), now: Date.parse("2026-01-01T00:00:00Z") });
        expect(resolution.status).toBe("ready");
        expect(resolution.needsReread).toBe(false);
        expect(resolution.pending?.identity).toMatchObject({
            account: "u1", projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1",
            waitingCallId: "w1", approvalId: "ap-1", version: 1, digest: "digest-1", formVersion: 1,
        });
        expect(resolution.pending?.canApprove).toBe(true);
        expect(resolution.pending?.quote).toEqual({ model: "video-model", amountMicrocredits: 2_000_000 });
        expect(resolution.pending?.previews[0]).toMatchObject({ label: "新增", title: "洗衣粉广告" });
    });

    test("actions 尚未到达时显示同步中；已返回但不匹配时只要求合并回读一次", () => {
        const loading = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting() }, actions: undefined, run: runProjection() });
        expect(loading.status).toBe("syncing");
        expect(loading.blockedCode).toBe("syncing_actions");
        expect(loading.pending).toBeUndefined();
        expect(loading.needsReread).toBe(false);

        const stale = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [], run: runProjection() });
        expect(stale.status).toBe("syncing");
        expect(stale.pending).toBeUndefined();
        expect(stale.needsReread).toBe(true);
    });

    test("跨范围或重复候选拒绝选择第一条且零决定身份", () => {
        const crossScope = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard({ intent: { projectId: "other" } })], run: runProjection() });
        expect(crossScope.pending).toBeUndefined();
        expect(crossScope.status).toBe("blocked");
        expect(crossScope.blockedCode).toBe("scope_conflict");
        expect(crossScope.needsReread).toBe(false);

        const duplicate = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard(), pendingCard()], run: runProjection() });
        expect(duplicate.pending).toBeUndefined();
        expect(duplicate.status).toBe("blocked");
        expect(duplicate.blockedCode).toBe("duplicate_candidate");
    });

    test("阶段版本、等待指针或工具投影不一致时不可批准", () => {
        const versionMismatch = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting({ formVersion: 2 }) }, actions: [pendingCard()], run: runProjection() });
        expect(versionMismatch.pending).toBeUndefined();
        expect(versionMismatch.needsReread).toBe(true);

        const pointerMismatch = resolveCanvasInteraction({
            scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard()],
            run: runProjection(waiting(), { waitingCall: { waitingCallId: "w-old", runtime: "api", callId: "call-1", formId: "ap-1", formVersion: 1, status: "waiting" } }),
        });
        expect(pointerMismatch.pending).toBeUndefined();
        expect(pointerMismatch.status).toBe("blocked");
        expect(pointerMismatch.needsRunRecovery).toBe(true);

        const toolMismatch = resolveCanvasInteraction({
            scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard()],
            run: runProjection(waiting(), { toolEvents: [{ id: "call-1", name: "generate_video", status: "completed", outcome: "completed" }] }),
        });
        expect(toolMismatch.pending).toBeUndefined();
        expect(toolMismatch.needsRunRecovery).toBe(true);
        expect(isTrustedApiApprovalProjection(runProjection(), waiting(), apiScope)).toBe(true);
        expect(isTrustedApiApprovalProjection(runProjection(waiting(), { toolEvents: [] }), waiting(), apiScope)).toBe(false);
    });

    test("不可用的 Run 投影仅给出只读原因", () => {
        const resolution = resolveCanvasInteraction({
            scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard()],
            run: { runId: "run-1", toolEvents: [], unavailableReason: "原 Run 已结束，该审批不再可操作" },
        });
        expect(resolution.pending).toBeUndefined();
        expect(resolution.status).toBe("blocked");
        expect(resolution.blockedCode).toBe("run_untrusted");
        expect(resolution.blockedReason).toContain("原 Run 已结束");
        expect(resolution.needsRunRecovery).toBe(false);
    });

    test("已过期阶段立即撤掉决定身份并触发回读", () => {
        const resolution = resolveCanvasInteraction({
            scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard({ approval: { expiresAt: "2025-01-01T00:00:00Z" } })], run: runProjection(),
            now: Date.parse("2026-01-01T00:00:00Z"),
        });
        expect(resolution.pending).toBeDefined();
        expect(resolution.pending?.identity).toBeUndefined();
        expect(resolution.pending?.canApprove).toBe(false);
        expect(resolution.pending?.canReject).toBe(false);
        expect(resolution.status).toBe("syncing");
        expect(resolution.blockedCode).toBe("expired");
        expect(resolution.needsReread).toBe(true);
    });

    test("付费报价缺失时明确缺失并禁止批准，但不把未知金额当 0", () => {
        const command = parseCanvasApprovalCommand(JSON.stringify({ operations: [{ type: "create_node", node: { id: "n" } }], request: { NodeID: "n", Prompt: "x" }, price: { model: "", amountMicrocredits: undefined } }));
        expect(resolveCanvasApprovalQuote(command)).toEqual({ missing: true });
        const broken = pendingCard({ intent: { command: JSON.stringify({ operations: [{ type: "create_node", node: { id: "n" } }], request: { NodeID: "n", Prompt: "x" }, price: {} }) } });
        const resolution = resolveCanvasInteraction({ scope: apiScope, work: { version: 3, waiting: waiting() }, actions: [broken], run: runProjection() });
        expect(resolution.pending?.canApprove).toBe(false);
        expect(resolution.pending?.approveBlockedReason).toContain("报价信息不完整");
        expect(resolution.pending?.canReject).toBe(true);
        expect(resolution.pending?.quote).toBeUndefined();
    });

    test("表单回答只在等待与表单 ID/版本/运行时精确匹配时可用，且不能激活审批", () => {
        const form = { id: "f1", version: 2, state: "waiting_input", fields: [{ id: "q", label: "问题", kind: "single", options: ["A"] }], expires: "2030-01-01T00:00:00Z" };
        const valid = resolveCanvasInteraction({
            scope: apiScope, work: { version: 3, form, waiting: { id: "wf", runtime: "api", kind: "form", runId: "r1", callId: "c", tool: "present_choices", formId: "f1", formVersion: 2, status: "waiting", canResume: false } }, actions: [],
        });
        expect(valid.canAnswerForm).toBe(true);
        expect(valid.pending).toBeUndefined();
        const oldVersion = resolveCanvasInteraction({
            scope: apiScope, work: { version: 3, form, waiting: { id: "wf", runtime: "api", kind: "form", runId: "r1", callId: "c", tool: "present_choices", formId: "f1", formVersion: 1, status: "waiting", canResume: false } }, actions: [],
        });
        expect(oldVersion.canAnswerForm).toBe(false);
        expect(oldVersion.pending).toBeUndefined();
    });

    test("继续与核对只来自当前作用域权威卡，已完成画布审批不再生成旧撤销卡", () => {
        const resumable = pendingCard({ approval: { approvalId: "ap-ready", state: "approved" }, attempt: { state: "ready" } });
        const recoverable = pendingCard({ approval: { approvalId: "ap-recover", state: "approved" }, attempt: { state: "unconfirmed" } });
        const inProgress = pendingCard({ approval: { approvalId: "ap-progress", state: "approved" }, attempt: { state: "claimed", receipt: JSON.stringify({ inProgress: true }) } });
        const completedCanvas = pendingCard({
            intent: { tool: "update_node", stage: "canvas", command: JSON.stringify({ operations: [{ type: "patch_node", id: "n1", patch: { title: "新" } }] }) },
            approval: { approvalId: "ap-completed", state: "approved" }, attempt: { state: "completed" },
        });
        const foreign = { ...resumable, intent: { ...resumable.intent, conversationId: "other" }, approval: { ...resumable.approval, approvalId: "ap-foreign" } };
        const resolution = resolveCanvasInteraction({ scope: apiScope, work: { version: 3 }, actions: [resumable, resumable, recoverable, inProgress, completedCanvas, foreign] });
        expect(resolution.cards.map((item) => item.kind)).toEqual(["resumable", "recoverable"]);
        expect(resolution.cards.every((item) => item.identity === undefined)).toBe(true);
        expect(resolution.pending).toBeUndefined();
    });

    test("外部 Agent 不依赖 API Run 投影，但拒绝其他运行时的等待", () => {
        const externalScope: CanvasApprovalScope = { account: "u1", projectId: "p1", conversationId: "c-external", runtime: "external" };
        const card = pendingCard({
            intent: { runtime: "external", conversationId: "c-external", runId: "run-external", callId: "call-external" },
        });
        const externalWaiting = waiting({ runtime: "external", runId: "run-external", callId: "call-external" });
        const resolution = resolveCanvasInteraction({ scope: externalScope, work: { version: 3, waiting: externalWaiting }, actions: [card], run: null });
        expect(resolution.status).toBe("ready");
        expect(resolution.pending?.identity?.runtime).toBe("external");

        const wrongRuntime = resolveCanvasInteraction({ scope: externalScope, work: { version: 3, waiting: waiting() }, actions: [pendingCard()], run: null });
        expect(wrongRuntime.pending).toBeUndefined();
        expect(wrongRuntime.status).toBe("none");
    });

    test("generate_media_batch 批量审批卡识别批量封顶报价（含免单 0）并生成带 nodeId 预览条目，canApprove=true", () => {
        const batchWaiting = waiting({ tool: "generate_media_batch", formId: "ap-batch-1", callId: "call-batch-1" });
        const batchRun = runProjection(batchWaiting, {
            toolEvents: [{ id: "call-batch-1", name: "generate_media_batch", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-batch-1", waitingCallId: "w1", formVersion: 1 }],
        });
        const batchCard = pendingCard({
            intent: {
                tool: "generate_media_batch",
                stage: "media",
                callId: "call-batch-1",
                command: JSON.stringify({
                    batchId: "batch-99",
                    mode: "video",
                    totalItems: 3,
                    concurrency: 2,
                    canary: true,
                    capMicrocredits: 6_000_000,
                    summary: "批量生成 3 项 video（并发 2，总额封顶 6 积分）",
                    model: "seedance-pro",
                    items: [
                        { index: 0, nodeId: "node-a", title: "分镜1" },
                        { index: 1, nodeId: "node-b", title: "分镜2" },
                    ],
                }),
            },
            approval: { approvalId: "ap-batch-1" },
        });
        const resolution = resolveCanvasInteraction({
            scope: apiScope,
            work: { version: 3, waiting: batchWaiting },
            actions: [batchCard],
            run: batchRun,
            now: Date.parse("2026-01-01T00:00:00Z"),
        });
        expect(resolution.status).toBe("ready");
        expect(resolution.pending?.quoteMissing).toBeUndefined();
        expect(resolution.pending?.canApprove).toBe(true);
        expect(resolution.pending?.quote).toMatchObject({
            model: "seedance-pro",
            amountMicrocredits: 6_000_000,
            chargeLimitMicrocredits: 6_000_000,
            batch: {
                batchId: "batch-99",
                mode: "video",
                totalItems: 3,
                concurrency: 2,
                canary: true,
                capMicrocredits: 6_000_000,
            },
        });
        expect(resolution.pending?.previews).toEqual([
            { label: "#1", title: "分镜1", detail: "批量视频", nodeId: "node-a" },
            { label: "#2", title: "分镜2", detail: "批量视频", nodeId: "node-b" },
        ]);

        // 免单 0 积分且无 items 明细时仍合法可批准
        const freeQuote = resolveCanvasApprovalQuote(
            parseCanvasApprovalCommand(JSON.stringify({
                batchId: "batch-free",
                mode: "audio",
                totalItems: 2,
                concurrency: 1,
                canary: false,
                capMicrocredits: 0,
                summary: "免费批量配音 2 项",
            })),
            "generate_media_batch",
        );
        expect(freeQuote.missing).toBe(false);
        expect(freeQuote.quote?.amountMicrocredits).toBe(0);
        expect(freeQuote.quote?.batch?.mode).toBe("audio");
    });
});
