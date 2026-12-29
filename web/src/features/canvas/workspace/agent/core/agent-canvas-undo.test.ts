import { describe, expect, test } from "vitest";

import type { CanvasAgentToolEvent, CanvasUndoReceipt } from "@/shared/types/canvas-assistant-session";
import {
    agentCanvasUndoTarget,
    canvasUndoErrorMessage,
    extractCanvasUndoReceipt,
    isLatestUndoableStepInRun,
    markToolEventsUndone,
    preserveUndoneToolStatus,
} from "./agent-canvas-undo";

const HASH_A = "a".repeat(64);
const HASH_B = "0123456789abcdef".repeat(4);
const HASH_UPPER = "ABCDEF0123456789".repeat(4);

function receipt(overrides: Partial<CanvasUndoReceipt> = {}): CanvasUndoReceipt {
    return {
        runId: "run-1",
        canvasId: "canvas-1",
        stepId: "call-1",
        expectedSnapshotHash: HASH_A,
        ...overrides,
    };
}

function completedEvent(overrides: Partial<CanvasAgentToolEvent> = {}): CanvasAgentToolEvent {
    return {
        id: "call-1",
        name: "update_node",
        status: "completed",
        outcome: "executed",
        undo: receipt(),
        undoStatus: "applied",
        ...overrides,
    };
}

describe("agent-canvas-undo 纯规则", () => {
    test("agentCanvasUndoTarget 严格校验状态、64 位十六进制哈希、核心标识与未撤销状态", () => {
        expect(agentCanvasUndoTarget(completedEvent())).toEqual(receipt());
        expect(agentCanvasUndoTarget(completedEvent({
            undo: receipt({ runId: " run-1 ", canvasId: " canvas-1 ", stepId: " call-1 ", expectedSnapshotHash: HASH_UPPER }),
        }))).toEqual({
            runId: "run-1",
            canvasId: "canvas-1",
            stepId: "call-1",
            expectedSnapshotHash: HASH_UPPER,
        });

        // 已撤销或非完成态拒绝
        expect(agentCanvasUndoTarget(completedEvent({ undoStatus: "undone" }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ status: "running" }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ status: "pending" }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ status: "failed" }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ status: "deferred" }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ undo: undefined }))).toBeNull();

        // 哈希非法或关键字段为空拒绝
        expect(agentCanvasUndoTarget(completedEvent({ undo: receipt({ expectedSnapshotHash: "short" }) }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ undo: receipt({ expectedSnapshotHash: "g".repeat(64) }) }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ undo: receipt({ expectedSnapshotHash: "a".repeat(65) }) }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ undo: receipt({ runId: "   " }) }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ undo: receipt({ canvasId: "" }) }))).toBeNull();
        expect(agentCanvasUndoTarget(completedEvent({ undo: receipt({ stepId: "" }) }))).toBeNull();
    });

    test("extractCanvasUndoReceipt 优先读取顶层 undo，缺失时兜底读取 result.undo", () => {
        const direct = receipt({ stepId: "step-direct", expectedSnapshotHash: HASH_A });
        const nested = receipt({ stepId: "step-nested", expectedSnapshotHash: HASH_B });
        expect(extractCanvasUndoReceipt({ undo: direct, result: { undo: nested } })).toEqual(direct);
        expect(extractCanvasUndoReceipt({ result: { undo: nested } })).toEqual(nested);
        expect(extractCanvasUndoReceipt({ undo: { stepId: "bad" }, result: { undo: nested } })).toEqual(nested);
        expect(extractCanvasUndoReceipt({ result: { undo: { runId: "r", canvasId: "c", stepId: "s", expectedSnapshotHash: "bad" } } })).toBeUndefined();
    });

    test("isLatestUndoableStepInRun 仅允许同 Run 最新一条有效未撤销画布突变撤销", () => {
        const step1 = completedEvent({ id: "call-1", undo: receipt({ stepId: "call-1", expectedSnapshotHash: HASH_A }) });
        const readStep = completedEvent({ id: "call-read", name: "get_node", undo: undefined, undoStatus: undefined });
        const step2 = completedEvent({ id: "call-2", undo: receipt({ stepId: "call-2", expectedSnapshotHash: HASH_B }) });
        const otherRun = completedEvent({ id: "call-other", undo: receipt({ runId: "run-2", stepId: "call-other", expectedSnapshotHash: HASH_B }) });

        const list = [step1, readStep, step2, otherRun];
        expect(isLatestUndoableStepInRun(step1.undo!, list)).toBe(false);
        expect(isLatestUndoableStepInRun(step2.undo!, list)).toBe(true);
        expect(isLatestUndoableStepInRun(otherRun.undo!, list)).toBe(true);

        // step2 撤销后，step1 成为同 Run 最新有效未撤销突变
        const afterStep2Undone = markToolEventsUndone(list, "call-2", "run-1");
        expect(isLatestUndoableStepInRun(step1.undo!, afterStep2Undone)).toBe(true);

        // 未传入列表时单卡默认允许
        expect(isLatestUndoableStepInRun(step1.undo!)).toBe(true);
    });

    test("markToolEventsUndone 与 preserveUndoneToolStatus 保持单调幂等且防跨 Run 误标", () => {
        const step1 = completedEvent({ id: "call-1", undo: receipt({ runId: "run-1", stepId: "call-1" }) });
        const otherRun = completedEvent({ id: "call-1", undo: receipt({ runId: "run-2", stepId: "call-1" }) });

        const marked = markToolEventsUndone([step1, otherRun], "call-1", "run-1");
        expect(marked[0]?.undoStatus).toBe("undone");
        expect(marked[1]?.undoStatus).toBe("applied");

        // 重复标记幂等
        const markedAgain = markToolEventsUndone(marked, "call-1", "run-1");
        expect(markedAgain[0]?.undoStatus).toBe("undone");

        // preserveUndoneToolStatus 防止迟到的 applied 覆盖已确认的 undone
        const preserved = preserveUndoneToolStatus(marked, [completedEvent({ id: "call-1", undoStatus: "applied" })]);
        expect(preserved?.[0]?.undoStatus).toBe("undone");
    });

    test("canvasUndoErrorMessage 按服务端 reason 准确映射 409 冲突与其他失败文案", () => {
        const apiError = (message: string, status: number, reason: string) =>
            Object.assign(new Error(message), { status, reason });

        expect(canvasUndoErrorMessage(apiError("snapshot conflict", 409, "canvas_snapshot_conflict"))).toEqual({
            level: "warning",
            text: "画布已有后续修改，无法撤销此步骤，避免覆盖你的手工编辑",
        });
        expect(canvasUndoErrorMessage(apiError("lease conflict", 409, "canvas_edit_lease_conflict"))).toEqual({
            level: "warning",
            text: "画布节点正在编辑中，请先结束编辑后再撤销",
        });
        expect(canvasUndoErrorMessage(apiError("已提交生成任务不可撤销", 409, "conflict"))).toEqual({
            level: "warning",
            text: "已提交生成任务不可撤销",
        });
        expect(canvasUndoErrorMessage(apiError("内部错误", 500, "internal_error"))).toEqual({
            level: "error",
            text: "内部错误",
        });
        expect(canvasUndoErrorMessage(new Error("网络异常"))).toEqual({
            level: "error",
            text: "网络异常",
        });
    });
});
