import { expect, test } from "vitest";
import { normalizeCanvasAgentAction } from "./canvas-agent-tools";
import {
    buildCanvasWorkContext,
    buildCodexResumeText,
    resumableCodexWaiting,
    workWaitingStatusLabel,
    type CanvasAgentWork,
} from "./canvas-agent-work";

test("Codex 计划、结构化问题保留版本和字段而不传递模型自报完成状态", () => {
    const fields = [{ id: "source", kind: "asset", label: "素材" }, { id: "size", kind: "parameter", label: "尺寸", min: 1, max: 5 }];
    const steps = [{ id: "draft", stage: "canvas", tool: "create_text_node", title: "新建正文" }];
    expect(normalizeCanvasAgentAction("present_choices", { fields, workVersion: 2, approved: true }, "q").arguments).toEqual({ fields, workVersion: 2 });
    expect(normalizeCanvasAgentAction("set_agent_state", { steps, phase: "complete", workVersion: 1, completed: true }, "s").arguments).toEqual({ steps, phase: "complete", workVersion: 1 });
    expect(normalizeCanvasAgentAction("set_agent_state", { phase: "script", brief: "短片", workVersion: 4, steps: undefined }, "s2").arguments).toEqual({ phase: "script", brief: "短片", workVersion: 4 });
    expect(() => normalizeCanvasAgentAction("present_choices", { fields }, "q")).toThrow(/workVersion/);
    expect(() => normalizeCanvasAgentAction("present_choices", { questions: [{ question: "选哪个", options: ["A", "B"] }] }, "q")).toThrow(/fields/);
});

test("等待调用恢复载荷携带真实答案与拒绝结果且不包含原用户提示", () => {
    const answered = buildCodexResumeText({
        waitingCallId: "w1", callId: "call-1", tool: "present_choices", formId: "f1", formVersion: 2,
        answers: { color: "蓝色" }, rejected: false,
    });
    expect(answered).toContain("call-1");
    expect(answered).toContain("蓝色");
    expect(answered).toContain("不构成付费授权");
    const rejected = buildCodexResumeText({
        waitingCallId: "w2", callId: "call-2", tool: "present_choices", formId: "f2", formVersion: 1,
        rejected: true, reason: "不需要",
    });
    expect(rejected).toContain('"rejected":true');
    expect(rejected).toContain("不需要");
    const approval = buildCodexResumeText({
        waitingCallId: "w3", callId: "call-3", tool: "generate_image", kind: "approval", formId: "a3", formVersion: 1,
        rejected: false, approval: {
            approvalId: "a3", intentId: "i3", tool: "generate_image", stage: "media", decision: "approved",
            executed: true, outcome: "completed", result: { taskId: "task-9", nodeId: "node-9" },
        },
    });
    expect(approval).toContain("原审批调用");
    expect(approval).toContain("task-9");
    expect(approval).toContain("不构成付费授权");
    expect(workWaitingStatusLabel({ id: "w", runtime: "api", kind: "approval", runId: "r", callId: "c", tool: "generate_image", formId: "a", formVersion: 1, status: "waiting", canResume: false })).toContain("等待审批确认");
    expect(resumableCodexWaiting({ version: 1, waiting: { id: "w", runtime: "external", runId: "r", callId: "c", tool: "present_choices", formId: "f", formVersion: 1, status: "ready", canResume: true } })?.id).toBe("w");
    expect(resumableCodexWaiting({ version: 1, waiting: { id: "w", runtime: "api", runId: "r", callId: "c", tool: "present_choices", formId: "f", formVersion: 1, status: "ready", canResume: true } })).toBeUndefined();
    expect(workWaitingStatusLabel({ id: "w", runtime: "external", runId: "r", callId: "c", tool: "present_choices", formId: "f", formVersion: 1, status: "ready", canResume: true })).toContain("可继续");
    expect(workWaitingStatusLabel({ id: "w", runtime: "external", runId: "r", callId: "c", tool: "present_choices", formId: "f", formVersion: 1, status: "resuming", canResume: false })).toContain("正在恢复");
});

test("检查点作为有界数据注入 Codex 且保留未答表单与待办", () => {
    const work: CanvasAgentWork = {
        version: 3,
        checkpoint: {
            version: 2, hash: "abc", canvasRevision: 7,
            unansweredForms: [{ id: "form-1", version: 2, state: "waiting_input", fields: ["mood:single"], expires: "2026-12-23T00:00:00Z" }],
            pendingTodos: [{ id: "step-1", title: "生成", state: "ready", tool: "generate_image", stage: "media" }],
            decisions: [], taskIds: [{ taskId: "task-open", state: "claimed", decision: "approved", current: true }],
        },
    };
    const context = buildCanvasWorkContext(work);
    expect(context).toContain("form-1");
    expect(context).toContain("step-1");
    expect(context).toContain("task-open");
    expect(context).toContain("不构成付费授权");
    const bounded = buildCanvasWorkContext(work, 60);
    expect(bounded.length).toBeLessThanOrEqual(60);
    expect(bounded.endsWith("…")).toBe(true);
});
