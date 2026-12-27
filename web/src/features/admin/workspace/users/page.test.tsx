import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { ApiError } from "@/shared/api/client";
import type { AdminUser } from "@/features/admin";

const mocks = vi.hoisted(() => ({
    fetchAdminUsers: vi.fn(),
    fetchAdminUserGroups: vi.fn(),
    saveAdminUser: vi.fn(),
    setAdminUserGroup: vi.fn(),
    adjustAdminUserPoolCredits: vi.fn(),
    deleteAdminUser: vi.fn(),
    grantAdminUserStorage: vi.fn(),
    clearSession: vi.fn(),
    messageSuccess: vi.fn(),
    messageError: vi.fn(),
    messageWarning: vi.fn(),
}));

vi.mock("@ant-design/pro-components", () => ({
    ProTable: ({
        columns,
        dataSource,
    }: {
        columns?: Array<{ key?: string; render?: (dom: ReactNode, record: AdminUser) => ReactNode }>;
        dataSource?: AdminUser[];
    }) => {
        const actionsCol = columns?.find((col) => col.key === "actions");
        return (
            <div data-testid="pro-table">
                {(dataSource || []).map((row) => (
                    <div key={row.id} data-testid={`user-row-${row.id}`}>
                        <span>{row.username}</span>
                        {actionsCol?.render?.(null, row)}
                    </div>
                ))}
            </div>
        );
    },
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminUsers: (...args: unknown[]) => mocks.fetchAdminUsers(...args),
        fetchAdminUserGroups: (...args: unknown[]) => mocks.fetchAdminUserGroups(...args),
        saveAdminUser: (...args: unknown[]) => mocks.saveAdminUser(...args),
        setAdminUserGroup: (...args: unknown[]) => mocks.setAdminUserGroup(...args),
        adjustAdminUserPoolCredits: (...args: unknown[]) => mocks.adjustAdminUserPoolCredits(...args),
        deleteAdminUser: (...args: unknown[]) => mocks.deleteAdminUser(...args),
        grantAdminUserStorage: (...args: unknown[]) => mocks.grantAdminUserStorage(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            user: { id: "admin-1" },
            clearSession: mocks.clearSession,
        }),
}));

vi.mock("./user-detail-drawer", () => ({
    UserDetailDrawer: () => null,
}));

import AdminUsersPage from "./page";

const sampleUser: AdminUser = {
    id: "user-1",
    username: "alice",
    avatarUrl: "",
    role: "user",
    credits: 10,
    phone: "13800138000",
    status: "active",
    lastLoginAt: "",
    createdAt: "2026-12-20T00:00:00Z",
    updatedAt: "2026-12-20T00:00:00Z",
    userGroup: "default",
};

