import assert from "node:assert/strict";
import { test } from "vitest";
import { buildCanvasAgentSuggestions, toAssistantThreadMessages, type CanvasApprovalPartBinding } from "./assistant-ui-adapter";
import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import { CanvasNodeType } from "@/shared/types/canvas";

const user: CanvasAssistantMessage = {
    id: "u1",
    role: "user",
    text: "生成一张海报",
    references: [{ id: "n1", type: CanvasNodeType.Image, title: "主图" }],
};

const assistant: CanvasAssistantMessage = {
    id: "a1",
    role: "assistant",
    text: "开始处理",
    runId: "run-1",
    activityTimeline: [{ kind: "reasoning", id: "r", text: "先检查画布" }, ...["t1", "t2", "t3"].map((callId) => ({ kind: "tool" as const, id: callId, callId }))],
    status: "running",
    toolEvents: [
        { id: "t1", groupId: "g1", name: "get_canvas_summary", status: "failed", code: "tool_error", attempt: 1, maxAttempts: 3, errorClass: "unknown", requiredAction: "retry", retryable: true },
        { id: "t2", groupId: "g1", name: "get_canvas_summary", status: "completed", outcome: "completed", attempt: 2, maxAttempts: 3 },
        { id: "t3", groupId: "g2", name: "generate_image", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w-1", summary: "等待付费确认" },
    ],
    memoryUpdates: [{ revisionId: "r1", status: "applied" }],
    protocolIssues: [{ code: "unknown_event", message: "未知事件" }],
};

const approval: CanvasApprovalPartBinding = {
    runId: "run-1",
    callId: "t3",
    approvalId: "ap-1",
    prompt: "本次最多 2 积分",
};

test("消息只映射 text/reasoning/tool-call/data 过程，不再挂载审批工作 data part 或占位消息", () => {
    const converted = toAssistantThreadMessages([user, assistant]);
    assert.equal(converted.length, 2);
    assert.equal(converted[0]?.role, "user");
    const content = converted[1]?.content;
    assert.ok(Array.isArray(content));
    const types = content.map((part) => part.type);
    assert.ok(types.includes("reasoning"));
    assert.ok(types.includes("text"));
    assert.ok(types.includes("data-canvas-memory-updates"));
    assert.ok(types.includes("data-canvas-protocol-issues"));
    assert.equal(types.includes("data-canvas-work"), false);
    const dataPartIds = content
        .filter((part) => part.type.startsWith("data-"))
        .map((part) => (part as { id?: string }).id);
    assert.ok(dataPartIds.every(Boolean));
    assert.equal(new Set(dataPartIds).size, dataPartIds.length);

    const noAssistant = toAssistantThreadMessages([user]);
    assert.equal(noAssistant.length, 1);
    assert.equal(noAssistant.some((message) => message.id === "canvas-runtime-parts"), false);
});

test("等待阶段的助手消息不再重复生成“等待你处理”运行状态 data part", () => {
    const waiting: CanvasAssistantMessage = { id: "a-wait", role: "assistant", text: "", status: "waiting", activity: "等待表单回答，提交后自动继续", runId: "run-wait" };
    const converted = toAssistantThreadMessages([waiting]);
    const content = converted[0]?.content;
    assert.ok(Array.isArray(content));
    assert.equal(content.some((part) => part.type === "data-canvas-run-status"), false);
});

test("唯一匹配的待批工具设置 approval 元数据，其他历史工具保持只读", () => {
    const converted = toAssistantThreadMessages([user, assistant], { approval });
    const content = converted[1]?.content;
    assert.ok(Array.isArray(content));
    const toolParts = content.filter((part) => part.type === "tool-call");
    const target = toolParts.find((part) => part.toolCallId === "t3");
    assert.ok(target && target.type === "tool-call");
    assert.deepEqual(target.approval, { id: "ap-1", display: "decision", prompt: "本次最多 2 积分" });
    const others = toolParts.filter((part) => part.toolCallId !== "t3");
    assert.equal(others.length, 1);
    assert.equal(others[0]?.approval, undefined);
});

test("纠错组中的待批工具保留独立可寻址 Part，不采用组内最后一项", () => {
    const folded: CanvasAssistantMessage = {
        id: "a-folded",
        role: "assistant",
        text: "",
        runId: "run-fold",
        status: "waiting",
        activityTimeline: ["call-approval", "call-last"].map((callId) => ({ kind: "tool", id: callId, callId })),
        toolEvents: [
            { id: "call-approval", groupId: "g1", name: "generate_image", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-fold", waitingCallId: "w-fold" },
            { id: "call-last", groupId: "g1", name: "get_canvas_summary", status: "completed", outcome: "completed", attempt: 2 },
        ],
    };
    const converted = toAssistantThreadMessages([folded], { approval: { runId: "run-fold", callId: "call-approval", approvalId: "ap-fold", prompt: "待确认" } });
    const content = converted[0]?.content;
    assert.ok(Array.isArray(content));
    const toolParts = content.filter((part) => part.type === "tool-call");
    const target = toolParts.find((part) => part.toolCallId === "call-approval");
    assert.ok(target && target.type === "tool-call");
    assert.equal(target.approval?.id, "ap-fold");
    assert.equal(target.artifact && (target.artifact as { event?: { id?: string } }).event?.id, "call-approval");
    const other = toolParts.find((part) => part.toolCallId !== "call-approval");
    assert.ok(other);
    assert.notEqual(other.toolCallId, "call-approval");
    assert.equal(other.approval, undefined);
});

test("本地助手缺少工具时按 Run/调用身份合并恢复工具，不产生重复宿主", () => {
    const local: CanvasAssistantMessage = { id: "a-local", role: "assistant", text: "原正文", runId: "run-1", status: "waiting", toolEvents: [] };
    const recoveredTool = { id: "t3", name: "generate_image", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w-1" };
    const converted = toAssistantThreadMessages([user, local], { approval: { ...approval, recoveredTool } });
    assert.equal(converted.length, 2);
    const content = converted[1]?.content;
    assert.ok(Array.isArray(content));
    const target = content.find((part) => part.type === "tool-call" && part.toolCallId === "t3");
    assert.ok(target && target.type === "tool-call");
    assert.equal(target.approval?.id, "ap-1");
    assert.ok(content.some((part) => part.type === "text" && part.text === "原正文"));
});

test("只有服务端审批且无本地宿主时生成稳定只读恢复工具摘要，不合成用户消息或决定", () => {
    const recoveredTool = { id: "t3", name: "generate_image", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w-1", summary: "等待付费确认" };
    const converted = toAssistantThreadMessages([user], { approval: { ...approval, recoveredTool } });
    assert.equal(converted.length, 2);
    const synthetic = converted[1]!;
    assert.equal(synthetic.role, "assistant");
    assert.equal(synthetic.id, "canvas-recovery-run-1");
    const content = synthetic.content;
    assert.ok(Array.isArray(content));
    assert.equal(content.some((part) => part.type === "text"), false);
    const target = content.find((part) => part.type === "tool-call" && part.toolCallId === "t3");
    assert.ok(target && target.type === "tool-call");
    assert.equal(target.approval?.id, "ap-1");
});

test("多个宿主或来源冲突时不绑定审批元数据，也不合成新的工具摘要", () => {
    const hostA: CanvasAssistantMessage = { id: "a-a", role: "assistant", text: "", runId: "run-1", toolEvents: [{ id: "t3", name: "generate_image", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w-1" }] };
    const hostB: CanvasAssistantMessage = { id: "a-b", role: "assistant", text: "", runId: "run-1", toolEvents: [{ id: "t3", name: "generate_image", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-1", waitingCallId: "w-1" }] };
    const converted = toAssistantThreadMessages([hostA, hostB], { approval: { ...approval, recoveredTool: hostA.toolEvents![0] } });
    assert.equal(converted.length, 2);
    for (const message of converted) {
        const content = message.content;
        assert.ok(Array.isArray(content));
        for (const part of content) {
            if (part.type === "tool-call") assert.equal(part.approval, undefined);
        }
    }
});

test("创作引导只在空会话随选区变化，展示文字就是发送全文", () => {
    const base = buildCanvasAgentSuggestions([], false, false);
    assert.equal(base.length, 3);
    const selected = buildCanvasAgentSuggestions([], true, false);
    assert.equal(selected.length, base.length + 1);
    assert.match(selected[0]?.title || "", /选中素材/);
    assert.ok(selected.every(({ title, prompt }) => title === prompt));
});

test("多轮只看末条成功回复，异常项、等待、新消息、无推荐均不回退", () => {
    const first: CanvasAssistantMessage = { id: "1", role: "assistant", text: "上轮", status: "success", suggestions: ["分析角色关系"] };
    const last: CanvasAssistantMessage = { ...first, id: "2", suggestions: ["太短", "文字\u200b隐藏", "𠮷".repeat(49), " 𠮷𠮷𠮷𠮷 ", "𠮷𠮷𠮷𠮷", "甲".repeat(48), "讨论分镜", "第四条建议"] };
    for (const selected of [false, true]) {
        const show = (message: CanvasAssistantMessage, blocked = false) => buildCanvasAgentSuggestions([first, message], selected, blocked);
        assert.deepEqual(show(last).map(({ prompt }) => prompt), ["𠮷𠮷𠮷𠮷", "甲".repeat(48), "讨论分镜"]);
        assert.deepEqual(show(last, true), []);
        assert.deepEqual(show({ ...last, role: "user" }), []);
        assert.deepEqual(show({ ...last, suggestions: undefined }), []);
        for (const status of ["thinking", "running", "waiting", "error"] as const) assert.deepEqual(show({ ...last, status }), []);
    }
});

test("活动时间线按真实时序交错输出思考与工具，正文仍在过程之后", () => {
    const timed: CanvasAssistantMessage = {
        id: "a-timed", role: "assistant", text: "最终回答", status: "success", runId: "run-timed",
        activityTimeline: [
            { kind: "reasoning", id: "r1", text: "先读取" },
            { kind: "tool", id: "t1", callId: "c1" },
            { kind: "reasoning", id: "r2", text: "再判断" },
            { kind: "tool", id: "t2", callId: "c2" },
        ],
        toolEvents: [
            { id: "c1", name: "get_canvas_summary", status: "completed", outcome: "completed" },
            { id: "c2", name: "get_node", status: "completed", outcome: "completed" },
        ],
    };
    const converted = toAssistantThreadMessages([timed]);
    const content = converted[0]?.content;
    assert.ok(Array.isArray(content));
    assert.deepEqual(content.filter((part) => part.type !== "data-canvas-run-status").map((part) => part.type), ["reasoning", "tool-call", "reasoning", "tool-call", "text"]);
    assert.deepEqual(content.filter((part) => part.type === "reasoning").map((part) => part.type === "reasoning" ? part.text : ""), ["先读取", "再判断"]);
    assert.deepEqual(content.filter((part) => part.type === "tool-call").map((part) => part.type === "tool-call" ? part.toolCallId : ""), ["c1", "c2"]);
});

test("同一调用 ID 出现在其他 Run 时拒绝把当前审批绑定到错误宿主", () => {
    const otherRun: CanvasAssistantMessage = {
        id: "a-other-run", role: "assistant", text: "", runId: "run-other", status: "waiting",
        activityTimeline: [{ kind: "tool", id: "t3", callId: "t3" }],
        toolEvents: [{ id: "t3", name: "generate_image", status: "pending", pendingCode: "waiting_approval", approvalId: "ap-old", waitingCallId: "w-old" }],
    };
    const combined = toAssistantThreadMessages([otherRun, assistant], { approval });
    const recovered = toAssistantThreadMessages([otherRun], { approval: { ...approval, recoveredTool: assistant.toolEvents![2] } });
    for (const list of [combined, recovered]) {
        const bound = list.filter((message) => Array.isArray(message.content) && message.content.some((part) => part.type === "tool-call" && part.approval?.id === "ap-1"));
        assert.equal(bound.length, 1);
        assert.notEqual(bound[0]?.id, otherRun.id);
    }
    const converted = toAssistantThreadMessages([otherRun], { approval: { runId: "run-1", callId: "t3", approvalId: "ap-1", prompt: "待确认" } });
    const content = converted[0]?.content;
    assert.ok(Array.isArray(content));
    const part = content.find((item) => item.type === "tool-call" && item.toolCallId === "t3");
    assert.ok(part && part.type === "tool-call");
    assert.equal(part.approval, undefined);
    assert.equal(converted.length, 1);
});

test("waiting_media 与 waiting_media_batch 映射为 running 而非 requires-action，仅审批/表单映射 requires-action", () => {
    const waitingMedia: CanvasAssistantMessage = {
        id: "a-media",
        role: "assistant",
        text: "",
        status: "waiting",
        waitingCall: {
            waitingCallId: "w-media",
            runtime: "api",
            kind: "media",
            callId: "c-media",
            formId: "t-1",
            formVersion: 1,
            status: "waiting",
        },
    };
    const waitingBatch: CanvasAssistantMessage = {
        id: "a-batch",
        role: "assistant",
        text: "",
        status: "waiting",
        waitingCall: {
            waitingCallId: "w-batch",
            runtime: "api",
            kind: "media_batch",
            callId: "c-batch",
            formId: "b-1",
            formVersion: 1,
            status: "waiting",
        },
    };
    const waitingApproval: CanvasAssistantMessage = {
        id: "a-ap",
        role: "assistant",
        text: "",
        status: "waiting",
        waitingCall: {
            waitingCallId: "w-ap",
            runtime: "api",
            kind: "approval",
            callId: "c-ap",
            formId: "ap-1",
            formVersion: 1,
            status: "waiting",
        },
    };
    const converted = toAssistantThreadMessages([waitingMedia, waitingBatch, waitingApproval]);
    assert.deepEqual(converted[0]?.status, { type: "running" });
    assert.deepEqual(converted[1]?.status, { type: "running" });
    assert.deepEqual(converted[2]?.status, { type: "requires-action", reason: "tool-calls" });
});

test("失败态消息若无 text 则用显式持久化 error 字段兜底展示错误文本", () => {
    const failed: CanvasAssistantMessage = {
        id: "a-err",
        role: "assistant",
        text: "",
        committedText: "",
        status: "error",
        error: "上游模型限流，请稍后重试",
    };
    const converted = toAssistantThreadMessages([failed]);
    assert.deepEqual(converted[0]?.status, { type: "incomplete", reason: "error" });
    const content = converted[0]?.content;
    assert.ok(Array.isArray(content));
    assert.ok(content.some((part) => part.type === "text" && part.text === "上游模型限流，请稍后重试"));
});

test("流式仅更新末条消息时，前序历史消息 100% 复用原 ThreadMessageLike 引用", () => {
    const user1: CanvasAssistantMessage = { id: "u1", role: "user", text: "第一轮提问", status: "success" };
    const assistant1: CanvasAssistantMessage = { id: "a1", role: "assistant", text: "第一轮回复", status: "success" };
    const streamingV1: CanvasAssistantMessage = { id: "a2", role: "assistant", text: "正在输出", status: "running" };
    const streamingV2: CanvasAssistantMessage = { id: "a2", role: "assistant", text: "正在输出更多内容", status: "running" };

    const first = toAssistantThreadMessages([user1, assistant1, streamingV1]);
    const second = toAssistantThreadMessages([user1, assistant1, streamingV2]);

    assert.equal(second[0], first[0]);
    assert.equal(second[1], first[1]);
    assert.notEqual(second[2], first[2]);
});
