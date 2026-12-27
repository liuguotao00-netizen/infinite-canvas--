import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    fetchAdminCreditPolicy: vi.fn(),
    saveAdminCreditPolicy: vi.fn(),
    adjustAdminUserPoolCredits: vi.fn(),
    fetchAdminBillingOrders: vi.fn(),
    reconcileAdminBillingOrder: vi.fn(),
    settleAdminUncertainBillingOrder: vi.fn(),
    refundAdminUncertainBillingOrder: vi.fn(),
    restoreAdminRefundedBillingOrder: vi.fn(),
    reviewAdminBillingOrders: vi.fn(),
    fetchAdminUsers: vi.fn(),
    refreshCurrentUser: vi.fn(),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminCreditPolicy: (...args: unknown[]) => mocks.fetchAdminCreditPolicy(...args),
        saveAdminCreditPolicy: (...args: unknown[]) => mocks.saveAdminCreditPolicy(...args),
        adjustAdminUserPoolCredits: (...args: unknown[]) => mocks.adjustAdminUserPoolCredits(...args),
        fetchAdminUsers: (...args: unknown[]) => mocks.fetchAdminUsers(...args),
    };
});

vi.mock("@/features/admin/services/finance", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin/services/finance")>("@/features/admin/services/finance");
    return {
        ...actual,
        fetchAdminBillingOrders: (...args: unknown[]) => mocks.fetchAdminBillingOrders(...args),
        reconcileAdminBillingOrder: (...args: unknown[]) => mocks.reconcileAdminBillingOrder(...args),
        settleAdminUncertainBillingOrder: (...args: unknown[]) => mocks.settleAdminUncertainBillingOrder(...args),
        refundAdminUncertainBillingOrder: (...args: unknown[]) => mocks.refundAdminUncertainBillingOrder(...args),
        restoreAdminRefundedBillingOrder: (...args: unknown[]) => mocks.restoreAdminRefundedBillingOrder(...args),
        reviewAdminBillingOrders: (...args: unknown[]) => mocks.reviewAdminBillingOrders(...args),
    };
});

vi.mock("@/features/admin/components/admin/billing-auto-refund-toggle", () => ({
    BillingAutoRefundToggle: () => <div data-testid="auto-refund-toggle" />,
}));

vi.mock("@/shared/auth/auth-session", () => ({
    refreshCurrentUser: (...args: unknown[]) => mocks.refreshCurrentUser(...args),
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

import CreditOperationsPage from "./page";

describe("CreditOperationsPage 拆解与防双击/缓存失效", () => {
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
        mocks.fetchAdminCreditPolicy.mockResolvedValue({
            defaultMultiplierBasisPoints: 10000,
            modelMultiplierBasisPoints: {},
            signupBonusMicrocredits: 10_000_000,
            checkinBonusMicrocredits: 1_000_000,
        });
        mocks.fetchAdminBillingOrders.mockResolvedValue({ orders: [], total: 0 });
        mocks.fetchAdminUsers.mockResolvedValue({ items: [{ id: "u-1", username: "alice" }] });
        mocks.refreshCurrentUser.mockResolvedValue(undefined);
        vi.spyOn(App, "useApp").mockReturnValue({
            message: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
            modal: { confirm: vi.fn() },
            notification: {},
        } as never);
    });

    test("停止注册和签到赠送防双击只发 1 次请求，且只失效真实关联缓存不发空气 wallet 失效", async () => {
        let resolveSave!: (value: unknown) => void;
        mocks.saveAdminCreditPolicy.mockImplementation(
            () =>
                new Promise((resolve) => {
                    resolveSave = resolve;
                }),
        );

        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const invalidateSpy = vi.spyOn(client, "invalidateQueries");
        render(
            <QueryClientProvider client={client}>
                <App>
                    <CreditOperationsPage />
                </App>
            </QueryClientProvider>,
        );

        const stopButton = await screen.findByRole("button", { name: "停止注册和签到赠送" });
        // 同步连点两次：inFlightRef 应立刻阻断第二次
        fireEvent.click(stopButton);
        fireEvent.click(stopButton);
        await waitFor(() => expect(mocks.saveAdminCreditPolicy).toHaveBeenCalledTimes(1));

        await act(async () => {
            resolveSave({
                defaultMultiplierBasisPoints: 10000,
                modelMultiplierBasisPoints: {},
                signupBonusMicrocredits: 0,
                checkinBonusMicrocredits: 0,
            });
        });

        await waitFor(() => expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["admin", "credit-policy"] }));
        expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ["admin", "audit-events"] });
        expect(invalidateSpy).not.toHaveBeenCalledWith({ queryKey: ["wallet"] });
    });

    test("刷新按钮仅触发单次 fetchAdminBillingOrders，不重复发 refetch + invalidate 双重请求", async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <App>
                    <CreditOperationsPage />
                </App>
            </QueryClientProvider>,
        );

        await screen.findByText("当前没有待核对订单");
        expect(mocks.fetchAdminBillingOrders).toHaveBeenCalledTimes(1);
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: "刷新" }));
        });
        await waitFor(() => expect(mocks.fetchAdminBillingOrders).toHaveBeenCalledTimes(2));
    });
});
