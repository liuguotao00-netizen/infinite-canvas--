// @vitest-environment jsdom
import { App as AntdApp } from "antd";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchUserStorageUsageMock = vi.fn();

vi.mock("@/shared/api/user-config", () => ({
    fetchUserStorageUsage: () => fetchUserStorageUsageMock(),
}));

import { UserStatusActions } from "./user-status-actions";
import { useUserStore } from "@/shared/stores/use-user-store";

function renderActions(props?: { onOpenShortcuts?: () => void }) {
    return render(
        <MemoryRouter>
            <AntdApp>
                <UserStatusActions {...props} />
            </AntdApp>
        </MemoryRouter>,
    );
}

describe("UserStatusActions 与极简头像悬浮卡片", () => {
    beforeEach(() => {
        fetchUserStorageUsageMock.mockReset().mockResolvedValue({
            file: { used: 1024 * 1024 * 512, total: 1024 * 1024 * 1024 * 5, granted: 0, unlimited: false, overLimit: false, readOnly: false },
        });
        useUserStore.setState({
            user: {
                id: "u-1",
                username: "alice",
                displayName: "爱丽丝",
                phoneMasked: "138****8888",
                avatarUrl: "",
                role: "admin",
                credits: 1280,
                hasPassword: true,
                createdAt: "",
                updatedAt: "",
            },
            status: "authenticated",
            isReady: true,
            isLoading: false,
        });
    });

    it("点击头像展开极简悬浮卡片，仅保留核心入口且按需加载云端空间", async () => {
        renderActions();

        expect(fetchUserStorageUsageMock).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole("button", { name: "账户中心" }));

        expect(await screen.findByText("爱丽丝")).toBeInTheDocument();
        expect(screen.getByText("138****8888")).toBeInTheDocument();
        expect(screen.getByText("管理员")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "个人信息" })).toHaveAttribute("href", "/account");
        expect(screen.getByRole("link", { name: /更新日志/ })).toHaveAttribute("href", "/account/version");
        expect(screen.getByRole("link", { name: "管理后台" })).toHaveAttribute("href", "/admin");
        expect(screen.getByRole("button", { name: "退出登录" })).toBeInTheDocument();

        await waitFor(() => {
            expect(fetchUserStorageUsageMock).toHaveBeenCalledTimes(1);
        });
    });

    it("普通用户不展示管理后台入口，且顶栏算力按钮直接指向账单页", async () => {
        useUserStore.setState((state) => ({
            ...state,
            user: state.user ? { ...state.user, role: "user" } : null,
        }));
        renderActions();

        expect(screen.getByRole("link", { name: "查看账单" })).toHaveAttribute("href", "/account/billing");
        fireEvent.click(screen.getByRole("button", { name: "账户中心" }));

        expect(await screen.findByRole("link", { name: "个人信息" })).toBeInTheDocument();
        expect(screen.queryByRole("link", { name: "管理后台" })).not.toBeInTheDocument();
    });

    it("画布模式登录态直接暴露独立快捷键按钮", () => {
        const onOpenShortcuts = vi.fn();
        renderActions({ onOpenShortcuts });

        fireEvent.click(screen.getByRole("button", { name: "快捷键" }));
        expect(onOpenShortcuts).toHaveBeenCalledTimes(1);
    });
});
