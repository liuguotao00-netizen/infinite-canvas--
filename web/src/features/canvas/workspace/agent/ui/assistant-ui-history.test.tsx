import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import type { CanvasAssistantSession } from "@/shared/types/canvas";
import { createApiCanvasAgentSession, createCodexCanvasAgentSession } from "../core/canvas-agent-session";
import { CanvasSessionDeleteModal, CanvasSessionHistory } from "./assistant-ui-history";

function apiSession(id: string, title: string, running = false): CanvasAssistantSession {
    return {
        ...createApiCanvasAgentSession(id),
        title,
        messages: [{ id: `m-${id}`, role: "user", text: title, status: running ? "thinking" : "success" }],
    };
}

function HistoryHarness({ sessions, onRequestBatchDelete, onDeleteSession, onRenameSession = vi.fn() }: {
    sessions: CanvasAssistantSession[];
    onRequestBatchDelete?: (ids: string[]) => void;
    onDeleteSession?: (id: string) => void;
    onRenameSession?: (id: string, title: string) => Promise<void> | void;
}) {
    const [checkedIds, setCheckedIds] = useState<string[]>([]);
    return (
        <CanvasSessionHistory
            sessions={sessions}
            activeSessionId={sessions[0]?.id ?? null}
            isRunning={false}
            checkedIds={checkedIds}
            onCheckedIdsChange={setCheckedIds}
            onSwitchSession={vi.fn()}
            onRenameSession={onRenameSession}
            onDeleteSession={onDeleteSession ?? vi.fn()}
            onRequestBatchDelete={onRequestBatchDelete ?? vi.fn()}
        />
    );
}

describe("CanvasSessionHistory", () => {
    test("行内重命名支持空白校验、取消、确认与保存失败提示", async () => {
        const sessions = [apiSession("s1", "旧标题"), apiSession("s2", "去对话")];
        const onRename = vi.fn().mockResolvedValue(undefined);
        render(<HistoryHarness sessions={sessions} onRenameSession={onRename} />);

        fireEvent.click(screen.getByLabelText("重命名会话 旧标题"));
        const input = screen.getByLabelText("会话标题") as HTMLInputElement;
        expect(input.value).toBe("旧标题");

        fireEvent.change(input, { target: { value: "   " } });
        fireEvent.click(screen.getByLabelText("确认重命名"));
        expect(screen.getByRole("alert").textContent).toContain("会话标题不能为空");
        expect(onRename).not.toHaveBeenCalled();

        fireEvent.click(screen.getByLabelText("取消重命名"));
        expect(screen.queryByLabelText("会话标题")).toBeNull();
        expect(screen.getByText("旧标题")).toBeTruthy();

        fireEvent.click(screen.getByLabelText("重命名会话 旧标题"));
        fireEvent.change(screen.getByLabelText("会话标题"), { target: { value: "  新标题  " } });
        fireEvent.click(screen.getByLabelText("确认重命名"));
        await waitFor(() => expect(onRename).toHaveBeenCalledWith("s1", "新标题"));
        expect(screen.queryByLabelText("会话标题")).toBeNull();

        const failing = vi.fn().mockRejectedValue(new Error("会话标题保存失败：本地存储失败"));
        render(<HistoryHarness sessions={[apiSession("s3", "保存失败会话")]} onRenameSession={failing} />);
        fireEvent.click(screen.getByLabelText("重命名会话 保存失败会话"));
        fireEvent.change(screen.getByLabelText("会话标题"), { target: { value: "新标题" } });
        fireEvent.click(screen.getByLabelText("确认重命名"));
        await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("会话标题保存失败：本地存储失败"));
        expect((screen.getByLabelText("会话标题") as HTMLInputElement).value).toBe("新标题");
    });

    test("Codex 会话重命名保存失败也保留输入并提示错误", async () => {
        const codex: CanvasAssistantSession = { ...createCodexCanvasAgentSession("codex-1"), title: "Codex 旧标题", codexThreadId: "thread-1", codexServiceId: "svc-1" };
        const failing = vi.fn().mockRejectedValue(new Error("会话标题保存失败：本地存储失败"));
        render(<HistoryHarness sessions={[codex]} onRenameSession={failing} />);
        fireEvent.click(screen.getByLabelText("重命名会话 Codex 旧标题"));
        fireEvent.change(screen.getByLabelText("会话标题"), { target: { value: "Codex 新标题" } });
        fireEvent.click(screen.getByLabelText("确认重命名"));
        await waitFor(() => expect(failing).toHaveBeenCalledWith("codex-1", "Codex 新标题"));
        await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("会话标题保存失败：本地存储失败"));
        expect((screen.getByLabelText("会话标题") as HTMLInputElement).value).toBe("Codex 新标题");
    });

    test("默认纯净列表支持搜索，进入批量管理后只勾选当前可见会话并传给批量删除", () => {
        const sessions = [apiSession("s1", "运行中会话", true), apiSession("s2", "普通会话"), apiSession("s3", "待删会话")];
        const onRequestBatchDelete = vi.fn();
        render(<HistoryHarness sessions={sessions} onRequestBatchDelete={onRequestBatchDelete} />);

        // 默认不展示复选框，支持搜索过滤
        expect(screen.queryByLabelText("选择会话 运行中会话")).toBeNull();
        fireEvent.change(screen.getByLabelText("搜索历史对话"), { target: { value: "普通" } });
        expect(screen.getByText("普通会话")).toBeTruthy();
        expect(screen.queryByText("待删会话")).toBeNull();
        fireEvent.change(screen.getByLabelText("搜索历史对话"), { target: { value: "" } });

        // 点击「批量管理」切出复选框与批量操作条
        fireEvent.click(screen.getByRole("button", { name: "批量管理" }));
        fireEvent.click(screen.getByLabelText("选择会话 运行中会话"));
        fireEvent.click(screen.getByLabelText("选择会话 待删会话"));
        expect(screen.getByText(/已选 2 个/).textContent).toContain("1 个运行中");
        expect(screen.getByText("运行中")).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: "删除所选" }));
        expect(onRequestBatchDelete).toHaveBeenCalledWith(["s1", "s3"]);

        fireEvent.click(screen.getByLabelText("全选当前可见会话"));
        expect(screen.getByText(/已选 3 个/)).toBeTruthy();
        fireEvent.click(screen.getByLabelText("全选当前可见会话"));
        expect(screen.getByText(/已选 0 个/)).toBeTruthy();
        expect(screen.getByRole("button", { name: "删除所选" })).toBeDisabled();
    });

    test("单条删除仅请求确认而不直接删除，勾选状态保留在界面", () => {
        const onDelete = vi.fn();
        const onRename = vi.fn();
        render(<HistoryHarness sessions={[apiSession("s1", "待确认")]} onDeleteSession={onDelete} onRenameSession={onRename} />);
        fireEvent.click(screen.getByLabelText("删除会话 待确认"));
        expect(onDelete).toHaveBeenCalledWith("s1");
        expect(onRename).not.toHaveBeenCalled();
    });
});