function renderPage() {
    const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <ConfigProvider>
                <AntdApp>
                    <AdminUsersPage />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

describe("AdminUsersPage 调算力与删用户防重入提交", () => {
    beforeEach(() => {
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
        Object.values(mocks).forEach((fn) => fn.mockReset());
        mocks.fetchAdminUsers.mockResolvedValue({ items: [sampleUser], total: 1 });
        mocks.fetchAdminUserGroups.mockResolvedValue({ groups: [{ code: "default", name: "默认组" }] });
        vi.spyOn(AntdApp, "useApp").mockReturnValue({
            message: {
                success: mocks.messageSuccess,
                error: mocks.messageError,
                warning: mocks.messageWarning,
                info: vi.fn(),
            },
            modal: { confirm: vi.fn() },
            notification: {},
        } as never);
    });

    test("快速连点确认调整算力不会并发双发算力加减请求", async () => {
        let resolveAdjust!: (value: unknown) => void;
        mocks.adjustAdminUserPoolCredits.mockImplementation(
            () =>
                new Promise((resolve) => {
                    resolveAdjust = resolve;
                }),
        );

        renderPage();
        await screen.findByText("alice");

        // 打开调整弹窗（调整算力按钮）
        const adjustBtn = screen.getByRole("button", { name: "调整算力" });
        expect(adjustBtn).toBeTruthy();
        fireEvent.click(adjustBtn);

        await screen.findByText("调整 · alice");
        fireEvent.change(screen.getByPlaceholderText("例如 100 或 -20"), { target: { value: "50" } });
        fireEvent.change(screen.getByPlaceholderText("工单号或处理依据"), { target: { value: "工单 #1001" } });

        const okBtn = screen.getByRole("button", { name: "确认调整" });
        // 在 validateFields 与 mutation 请求在途阶段连续快速点击多次
        fireEvent.click(okBtn);
        fireEvent.click(okBtn);
        fireEvent.click(okBtn);

        await waitFor(() => expect(mocks.adjustAdminUserPoolCredits).toHaveBeenCalledTimes(1));
        expect(okBtn.classList.contains("ant-btn-loading")).toBe(true);

        // 请求仍在途时再次点击也绝不能触发第二次请求
        fireEvent.click(okBtn);
        expect(mocks.adjustAdminUserPoolCredits).toHaveBeenCalledTimes(1);

        resolveAdjust({ ok: true });
        await waitFor(() => expect(mocks.messageSuccess).toHaveBeenCalledWith("算力点已调整"));
        expect(mocks.adjustAdminUserPoolCredits).toHaveBeenCalledTimes(1);
    });

    test("调算力接口失败后会释放防重入锁并恢复按钮可重试提交", async () => {
        mocks.adjustAdminUserPoolCredits
            .mockRejectedValueOnce(new Error("网络波动"))
            .mockResolvedValueOnce({ ok: true });

        renderPage();
        await screen.findByText("alice");

        const adjustBtn = screen.getByRole("button", { name: "调整算力" });
        fireEvent.click(adjustBtn);
        await screen.findByText("调整 · alice");
        fireEvent.change(screen.getByPlaceholderText("例如 100 或 -20"), { target: { value: "-10" } });
        fireEvent.change(screen.getByPlaceholderText("工单号或处理依据"), { target: { value: "工单 #1002" } });

        const okBtn = screen.getByRole("button", { name: "确认调整" });
        fireEvent.click(okBtn);
        await waitFor(() => expect(mocks.messageError).toHaveBeenCalledWith("网络波动"));
        await waitFor(() => expect(okBtn.classList.contains("ant-btn-loading")).toBe(false));

        // 失败后弹窗保留且防重入锁已释放，可再次正常提交
        fireEvent.click(okBtn);
        await waitFor(() => expect(mocks.adjustAdminUserPoolCredits).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(mocks.messageSuccess).toHaveBeenCalledWith("算力点已调整"));
    });

    test("快速连点确认删除用户不会并发双发删除请求", async () => {
        let resolveDelete!: (value: unknown) => void;
        mocks.deleteAdminUser.mockImplementation(
            () =>
                new Promise((resolve) => {
                    resolveDelete = resolve;
                }),
        );

        renderPage();
        await screen.findByText("alice");

        const deleteTrigger = screen.getByRole("button", { name: "删除用户" });
        expect(deleteTrigger).toBeTruthy();
        fireEvent.click(deleteTrigger);

        await screen.findByText("删除用户");
        const confirmBtn = screen.getByRole("button", { name: /^删\s*除$/ });
        fireEvent.click(confirmBtn);
        fireEvent.click(confirmBtn);
        fireEvent.click(confirmBtn);

        await waitFor(() => expect(mocks.deleteAdminUser).toHaveBeenCalledTimes(1));
        expect(confirmBtn.classList.contains("ant-btn-loading")).toBe(true);

        resolveDelete({ ok: true });
        await waitFor(() => expect(mocks.messageSuccess).toHaveBeenCalledWith("用户已删除"));
        expect(mocks.deleteAdminUser).toHaveBeenCalledTimes(1);
    });

    test("编辑管理员/禁用/VIP 用户时正确回填角色、状态与基础分组，保存不误重置", async () => {
        const vipAdmin: AdminUser = {
            ...sampleUser,
            id: "user-vip-admin",
            username: "boss",
            role: "admin",
            status: "ban",
            userGroup: "vip",
        };
        mocks.fetchAdminUsers.mockResolvedValue({ items: [vipAdmin], total: 1 });
        mocks.fetchAdminUserGroups.mockResolvedValue({
            groups: [
                { code: "default", name: "默认组" },
                { code: "vip", name: "VIP 会员组" },
            ],
        });
        mocks.saveAdminUser.mockResolvedValue({ ...vipAdmin, username: "boss-new" });

        renderPage();
        await screen.findByText("boss");

        fireEvent.click(screen.getByRole("button", { name: "编辑" }));
        await screen.findByText("编辑用户");

        const accountInput = screen.getByPlaceholderText("用于登录（不可含空格）");
        fireEvent.change(accountInput, { target: { value: "boss-new" } });
        const displayNameInput = screen.getByPlaceholderText("用于前台展示（可选）");
        fireEvent.change(displayNameInput, { target: { value: "老板昵称" } });
        fireEvent.click(screen.getByRole("button", { name: /^保\s*存$/ }));

        await waitFor(() => expect(mocks.saveAdminUser).toHaveBeenCalledTimes(1));
        expect(mocks.saveAdminUser.mock.calls[0]?.[0]).toMatchObject({
            id: "user-vip-admin",
            username: "boss-new",
            displayName: "老板昵称",
            role: "admin",
            status: "ban",
            userGroup: "vip",
        });
        expect(mocks.setAdminUserGroup).not.toHaveBeenCalled();
    });

    test("仅在 ApiError status=401 或 reason=unauthorized 时清理会话，不再按中文错误文案误清会话", async () => {
        mocks.fetchAdminUsers.mockRejectedValueOnce(new Error("未登录，但并非 ApiError"));
        const first = renderPage();
        await waitFor(() => expect(mocks.messageError).toHaveBeenCalledWith("未登录，但并非 ApiError"));
        expect(mocks.clearSession).not.toHaveBeenCalled();
        first.unmount();

        mocks.fetchAdminUsers.mockRejectedValueOnce(new ApiError("权限不足", 403, "forbidden"));
        const second = renderPage();
        await waitFor(() => expect(mocks.messageError).toHaveBeenCalledWith("权限不足"));
        expect(mocks.clearSession).not.toHaveBeenCalled();
        second.unmount();

        mocks.fetchAdminUsers.mockRejectedValueOnce(new ApiError("session expired", 401, "unauthorized"));
        renderPage();
        await waitFor(() => expect(mocks.clearSession).toHaveBeenCalledTimes(1));
    });
});
