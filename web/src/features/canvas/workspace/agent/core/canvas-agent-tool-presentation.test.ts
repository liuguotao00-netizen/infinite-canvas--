import assert from "node:assert/strict";
import { test } from "vitest";

import { CANVAS_AGENT_GENERATED_TOOL_SCHEMAS } from "../canvas-agent-tool-schemas.generated";
import {
    canvasAgentToolCardView,
    classifyCanvasAgentToolResult,
    foldCanvasAgentToolEvents,
    hasCanvasAgentToolMeta,
} from "@/features/canvas/lib/canvas-agent-tool-presentation";
import type { CanvasAgentToolEvent } from "@/shared/types/canvas";

test("every canonical generated tool has presentation metadata", () => {
    const missing = CANVAS_AGENT_GENERATED_TOOL_SCHEMAS.map((item) => item.function.name).filter((name) => !hasCanvasAgentToolMeta(name));
    assert.deepEqual(missing, []);
    assert.equal(CANVAS_AGENT_GENERATED_TOOL_SCHEMAS.length, 49);
});

test("classifyCanvasAgentToolResult fills errorClass and requiredAction without treating deferred/waiting as failure", () => {
    const notFound = classifyCanvasAgentToolResult("get_node", { ok: false, code: "node_not_found", message: "missing" });
    assert.equal(notFound.errorClass, "state_conflict");
    assert.equal(notFound.errorClassLabel, "状态冲突");
    assert.equal(notFound.requiredAction, "reread_canvas");
    const budget = classifyCanvasAgentToolResult("generate_image", { ok: false, code: "generation_budget_exceeded", message: "limit" });
    assert.equal(budget.errorClass, "admission_failure");
    assert.equal(budget.requiredAction, "report_to_user");
    const validation = classifyCanvasAgentToolResult("apply_canvas_batch", { ok: false, code: "tool_validation_failed", message: "bad ref" });
    assert.equal(validation.errorClass, "invalid_arguments");
    assert.equal(validation.requiredAction, "fix_arguments");
    const timeout = classifyCanvasAgentToolResult("get_node", { ok: false, code: "timeout", message: "slow" });
    assert.equal(timeout.deferredCode, "timeout");
    assert.equal(timeout.requiredAction, "report_to_user");
    const stepTimeout = classifyCanvasAgentToolResult("get_node", { ok: false, code: "step_timeout", message: "step slow" });
    assert.equal(stepTimeout.errorClass, "timeout");
    assert.equal(stepTimeout.requiredAction, "report_to_user");
    const deferred = classifyCanvasAgentToolResult("generate_image", { ok: false, code: "approval_deferred" });
    assert.equal(deferred.errorClass, undefined);
    assert.equal(deferred.requiredAction, "resend");
    const waiting = classifyCanvasAgentToolResult("generate_image", { ok: false, code: "waiting_approval" });
    assert.equal(waiting.errorClass, undefined);
    assert.equal(waiting.pendingCode, "waiting_approval");
    const pendingReview = classifyCanvasAgentToolResult("generate_video", {
        ok: false, code: "needs_review", pending: true, pendingCode: "needs_review", errorClass: "unknown", errorClassLabel: "未知错误",
    });
    assert.equal(pendingReview.pendingCode, "needs_review");
    assert.equal(pendingReview.pending, true);
    assert.equal(pendingReview.retryable, false);
    const interrupted = classifyCanvasAgentToolResult("update_node", { ok: false, code: "tool_interrupted", errorClass: "state_conflict", requiredAction: "review", retryable: false });
    assert.equal(interrupted.pendingCode, "interrupted");
    assert.equal(interrupted.errorClassLabel, "状态冲突");
    const superseded = classifyCanvasAgentToolResult("generate_image", { ok: false, code: "superseded_by_node", deferred: true, deferredCode: "superseded_by_node" });
    assert.equal(superseded.deferredCode, "superseded_by_node");
    assert.equal(superseded.requiredAction, "resend");
    assert.equal(superseded.errorClass, undefined);
    const deferredWithActions = canvasAgentToolCardView(card({
        status: "deferred", deferredCode: "approval_deferred",
        completedActions: [{ callId: "c0", name: "create_text_node", outcome: "draft_created", summary: "已创建文本草稿" }],
    }));
    assert.equal(deferredWithActions.tone, "deferred");
    assert.ok(deferredWithActions.details.some((detail) => detail.includes("已完成前置动作") && detail.includes("create_text_node")));
    const ok = classifyCanvasAgentToolResult("get_node", { ok: true });
    assert.equal(ok.errorClass, undefined);
});

function card(overrides: Partial<CanvasAgentToolEvent>): CanvasAgentToolEvent {
    return { id: "c1", name: "generate_image", status: "running", ...overrides };
}