describe("CanvasSessionDeleteModal", () => {
    test("确认前区分取消执行与删除历史，并展示范围、运行状态和失败重试阶段", async () => {
        const running = apiSession("s1", "运行中会话", true);
        const codex: CanvasAssistantSession = { ...createCodexCanvasAgentSession("s2"), title: "Codex 会话", codexThreadId: "thread-1" };
        const onConfirm = vi.fn();
        const onCancel = vi.fn();
        const failures = [{
            sessionId: "s2", provider: "codex" as const, title: "Codex 会话", stage: "codex_archive" as const,
            targetId: "thread-1", message: "本地 Codex 未连接",
        }];
        render(
            <CanvasSessionDeleteModal
                open
                sessions={[running, codex]}
                activeSessionId="s1"
                isRunning={false}
                failures={failures}
                deleting={false}
                onCancel={onCancel}
                onConfirm={onConfirm}
            />,
        );
        await screen.findByText("删除范围（2 个已勾选会话）");
        expect(screen.getByText("取消执行")).toBeTruthy();
        expect(screen.getByText(/其中 1 个会话正在运行/).textContent).toContain("已提交的生成任务与账单不会因此删除或自动退款");
        expect(screen.getByText("删除历史")).toBeTruthy();
        expect(screen.getByText(/独立长期记忆、已交付任务与真实账单不受影响/)).toBeTruthy();
        expect(screen.getByRole("alert").textContent).toContain("Codex 线程归档失败：本地 Codex 未连接");

        fireEvent.click(screen.getByRole("button", { name: "重试失败项（2）" }));
        expect(onConfirm).toHaveBeenCalledTimes(1);

        fireEvent.click(screen.getByRole("button", { name: /取\s*消/ }));
        expect(onCancel).toHaveBeenCalledTimes(1);
    });

    test("删除中禁用按钮避免重复点击", async () => {
        const onConfirm = vi.fn();
        render(
            <CanvasSessionDeleteModal
                open
                sessions={[apiSession("s1", "会话")]}
                activeSessionId="s1"
                isRunning={false}
                failures={[]}
                deleting
                onCancel={vi.fn()}
                onConfirm={onConfirm}
            />,
        );
        await screen.findByText("删除范围（1 个已勾选会话）");
        expect(screen.getByRole("button", { name: /取\s*消/ })).toBeDisabled();
        const confirm = screen.getByRole("button", { name: /确认删除/ });
        fireEvent.click(confirm);
        expect(onConfirm).not.toHaveBeenCalled();
    });
});
