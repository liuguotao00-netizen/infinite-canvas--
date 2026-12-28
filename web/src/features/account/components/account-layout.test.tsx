// @vitest-environment jsdom
import { App as AntdApp } from "antd";
import { render, screen } from "@testing-library/react";
import { createMemoryRouter, Navigate, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import { AccountLayout } from "./account-layout";
import { useUserStore } from "@/shared/stores/use-user-store";

function renderAccount(initialPath = "/account") {
    const router = createMemoryRouter(
        [
            {
                path: "/account",
                element: (
                    <AntdApp>
                        <AccountLayout />
                    </AntdApp>
                ),
                children: [
                    { index: true, element: <Navigate to="/account/security" replace /> },
                    { path: "security", element: <h1>账号与安全</h1> },
                    { path: "billing", element: <div>billing-page</div> },
                ],
            },
        ],
        { initialEntries: [initialPath] },
    );
    render(<RouterProvider router={router} />);
    return router;
}

describe("独立个人中心布局", () => {
    beforeEach(() => {
        useUserStore.setState({
            user: {
                id: "u-1",
                username: "bob",
                displayName: "鲍勃",
                phoneMasked: "139****0000",
                avatarUrl: "",
                role: "admin",
                credits: 4500,
                hasPassword: true,
                createdAt: "",
                updatedAt: "",
            },
            status: "authenticated",
            isReady: true,
            isLoading: false,
        });
    });

    it("访问 /account 自动进入账号与安全，并渲染去重后的分组导航", async () => {
        const router = renderAccount("/account");

        expect(await screen.findByRole("heading", { name: "账号与安全" })).toBeInTheDocument();
        expect(router.state.location.pathname).toBe("/account/security");
        expect(screen.queryByRole("link", { name: "概览" })).not.toBeInTheDocument();
        expect(screen.queryByRole("link", { name: /充值中心/ })).not.toBeInTheDocument();
        expect(screen.getAllByRole("link", { name: /管理后台/ }).length).toBeGreaterThan(0);
        expect(screen.getAllByRole("link", { name: /更新日志/ }).length).toBeGreaterThan(0);
    });

    it("普通用户侧栏不显示管理后台链接", async () => {
        useUserStore.setState((state) => ({
            ...state,
            user: state.user ? { ...state.user, role: "user" } : null,
        }));
        renderAccount("/account");

        expect(await screen.findByRole("heading", { name: "账号与安全" })).toBeInTheDocument();
        expect(screen.queryByRole("link", { name: /管理后台/ })).not.toBeInTheDocument();
    });
});