test("工具卡覆盖草稿、提交、等待、执行完成与真实失败，只有真实失败标红", () => {
    const running = canvasAgentToolCardView(card({ status: "running" }));
    assert.equal(running.tone, "running");
    assert.equal(running.terminal, false);

    const draft = canvasAgentToolCardView(card({
        status: "completed", outcome: "draft_created",
        delivery: { draft: { nodeId: "n1", submitted: false } },
    }));
    assert.match(draft.statusLabel, /草稿/);
    assert.match(draft.statusLabel, /尚未提交/);
    assert.ok(draft.details.some((detail) => detail.includes("n1")));

    const submitted = canvasAgentToolCardView(card({
        status: "completed", outcome: "submitted", taskId: "task-1",
        delivery: { submission: { submitted: true, taskId: "task-1" }, generation: { status: "running", taskId: "task-1" } },
    }));
    assert.match(submitted.statusLabel, /已提交，生成中/);
    assert.match(submitted.hint || "", /任务提交成功/);
    assert.ok(submitted.details.some((detail) => detail.includes("task-1")));
    assert.notEqual(submitted.tone, "error");

    const submittedDone = canvasAgentToolCardView(card({
        status: "completed", outcome: "submitted", taskId: "task-1",
        delivery: { submission: { submitted: true, taskId: "task-1" }, generation: { status: "success", taskId: "task-1" } },
    }));
    assert.equal(submittedDone.statusLabel, "已提交，生成完成");

    const executed = canvasAgentToolCardView(card({ status: "completed", outcome: "executed", summary: "已写入画布", correctionStatus: "recovered" }));
    assert.equal(executed.statusLabel, "已执行");
    assert.equal(executed.summary, "已写入画布");
    assert.equal(executed.tone, "success");
    assert.ok(executed.details.some((detail) => detail.includes("已自动纠正")));
    assert.ok(!executed.details.some((detail) => detail.includes("recovered")));

    const correcting = canvasAgentToolCardView(card({ status: "failed", code: "tool_validation_failed", correctionStatus: "correcting" }));
    assert.ok(correcting.details.some((detail) => detail.includes("正在自动纠正")));
    assert.ok(!correcting.details.some((detail) => detail.includes("correcting")));

    const failed = canvasAgentToolCardView(card({
        status: "failed", code: "node_not_found", errorClass: "state_conflict", errorClassLabel: "状态冲突",
        requiredAction: "reread_canvas", retryable: false, field: "nodeId", issue: "节点不存在",
        expected: "有效节点 ID", guidance: "先重新读取画布", exampleArguments: { nodeId: "n1" },
        correctionStatus: "exhausted",
    }));
    assert.equal(failed.tone, "error");
    assert.equal(failed.color, "#ef4444");
    assert.ok(failed.details.some((detail) => detail.includes("状态冲突")));
    assert.ok(failed.details.some((detail) => detail.includes("nodeId")));
    assert.ok(failed.details.some((detail) => detail.includes("有效节点 ID")));
    assert.ok(failed.details.some((detail) => detail.includes("先重新读取画布")));
    assert.match(failed.hint || "", /重新读取画布/);
    assert.ok(failed.details.some((detail) => detail.includes("自动纠正已耗尽")));
});

