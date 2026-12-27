import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ToolCall } from "@/features/canvas/workspace/assistant-ui/elements/tool-call";
import type { CanvasAgentToolEvent as Event, CanvasAssistantMessage } from "@/shared/types/canvas";
import { projectActivity } from "./canvas-activity";
import { CanvasToolCall } from "./canvas-tool-call";

afterEach(cleanup);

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

test("展开显示操作说明与真实回执事实，不重复渲染审批入口", () => {
    const event: Event = {
        id: "call-summary", name: "get_canvas_summary", status: "completed", outcome: "completed", revision: 3,
        receipt: { facts: ["画布「夏日短片」：2 个节点、1 条连线、选中 1 个节点", "节点类型：图片 1、文本 1"] },
    };
    const onFocusNode = vi.fn();
    const { container } = render(<CanvasToolCall event={event} messageId="m" attempts={[event]} onFocusNode={onFocusNode} />);
    fireEvent.click(screen.getByRole("button", { name: /画布摘要/ }));
    expect(screen.getByText(/读取当前画布摘要、节点、连线、配置和任务状态。/)).toBeTruthy();
    expect(screen.getByText(/画布「夏日短片」：2 个节点、1 条连线、选中 1 个节点/)).toBeTruthy();
    expect(screen.getByText(/节点类型：图片 1、文本 1/)).toBeTruthy();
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
    fireEvent.click(tool.getByRole("button", { name: /16:9/ }));
    expect(tool.getByText(/创建图片节点并按设置生成图片。/)).toBeTruthy();
    expect(tool.getByText(/尺寸：16:9/)).toBeTruthy();
    expect(tool.getByText(/提示词：.*已隐藏二进制数据/)).toBeTruthy();
    expect(tool.queryByText(/来源节点/)).toBeNull();
    rerender(body("run1", {
        status: "completed", outcome: "submitted", taskId: "secret-task", summary: "已提交 token=secret-token",
        delivery: { submission: { submitted: true, taskId: "secret-task" }, generation: { status: "running", taskId: "secret-task" } },
    }));
    expect(tool.getByRole("list", { name: "纠错尝试" }).children).toHaveLength(2);
    expect(tool.getByText(/生成状态：生成中/)).toBeTruthy();
    expect(tool.getAllByText(/已提交，生成中/).length).toBeGreaterThan(0);
    expect(container.innerHTML).not.toMatch(/secret-|base64|\.png|token|data:image/);
    expect(container.querySelector("button button")).toBeNull();
    fireEvent.click(tool.getByRole("button", { name: "定位节点" }));
    expect(onFocusNode).toHaveBeenCalledWith("secret-id");
    rerender(body("run2"));
    expect(screen.queryByText("定位节点")).toBeNull();
});
