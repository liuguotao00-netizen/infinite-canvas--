import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import type { AdminAgentToolPolicy } from "@/features/admin";
import { ApiError } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

const mocks = vi.hoisted(() => ({
    fetch: vi.fn(),
    save: vi.fn(),
}));

vi.mock("@/features/admin", () => ({
    fetchAdminAgentTools: (...args: unknown[]) => mocks.fetch(...args),
    saveAdminAgentTools: (...args: unknown[]) => mocks.save(...args),
}));

import AdminAgentToolsPage from "./page";

const basePolicy: AdminAgentToolPolicy = {
    revision: 2,
    disabledTools: ["get_node"],
    tools: [
        { name: "get_node", description: "读取节点", domain: "read", risk: "read", conditions: [], enabled: false },
        { name: "generate_image", description: "生成图片", domain: "media", risk: "media", conditions: [], enabled: true },
        { name: "read_skill_file", description: "读取技能文档", domain: "read", risk: "read", conditions: [{ key: "skill_pool_available", label: "需有可用技能", description: "当前用户存在已启用技能时可用", source: "run_context" }], enabled: true },
        { name: "skill_search", description: "搜索可用技能", domain: "read", risk: "read", conditions: [{ key: "skill_pool_available", label: "需有可用技能", description: "当前用户存在已启用技能时可用", source: "run_context" }], enabled: true },
        { name: "analyze_video", description: "分析视频画面", domain: "vision", risk: "read", conditions: [{ key: "video_analysis_required", label: "需开启视频分析", description: "仅开启视频分析时可用", source: "run_context" }], enabled: true },
    ],
};

function policyWith(disabledTools: string[], revision = 3): AdminAgentToolPolicy {
    return {
        ...basePolicy,
        revision,
        disabledTools,
        tools: basePolicy.tools.map((item) => ({ ...item, enabled: !disabledTools.includes(item.name) })),
    };
}

function renderPage() {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const router = createMemoryRouter([{ path: "/admin/agent/tools", element: <AdminAgentToolsPage /> }], { initialEntries: ["/admin/agent/tools"] });
    return render(
        <QueryClientProvider client={queryClient}>
            <ConfigProvider>
                <AntdApp>
                    <RouterProvider router={router} />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

function switchFor(name: string) {
    return screen.getByRole("switch", { name: `${name} 允许 Agent 使用` });
}

describe("AdminAgentToolsPage", () => {
    beforeEach(() => {
        useUserStore.setState({ user: { id: "admin-1" } as never, isReady: true, status: "authenticated" });
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
        mocks.fetch.mockReset();
        mocks.save.mockReset();
        mocks.fetch.mockResolvedValue(basePolicy);
    });

    afterEach(() => {
        useUserStore.setState({ user: null, isReady: false, status: "unknown" });
    });

    test("shows scope, switch vs condition status, saves expectedRevision and verifies response", async () => {
        mocks.save.mockResolvedValue(policyWith(["generate_image", "get_node"]));
        renderPage();

        expect(await screen.findByText("Agent 工具调用配置")).toBeTruthy();
        expect(screen.getByText(/作用于全站服务端 Agent 工具目录与外部桥接工具能力/)).toBeTruthy();
        expect(screen.getByText(/当前为全站统一策略/)).toBeTruthy();
        expect(screen.getByText(/已提交的媒体任务继续按原流程执行和计费/)).toBeTruthy();

        const nodeRow = document.querySelector('[data-tool-name="get_node"]') as HTMLElement;
        expect(nodeRow.textContent).toContain("已禁用");
        const analyzeRow = document.querySelector('[data-tool-name="analyze_video"]') as HTMLElement;
        expect(analyzeRow.textContent).toContain("条件可用");
        expect(analyzeRow.textContent).toContain("需开启视频分析");
        expect(document.body.textContent).toContain("已启用：4");
        expect(screen.getByText("当前版本：v2")).toBeTruthy();

        fireEvent.click(switchFor("generate_image"));
        expect(screen.getByText("有未保存修改")).toBeTruthy();
        const saveButton = screen.getByRole("button", { name: /保存配置/ });
        expect(saveButton.hasAttribute("disabled")).toBe(false);
        fireEvent.click(saveButton);

        await waitFor(() => expect(mocks.save).toHaveBeenCalledWith({ expectedRevision: 2, disabledTools: ["generate_image", "get_node"] }));
        expect(await screen.findByText("当前版本：v3")).toBeTruthy();
        expect(screen.getByText("已保存")).toBeTruthy();
    });

    test("409 conflict preserves draft and shows reload prompt", async () => {
        mocks.save.mockRejectedValue(new ApiError("Agent 工具配置已被其他管理员修改，请刷新后重新确认", 409, "conflict"));
        renderPage();
        await screen.findByText("Agent 工具调用配置");

        fireEvent.click(switchFor("generate_image"));
        fireEvent.click(screen.getByRole("button", { name: /保存配置/ }));
        expect(await screen.findByText("配置已被其他管理员修改，请刷新后重新确认")).toBeTruthy();
        expect(switchFor("generate_image").getAttribute("aria-checked")).toBe("false");
        expect(screen.getByText("有未保存修改")).toBeTruthy();
        expect(mocks.save).toHaveBeenCalledWith({ expectedRevision: 2, disabledTools: ["generate_image", "get_node"] });
    });

    test("server response mismatch keeps draft and asks to reload", async () => {
        mocks.save.mockResolvedValue(policyWith(["get_node"], 3));
        renderPage();
        await screen.findByText("Agent 工具调用配置");

        fireEvent.click(switchFor("generate_image"));
        fireEvent.click(screen.getByRole("button", { name: /保存配置/ }));
        expect(await screen.findByText("服务端返回的工具配置与本次保存内容不一致，请重新读取后核对")).toBeTruthy();
        expect(switchFor("generate_image").getAttribute("aria-checked")).toBe("false");
        expect(screen.getByText("有未保存修改")).toBeTruthy();
    });

    test("search scopes batch operation to filtered tools and shows result count", async () => {
        renderPage();
        await screen.findByText("Agent 工具调用配置");
        fireEvent.change(screen.getByLabelText("搜索 Agent 工具"), { target: { value: "图片" } });
        expect(screen.getByText("显示 1 / 5 个工具")).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: "禁用筛选结果（1）" }));
        fireEvent.click(screen.getByRole("button", { name: /保存配置/ }));
        await waitFor(() => expect(mocks.save).toHaveBeenCalledWith({ expectedRevision: 2, disabledTools: ["generate_image", "get_node"] }));
    });

    test("disabling skill_search prompts confirmation dialog before saving", async () => {
        mocks.save.mockResolvedValue(policyWith(["get_node", "skill_search"]));
        renderPage();
        await screen.findByText("Agent 工具调用配置");

        fireEvent.click(switchFor("skill_search"));
        fireEvent.click(screen.getByRole("button", { name: /保存配置/ }));

        expect((await screen.findAllByText("禁用 skill_search？")).length).toBeGreaterThan(0);
        expect(mocks.save).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole("button", { name: "确认禁用" }));
        await waitFor(() => expect(mocks.save).toHaveBeenCalledWith({ expectedRevision: 2, disabledTools: ["get_node", "skill_search"] }));
    });
});
