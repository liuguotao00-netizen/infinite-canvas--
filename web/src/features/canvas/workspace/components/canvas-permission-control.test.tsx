// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

const apiMocks = vi.hoisted(() => ({
    getAgentPermission: vi.fn(),
    updateAgentPermission: vi.fn(),
}));

vi.mock("@/features/canvas/services/api/agent-control", () => ({
    getAgentPermission: apiMocks.getAgentPermission,
    updateAgentPermission: apiMocks.updateAgentPermission,
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: Object.assign(
        (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "u1" } }),
        { getState: () => ({ user: { id: "u1" } }) },
    ),
}));

vi.mock("@/shared/stores/use-theme-store", () => ({
    useThemeStore: (selector: (state: { theme: "light" }) => unknown) => selector({ theme: "light" }),
}));

import { CanvasPermissionControl } from "./canvas-permission-control";

describe("CanvasPermissionControl (统一预算语义)", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        apiMocks.getAgentPermission.mockResolvedValue({
            mode: "request_approval",
            version: 3,
            maxCreditsMicrocredits: 1_250_000,
            maxGenerationTasks: 2,
            maxVideoSeconds: 10,
        });
    });

    test("打开预算弹窗保留微积分小数且清除历史切换错误，保存时按精确微积分与 min=1 约束提交", async () => {
        apiMocks.updateAgentPermission
            .mockRejectedValueOnce(new Error("版本冲突"))
            .mockResolvedValueOnce({
                mode: "request_approval",
                version: 4,
                maxCreditsMicrocredits: 1_250_000,
                maxGenerationTasks: 2,
                maxVideoSeconds: 10,
            });
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <CanvasPermissionControl projectId="p1" conversationId="c1" />
            </QueryClientProvider>,
        );

        const trigger = await screen.findByRole("button", { name: /执行权限：审批/ });
        await waitFor(() => expect(trigger).not.toBeDisabled());

        // 1. 触发一次失败的模式切换，产生旧 mutation error
        fireEvent.click(trigger);
        fireEvent.click(await screen.findByText("只读"));
        await waitFor(() => expect(apiMocks.updateAgentPermission).toHaveBeenCalledTimes(1));

        // 2. 打开预算弹窗：必须已 reset 旧错误（不显示历史错误 alert），保留微积分小数 1.25 且 min=1
        fireEvent.click(trigger);
        fireEvent.click(await screen.findByText("设置会话预算"));
        expect(await screen.findByText("设置会话预算", { selector: ".ant-modal-title" })).toBeTruthy();
        expect(screen.queryByRole("alert")).toBeNull();
        expect(screen.getByText(/本轮积分上限必填且大于 0/)).toBeTruthy();
        expect(screen.getByText(/生成任务数与视频秒数设为 0 表示不限制/)).toBeTruthy();

        const inputs = screen.getAllByRole("spinbutton") as HTMLInputElement[];
        expect(inputs[0]?.value).toBe("1.25");
        expect(inputs[0]?.getAttribute("aria-valuemin")).toBe("1");
        expect(inputs[1]?.getAttribute("aria-valuemin")).toBe("0");
        expect(inputs[2]?.getAttribute("aria-valuemin")).toBe("0");

        // 保存时按精确微积分 1_250_000 提交
        fireEvent.click(screen.getByRole("button", { name: "保存预算" }));
        await waitFor(() => expect(apiMocks.updateAgentPermission).toHaveBeenCalledTimes(2));
        expect(apiMocks.updateAgentPermission).toHaveBeenLastCalledWith({
            projectId: "p1",
            conversationId: "c1",
            version: 3,
            mode: "request_approval",
            maxCreditsMicrocredits: 1_250_000,
            maxGenerationTasks: 2,
            maxVideoSeconds: 10,
        });
    });

    test("从只读且 0 预算切换至自动模式时自动补齐默认 200 积分上限，任务/视频保持 0（不限制）", async () => {
        apiMocks.getAgentPermission.mockResolvedValue({
            mode: "read_only",
            version: 2,
            maxCreditsMicrocredits: 0,
            maxGenerationTasks: 0,
            maxVideoSeconds: 0,
        });
        apiMocks.updateAgentPermission.mockResolvedValue({
            mode: "auto",
            version: 3,
            maxCreditsMicrocredits: 200_000_000,
            maxGenerationTasks: 0,
            maxVideoSeconds: 0,
        });
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <CanvasPermissionControl projectId="p1" conversationId="c1" />
            </QueryClientProvider>,
        );

        const trigger = await screen.findByRole("button", { name: /执行权限：只读/ });
        await waitFor(() => expect(trigger).not.toBeDisabled());
        fireEvent.click(trigger);
        fireEvent.click(await screen.findByText("自动"));
        await waitFor(() => expect(apiMocks.updateAgentPermission).toHaveBeenCalledTimes(1));
        expect(apiMocks.updateAgentPermission).toHaveBeenCalledWith({
            projectId: "p1",
            conversationId: "c1",
            version: 2,
            mode: "auto",
            maxCreditsMicrocredits: 200_000_000,
            maxGenerationTasks: 0,
            maxVideoSeconds: 0,
        });
    });

    test("空白草稿态 (isDraftProject=true) 零远端请求、禁用权限切换、不变红并展示温和提示", async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <CanvasPermissionControl projectId="draft-1" conversationId="c1" isDraftProject />
            </QueryClientProvider>,
        );

        const trigger = screen.getByRole("button", { name: /执行权限：审批，添加内容创建画布后可修改权限/ });
        expect(trigger).toBeDisabled();
        expect(trigger.getAttribute("title")).toBe("添加内容创建画布后可修改权限");
        expect(trigger.className).not.toMatch(/text-red|bg-red/);

        fireEvent.click(trigger);
        await Promise.resolve();
        expect(apiMocks.getAgentPermission).not.toHaveBeenCalled();
        expect(apiMocks.updateAgentPermission).not.toHaveBeenCalled();
    });
});
