// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

const retryBootstrapAuthSessionMock = vi.fn(async () => undefined);
const loadPublicSettingsMock = vi.fn(async () => undefined);

vi.mock("@/features/layout", () => ({
    AppTopNav: () => <nav data-testid="top-nav">nav</nav>,
}));

vi.mock("@/shared/auth/auth-session", () => ({
    retryBootstrapAuthSession: () => retryBootstrapAuthSessionMock(),
}));

vi.mock("@/shared/stores/use-config-store", () => ({
    useConfigStore: {
        getState: () => ({ loadPublicSettings: () => loadPublicSettingsMock() }),
    },
}));

import { bindAccountSessionCoordinator, useUserStore } from "@/shared/stores/use-user-store";
import UserLayout from "./layout";

function renderAt(initialEntry: string) {
    const router = createMemoryRouter(
        [
            {
                element: <UserLayout />,
                children: [
                    { path: "login", element: <div data-testid="login-page">login</div> },
                    { path: "account/billing", element: <div data-testid="billing-page">billing</div> },
                    { path: "canvas/:id", element: <div data-testid="canvas-page">canvas</div> },
                ],
            },
        ],
        { initialEntries: [initialEntry] },
    );
    render(<RouterProvider router={router} />);
    return router;
}

describe("UserLayout offlineError 独立重试兜底 (HIGH-35)", () => {
    beforeEach(() => {
        bindAccountSessionCoordinator(() => undefined);
        retryBootstrapAuthSessionMock.mockClear();
        loadPublicSettingsMock.mockClear();
        useUserStore.setState({ user: null, status: "unknown", isReady: false, isLoading: false });
    });

    it("受保护页面遇到 offlineError 时展示离线提示与重试按钮，严禁踢回 /login 并保留完整路径与 query", async () => {
        useUserStore.setState({ user: null, status: "offlineError", isReady: true, isLoading: false });

        const router = renderAt("/account/billing?tab=orders&page=2");

        expect(screen.getByText("网络连接异常")).toBeInTheDocument();
        expect(screen.queryByTestId("login-page")).not.toBeInTheDocument();
        expect(router.state.location.pathname).toBe("/account/billing");
        expect(router.state.location.search).toBe("?tab=orders&page=2");

        fireEvent.click(screen.getByRole("button", { name: /重试连接/ }));
        await waitFor(() => {
            expect(retryBootstrapAuthSessionMock).toHaveBeenCalledTimes(1);
        });
    });

    it("非受保护页面遇到 offlineError 时展示离线提示条与重试按钮，不阻塞本地页面且不跳 /login", async () => {
        useUserStore.setState({ user: null, status: "offlineError", isReady: true, isLoading: false });

        const router = renderAt("/canvas/c1?node=n1");

        expect(screen.getByTestId("canvas-page")).toBeInTheDocument();
        expect(screen.getByRole("status")).toBeInTheDocument();
        expect(router.state.location.pathname).toBe("/canvas/c1");
        expect(router.state.location.search).toBe("?node=n1");

        fireEvent.click(screen.getByRole("button", { name: /重试连接/ }));
        await waitFor(() => {
            expect(retryBootstrapAuthSessionMock).toHaveBeenCalledTimes(1);
        });
    });

    it("受保护页面明确未登录（guest）时才跳 /login，并完整保留路径与 query", async () => {
        useUserStore.setState({ user: null, status: "guest", isReady: true, isLoading: false });

        const router = renderAt("/account/billing?tab=orders&page=2");

        await waitFor(() => {
            expect(screen.getByTestId("login-page")).toBeInTheDocument();
        });
        expect(router.state.location.pathname).toBe("/login");
        expect(router.state.location.search).toBe(`?redirect=${encodeURIComponent("/account/billing?tab=orders&page=2")}`);
    });
});