test("等待审批/输入、待核对与中断都不是失败也不标红", () => {
    const approval = canvasAgentToolCardView(card({ status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1" }));
    assert.equal(approval.statusLabel, "等待审批");
    assert.equal(approval.tone, "waiting");
    assert.notEqual(approval.color, "#ef4444");
    assert.match(approval.hint || "", /审批等待不是失败/);
    assert.equal(approval.terminal, false);

    const input = canvasAgentToolCardView(card({ status: "pending", pendingCode: "waiting_input", waitingCallId: "w1" }));
    assert.equal(input.statusLabel, "等待输入");
    assert.equal(input.tone, "waiting");
    assert.equal(input.terminal, false);

    const review = canvasAgentToolCardView(card({ status: "pending", pendingCode: "needs_review", reason: "timeout" }));
    assert.equal(review.statusLabel, "待核对");
    assert.equal(review.tone, "review");
    assert.notEqual(review.color, "#ef4444");
    assert.equal(review.terminal, false);

    const interrupted = canvasAgentToolCardView(card({ status: "pending", pendingCode: "interrupted" }));
    assert.equal(interrupted.statusLabel, "中断待核对");
    assert.equal(interrupted.tone, "review");
    assert.match(interrupted.hint || "", /失租不等于失败/);
});

test("拒绝、过期、失权、接管、未执行与取消展示为 deferred 非错误", () => {
    const cases: Array<[CanvasAgentToolEvent["deferredCode"], string]> = [
        ["approval_deferred", "未执行（等待审批）"],
        ["approval_rejected", "已拒绝，未执行"],
        ["approval_expired", "审批已过期，未执行"],
        ["approval_invalidated", "审批已失效，未执行"],
        ["superseded_by_node", "已由手动任务接管"],
        ["timeout", "超时，未执行"],
        ["cancelled", "已取消，未执行"],
    ];
    for (const [deferredCode, label] of cases) {
        const view = canvasAgentToolCardView(card({ status: "deferred", deferredCode, userTaskId: "task-user" }));
        assert.equal(view.statusLabel, label);
        assert.equal(view.tone, "deferred");
        assert.notEqual(view.color, "#ef4444");
        assert.equal(view.terminal, true);
    }
    const approvalDeferred = canvasAgentToolCardView(card({
        status: "deferred", deferredCode: "approval_deferred",
        requiredAction: "resend", summary: "前置审批暂停，同批调用未执行",
        waitingCallId: "w12", approvalId: "ap-12",
    }));
    assert.match(approvalDeferred.summary, /前置审批暂停/);
    assert.ok(approvalDeferred.details.some((detail) => detail.includes("ap-12")));
    assert.ok(approvalDeferred.details.some((detail) => detail.includes("w12")));
    const superseded = canvasAgentToolCardView(card({ status: "deferred", deferredCode: "superseded_by_node", userTaskId: "task-user" }));
    assert.match(superseded.hint || "", /不重复建单扣费/);
});

test("生成部分物化、回写失败与结算待核对分别展示且不伪造成功/成片/退款", () => {
    const partial = canvasAgentToolCardView(card({
        status: "completed", outcome: "materialized",
        delivery: {
            generation: { status: "succeeded" },
            materialization: { expected: 3, materialized: 2, failedOutputIndexes: [2] },
            writeback: { state: "failed" },
            billing: { state: "pending_review" },
        },
    }));
    assert.match(partial.statusLabel, /部分物化（2\/3）/);
    assert.match(partial.statusLabel, /回写失败/);
    assert.match(partial.statusLabel, /结算待核对/);
    assert.equal(partial.tone, "review");
    assert.notEqual(partial.tone, "error");
    assert.ok(partial.details.some((detail) => detail.includes("2")));
    assert.doesNotMatch(partial.statusLabel, /退款|成片/);

    const allFailed = canvasAgentToolCardView(card({
        status: "completed", outcome: "materialized",
        delivery: { materialization: { expected: 2, materialized: 0, failedOutputIndexes: [0, 1] } },
    }));
    assert.match(allFailed.statusLabel, /物化失败/);
    assert.equal(allFailed.tone, "review");

    const writebackAndBillingReview = canvasAgentToolCardView(card({
        status: "completed", outcome: "materialized",
        delivery: { materialization: { expected: 1, materialized: 1 }, writeback: { state: "failed" }, billing: { state: "pending_review" } },
    }));
    assert.match(writebackAndBillingReview.statusLabel, /回写失败/);
    assert.match(writebackAndBillingReview.statusLabel, /结算待核对/);
    assert.equal(writebackAndBillingReview.tone, "review");

    const refunded = canvasAgentToolCardView(card({
        status: "completed", outcome: "materialized",
        delivery: { materialization: { expected: 1, materialized: 1 }, billing: { state: "refunded" } },
    }));
    assert.match(refunded.statusLabel, /账单已退款/);
});

test("旧状态或缺失 outcome 的历史记录显式待核对，不回落旧展示逻辑", () => {
    const legacyStatus = canvasAgentToolCardView({ id: "c1", name: "generate_image", status: "success" as unknown as CanvasAgentToolEvent["status"] });
    assert.equal(legacyStatus.statusLabel, "待核对");
    assert.equal(legacyStatus.tone, "review");
    assert.notEqual(legacyStatus.color, "#ef4444");
    const missingOutcome = canvasAgentToolCardView({ id: "c2", name: "generate_image", status: "completed" });
    assert.equal(missingOutcome.statusLabel, "待核对");
    assert.equal(missingOutcome.tone, "review");
    assert.match(missingOutcome.hint || "", /不猜测/);
});

test("按明确纠错 groupId 折叠并保留明细，不凭同名工具合并", () => {
    const groups = foldCanvasAgentToolEvents([
        { id: "c1", groupId: "g1", name: "generate_image", status: "failed", attempt: 1, maxAttempts: 3, code: "tool_validation_failed", errorClass: "invalid_arguments", requiredAction: "fix_arguments", retryable: true },
        { id: "c2", groupId: "g2", name: "generate_image", status: "failed", errorClass: "upstream_failure", requiredAction: "retry", retryable: true, code: "generation_failed" },
        { id: "c2b", groupId: "g1", name: "generate_image", status: "failed", attempt: 1, code: "tool_validation_failed" },
        { id: "c3", groupId: "g1", name: "generate_image", status: "completed", attempt: 2, maxAttempts: 3, outcome: "executed" },
        { id: "c4", groupId: "c4", name: "get_node", status: "completed", outcome: "completed" },
        { id: "c5", name: "get_node", status: "completed", outcome: "completed" },
    ]);
    assert.deepEqual(groups.map((group) => group.primary.id), ["c1", "c2", "c3", "c4", "c5"]);
    const retryGroup = groups[2]!;
    assert.equal(retryGroup.folded, true);
    assert.equal(retryGroup.attempts.length, 2);
    assert.equal(retryGroup.primary.id, "c3");
    assert.equal(retryGroup.primary.status, "completed");
    assert.equal(retryGroup.attempts[0]?.code, "tool_validation_failed");
    const second = groups[1]!;
    assert.equal(second.folded, false);
    const standalone = groups.filter((group) => group.key === "c4" || group.key === "c5");
    assert.equal(standalone.length, 2);
});
