import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { message } from "antd";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

const undoApi = vi.hoisted(() => ({
    undoAgentCanvasStep: vi.fn(),
}));
const runtimeBridge = vi.hoisted(() => ({
    applyRemoteAgentCanvasChange: vi.fn(),
    hasRemoteUserDataSyncSession: vi.fn(() => true),
}));

vi.mock("@/features/canvas/services/api/agent-run", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/features/canvas/services/api/agent-run")>();
    return { ...actual, undoAgentCanvasStep: undoApi.undoAgentCanvasStep };
});
vi.mock("@/shared/runtime-bridge", () => runtimeBridge);

import { ToolCall } from "@/features/canvas/workspace/assistant-ui/elements/tool-call";
import { projectCanvasAgentToolReceipt } from "@/features/canvas/lib/canvas-agent-tool-detail";
import type { CanvasAgentToolEvent as Event, CanvasAssistantMessage } from "@/shared/types/canvas";
import { projectActivity } from "../core/canvas-activity";
import { CanvasToolCall } from "./canvas-tool-call";

beforeEach(() => {
    undoApi.undoAgentCanvasStep.mockReset();
    runtimeBridge.applyRemoteAgentCanvasChange.mockReset();
    runtimeBridge.applyRemoteAgentCanvasChange.mockResolvedValue("reloaded");
    runtimeBridge.hasRemoteUserDataSyncSession.mockReturnValue(true);
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

test("ToolCall 的开关由调用方控制，运行中不预告成功", () => {
    const props = { label: "读图", activeLabel: "正在读图", query: "1 张", request: "读取图片", result: "已读取图片", running: true, open: false, onOpenChange: vi.fn() };
    const { rerender } = render(<ToolCall {...props} />);
    const trigger = screen.getByRole("button", { name: /正在读图/ });
    fireEvent.click(trigger);
    expect(props.onOpenChange).toHaveBeenCalledWith(true);
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText(props.request)).toBeNull();
    expect(screen.queryByRole("img")).toBeNull();
    rerender(<ToolCall {...props} running={false} open />);
    expect(screen.getByText(props.result)).toBeTruthy();
    expect(screen.getByRole("img", { name: "成功" })).toBeTruthy();
    fireEvent.click(trigger);
    expect(props.onOpenChange).toHaveBeenLastCalledWith(false);
});

const states: [Partial<Event>, string, string?][] = [
    [{ status: "pending", pendingCode: "waiting_input" }, "等待输入"],
    [{ status: "pending", pendingCode: "waiting_approval" }, "等待审批"],
    [{ status: "pending", pendingCode: "needs_review" }, "待核对"],
    [{ status: "deferred", deferredCode: "approval_rejected" }, "已拒绝，未执行"],
    [{ status: "deferred", deferredCode: "approval_expired" }, "审批已过期，未执行"],
    [{ status: "deferred", deferredCode: "cancelled" }, "已取消，未执行"],
    [{ outcome: "draft_created" }, "已创建草稿，尚未提交"],
    [{ outcome: "submitted" }, "已提交"],
    [{ outcome: "submitted", delivery: { generation: { status: "queued" } } }, "已提交，排队中"],
    [{ outcome: "answered" }, "已提交选择或答案"],
    [{ outcome: "executed" }, "已执行", "成功"],
    [{ status: "failed", retryable: false }, "执行失败", "失败"],
];

test.each(states)("工具只根据真实回执标示 %s", (patch, label, icon) => {
    const event: Event = { id: "call", name: "generate_video", status: "completed", ...patch };
    render(<CanvasToolCall event={event} messageId="m" attempts={[event]} onFocusNode={vi.fn()} />);
    expect(screen.getAllByText(label).length).toBeGreaterThan(0);
    expect(screen.queryByRole("img")?.getAttribute("aria-label")).toBe(icon);
    fireEvent.click(screen.getByRole("button"));
    expect(screen.getAllByRole("button")).toHaveLength(1);
});

test("展开显示紧凑键值事实、移除工具名后缀胶囊与说明书废话，不重复渲染审批入口", () => {
    const event: Event = {
        id: "call-summary", name: "get_canvas_summary", status: "completed", outcome: "completed", revision: 3,
        arguments: { detailed: true },
        receipt: { facts: ["画布「夏日短片」：2 个节点、1 条连线、选中 1 个节点", "节点类型：图片 1、文本 1"] },
    };
    const onFocusNode = vi.fn();
    const { container } = render(<CanvasToolCall event={event} messageId="m" attempts={[event]} onFocusNode={onFocusNode} />);
    const trigger = screen.getByRole("button", { name: /画布摘要/ });
    // 顶栏不再工具名后堆叠冗余参数胶囊
    expect(trigger.textContent).not.toContain("详细");
    fireEvent.click(trigger);
    expect(screen.queryByText(/读取当前画布摘要、节点、连线、配置和任务状态。/)).toBeNull();
    expect(screen.getByText(/2 个节点、1 条连线、选中 1 个节点/)).toBeTruthy();
    expect(screen.getByText(/图片 1、文本 1/)).toBeTruthy();
    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(container.querySelector("button button")).toBeNull();
    expect(container.innerHTML).not.toContain("call-summary");
});

test("活动投影与 CanvasToolCall 按相邻尝试折叠、原位更新并隔离 Run，定位只传递内部 ID", () => {
    const onFocusNode = vi.fn();
    const first: Event = { id: "a", name: "generate_image", groupId: "g", status: "failed", issue: "节点 secret-id 不存在 token=secret-token", summary: "节点 secret-id 不存在", nodeId: "secret-id" };
    const attempt: Event = { id: "b", name: first.name, groupId: "g", status: "running", arguments: { count: 2, size: "16:9", token: "secret-token", prompt: "data:image/png;base64,AAAA", content: { raw: "secret-body" } } };
    const body = (runId: string, update: Partial<Event> = {}) => {
        const message: CanvasAssistantMessage = {
            role: "assistant", id: "m", text: "", runId,
            activityTimeline: [{ kind: "tool", id: "a", callId: "a" }, { kind: "tool", id: "b", callId: "b" }, { kind: "reasoning", id: "r", text: "重新检查" }, { kind: "tool", id: "c", callId: "c" }],
            toolEvents: [{ ...first, id: "c", name: "get_node" }, { ...attempt, ...update }, first],
        };
        const activities = projectActivity(message);
        return (
            <div>
                {activities.map((group) => group.kind === "tool" ? (
                    <CanvasToolCall key={`${message.runId ?? ""}:${group.key}`} event={group.primary} attempts={group.attempts} messageId={message.id} onFocusNode={onFocusNode} />
                ) : null)}
            </div>
        );
    };
    const { container, rerender } = render(body("run1"));
    const tools = container.querySelectorAll<HTMLElement>('[data-slot="tool-call"]');
    expect(tools).toHaveLength(2);
    expect(tools[1]?.textContent).toContain("读取节点");
    const tool = within(tools[0]!);
    fireEvent.click(tool.getByRole("button", { name: /正在创建图片节点/ }));
    expect(tool.getByText("尺寸")).toBeTruthy();
    expect(tool.getByText("16:9")).toBeTruthy();
    expect(tool.getByText(/已隐藏二进制数据/)).toBeTruthy();
    expect(tool.queryByText(/来源节点/)).toBeNull();
    rerender(body("run1", {
        status: "completed", outcome: "submitted", taskId: "secret-task", summary: "已提交 token=secret-token",
        delivery: { submission: { submitted: true, taskId: "secret-task" }, generation: { status: "running", taskId: "secret-task" } },
    }));
    expect(tool.getByRole("list", { name: "纠错尝试" }).children).toHaveLength(2);
    expect(tool.getByText("生成状态")).toBeTruthy();
    expect(tool.getByText("生成中")).toBeTruthy();
    expect(tool.getAllByText(/已提交，生成中/).length).toBeGreaterThan(0);
    expect(container.innerHTML).not.toMatch(/secret-|base64|\.png|token|data:image/);
    expect(container.querySelector("button button")).toBeNull();
    fireEvent.click(tool.getByRole("button", { name: "定位节点" }));
    expect(onFocusNode).toHaveBeenCalledWith("secret-id");
    rerender(body("run2"));
    expect(screen.queryByText("定位节点")).toBeNull();
});

test("行内「撤销此步」完整链路：提交中禁用、成功后标记已撤销并触发画布远端同步刷新", async () => {
    const hashBefore = "a".repeat(64);
    const hashAfter = "b".repeat(64);
    let resolveUndo!: (value: { accepted: boolean; canvasId: string; stepId: string; snapshotHash: string; revision: number }) => void;
    undoApi.undoAgentCanvasStep.mockImplementationOnce(() => new Promise((resolve) => { resolveUndo = resolve; }));
    const successSpy = vi.spyOn(message, "success").mockImplementation(() => undefined as never);
    const onMarkToolEventUndone = vi.fn();

    const step1: Event = {
        id: "call-1",
        name: "create_text_node",
        status: "completed",
        outcome: "executed",
        undo: { runId: "run-1", canvasId: "canvas-1", stepId: "call-1", expectedSnapshotHash: hashBefore },
        undoStatus: "applied",
    };
    const step2: Event = {
        id: "call-2",
        name: "update_node",
        status: "completed",
        outcome: "executed",
        undo: { runId: "run-1", canvasId: "canvas-1", stepId: "call-2", expectedSnapshotHash: hashAfter },
        undoStatus: "applied",
    };

    const { container } = render(
        <div>
            <CanvasToolCall event={step1} attempts={[step1]} messageId="m1" runToolEvents={[step1, step2]} onFocusNode={vi.fn()} onMarkToolEventUndone={onMarkToolEventUndone} />
            <CanvasToolCall event={step2} attempts={[step2]} messageId="m1" runToolEvents={[step1, step2]} onFocusNode={vi.fn()} onMarkToolEventUndone={onMarkToolEventUndone} />
        </div>,
    );

    // 同一 Run 内仅最新一条有效未撤销画布突变展示可点「撤销此步」，较早步骤展示柔和静态提示，绝无嵌套按钮
    expect(container.querySelector("button button")).toBeNull();
    expect(screen.getByText("已有后续步骤")).toBeTruthy();
    const undoButtons = screen.getAllByRole("button", { name: "撤销此步" });
    expect(undoButtons).toHaveLength(1);

    fireEvent.click(undoButtons[0]!);
    expect(screen.getByRole("button", { name: "撤销中..." }).hasAttribute("disabled")).toBe(true);
    expect(undoApi.undoAgentCanvasStep).toHaveBeenCalledWith("run-1", {
        stepId: "call-2",
        expectedSnapshotHash: hashAfter,
    });

    resolveUndo({ accepted: true, canvasId: "canvas-1", stepId: "call-2", snapshotHash: hashBefore, revision: 11 });
    await waitFor(() => expect(screen.getByText("已撤销")).toBeTruthy());
    expect(screen.queryByRole("button", { name: "撤销此步" })).toBeNull();
    expect(onMarkToolEventUndone).toHaveBeenCalledWith("m1", "call-2");
    expect(runtimeBridge.applyRemoteAgentCanvasChange).toHaveBeenCalledWith("canvas-1", {
        canvasId: "canvas-1",
        projectId: "canvas-1",
        revision: 11,
        source: "agent_undo",
    });
    expect(successSpy).toHaveBeenCalled();
});

test("行内撤销遇到 409 冲突展示清晰中文提示并保留当前画布与按钮状态", async () => {
    const hash = "c".repeat(64);
    const warningSpy = vi.spyOn(message, "warning").mockImplementation(() => undefined as never);
    const onMarkToolEventUndone = vi.fn();

    const event: Event = {
        id: "call-conflict",
        name: "update_node",
        status: "completed",
        outcome: "executed",
        undo: { runId: "run-1", canvasId: "canvas-1", stepId: "call-conflict", expectedSnapshotHash: hash },
        undoStatus: "applied",
    };

    render(<CanvasToolCall event={event} attempts={[event]} messageId="m1" runToolEvents={[event]} onFocusNode={vi.fn()} onMarkToolEventUndone={onMarkToolEventUndone} />);

    const conflictError = (msg: string, reason: string) => Object.assign(new Error(msg), { status: 409, reason });

    // 1. canvas_snapshot_conflict
    undoApi.undoAgentCanvasStep.mockRejectedValueOnce(conflictError("snapshot mismatch", "canvas_snapshot_conflict"));
    fireEvent.click(screen.getByRole("button", { name: "撤销此步" }));
    await waitFor(() => expect(warningSpy).toHaveBeenCalledWith("画布已有后续修改，无法撤销此步骤，避免覆盖你的手工编辑"));

    // 2. canvas_edit_lease_conflict
    undoApi.undoAgentCanvasStep.mockRejectedValueOnce(conflictError("lease busy", "canvas_edit_lease_conflict"));
    fireEvent.click(screen.getByRole("button", { name: "撤销此步" }));
    await waitFor(() => expect(warningSpy).toHaveBeenCalledWith("画布节点正在编辑中，请先结束编辑后再撤销"));

    // 3. conflict：透传服务端消息
    undoApi.undoAgentCanvasStep.mockRejectedValueOnce(conflictError("仅支持撤销最新一步", "conflict"));
    fireEvent.click(screen.getByRole("button", { name: "撤销此步" }));
    await waitFor(() => expect(warningSpy).toHaveBeenCalledWith("仅支持撤销最新一步"));

    // 冲突失败绝不标记已撤销，也不触发覆盖性远端刷新
    expect(onMarkToolEventUndone).not.toHaveBeenCalled();
    expect(runtimeBridge.applyRemoteAgentCanvasChange).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "撤销此步" })).toBeTruthy();
});

test("knowledge_search 走方案 A 极简单行折叠轻轨：收起态零副文预览，展开显条目，点单条就地展摘要", () => {
    const receipt = projectCanvasAgentToolReceipt("knowledge_search", {
        items: [
            {
                id: "entry-secret-1",
                title: "淘宝 / 天猫主图安全区规范",
                scope: "system",
                sourceName: "平台规范库",
                knowledgeDomain: "platform_spec",
                domainLabel: "平台规则",
                entryType: "rule",
                summary: "首图优先 1:1 或 3:4；顶部与左下角留出角标安全区，卖点短句 ≤ 12 字。",
                trustLevel: "verified",
            },
            {
                id: "entry-secret-2",
                title: "声学品牌 VI 手册",
                scope: "user",
                sourceName: "声学品牌 VI 手册",
                knowledgeDomain: "brand_vi",
                domainLabel: "我的知识库",
                entryType: "rule",
                summary: "无衬线主标，禁用霓虹发光，单图有效留白不低于 35%。",
                trustLevel: "user",
            },
        ],
    });
    const event: Event = {
        id: "call-kb-1",
        name: "knowledge_search",
        status: "completed",
        outcome: "completed",
        receipt,
    };

    const { container } = render(
        <CanvasToolCall event={event} attempts={[event]} messageId="m-kb" onFocusNode={vi.fn()} />,
    );

    // 默认收起态：仅一行「已参考 2 条规范」，严格不显示任何副文预览或命中标题/标签
    const toggleBtn = screen.getByRole("button", { name: /已参考 2 条规范/ });
    expect(toggleBtn.getAttribute("aria-expanded")).toBe("false");
    expect(toggleBtn.textContent?.trim()).toBe("已参考 2 条规范");
    expect(screen.queryByText("淘宝 / 天猫主图安全区规范")).toBeNull();
    expect(screen.queryByText("平台规则")).toBeNull();
    expect(screen.queryByText(/首图优先/)).toBeNull();
    expect(container.innerHTML).not.toContain("entry-secret-");

    // 展开态：显示条目列表（标题 + 右侧短分类标签），默认不展开摘要
    fireEvent.click(toggleBtn);
    expect(toggleBtn.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("淘宝 / 天猫主图安全区规范")).toBeTruthy();
    expect(screen.getByText("平台规则")).toBeTruthy();
    expect(screen.getByText("声学品牌 VI 手册")).toBeTruthy();
    expect(screen.getByText("我的知识库")).toBeTruthy();
    expect(screen.queryByText(/首图优先/)).toBeNull();

    // 点击单条：就地展开 summary 摘要
    fireEvent.click(screen.getByRole("button", { name: /淘宝 \/ 天猫主图安全区规范/ }));
    expect(screen.getByText(/首图优先 1:1 或 3:4/)).toBeTruthy();
    expect(screen.queryByText(/无衬线主标/)).toBeNull();

    // 再次点击单条：收起摘要
    fireEvent.click(screen.getByRole("button", { name: /淘宝 \/ 天猫主图安全区规范/ }));
    expect(screen.queryByText(/首图优先 1:1 或 3:4/)).toBeNull();
});
