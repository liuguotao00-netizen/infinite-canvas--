import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { App as AntdApp, ConfigProvider } from "antd";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    fetchTopupProducts: vi.fn(),
    fetchMembershipStatus: vi.fn(),
    fetchPaymentProviders: vi.fn(),
    fetchPublicPaymentSettings: vi.fn(),
    createPaymentOrder: vi.fn(),
    fetchPaymentOrder: vi.fn(),
    refreshPaymentOrderPay: vi.fn(),
    redeemCode: vi.fn(),
    fetchCurrentUser: vi.fn(),
    setSession: vi.fn(),
    messageError: vi.fn(),
    messageSuccess: vi.fn(),
    messageWarning: vi.fn(),
    messageInfo: vi.fn(),
}));

vi.mock("@/features/account/services/api/recharge", () => ({
    fetchTopupProducts: (...args: unknown[]) => mocks.fetchTopupProducts(...args),
    fetchMembershipStatus: (...args: unknown[]) => mocks.fetchMembershipStatus(...args),
    fetchPaymentProviders: (...args: unknown[]) => mocks.fetchPaymentProviders(...args),
    fetchPublicPaymentSettings: (...args: unknown[]) => mocks.fetchPublicPaymentSettings(...args),
    createPaymentOrder: (...args: unknown[]) => mocks.createPaymentOrder(...args),
    fetchPaymentOrder: (...args: unknown[]) => mocks.fetchPaymentOrder(...args),
    refreshPaymentOrderPay: (...args: unknown[]) => mocks.refreshPaymentOrderPay(...args),
    redeemCode: (...args: unknown[]) => mocks.redeemCode(...args),
}));

vi.mock("@/shared/api/auth", () => ({
    fetchCurrentUser: (...args: unknown[]) => mocks.fetchCurrentUser(...args),
}));

vi.mock("@/shared/hooks/use-user-storage-usage", () => ({
    useUserStorageUsage: () => ({ usage: null, loading: false }),
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            user: { id: "u-1", credits: 120 },
            setSession: mocks.setSession,
        }),
}));

import { RechargeView } from "./recharge-view";

function renderRechargeView() {
    const queryClient = new QueryClient({
        defaultOptions: {
            queries: { retry: false, gcTime: 0 },
            mutations: { retry: false },
        },
    });
    return render(
        <MemoryRouter>
            <QueryClientProvider client={queryClient}>
                <ConfigProvider>
                    <AntdApp>
                        <RechargeView />
                    </AntdApp>
                </ConfigProvider>
            </QueryClientProvider>
        </MemoryRouter>,
    );
}

describe("RechargeView TanStack Query、安全校验、上架策略与防重入", () => {
    let openSpy: ReturnType<typeof vi.spyOn>;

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
        openSpy = vi.spyOn(window, "open").mockImplementation(() => null);

        mocks.fetchTopupProducts.mockImplementation(async (kind: string) =>
            kind === "credits"
                ? [
                      {
                          id: "prod-1",
                          name: "100 算力包",
                          amountFen: 1000,
                          currency: "CNY",
                          creditsMicrocredits: 100_000_000,
                          saleStrategy: "unlimited",
                          saleStatus: "on_sale",
                          canPurchase: true,
                      },
                  ]
                : [],
        );
        mocks.fetchMembershipStatus.mockResolvedValue({ salesEnabled: false, storageSalesEnabled: false });
        mocks.fetchPaymentProviders.mockResolvedValue([
            {
                providerId: "alipay-page",
                name: "支付宝网页收银台",
                checkoutMode: "redirect",
                settlementCurrency: "CNY",
                closeAfterMinutes: 15,
            },
        ]);
        mocks.fetchPublicPaymentSettings.mockResolvedValue({ usdCnyRate: "7.25" });
        mocks.fetchPaymentOrder.mockResolvedValue({ id: "ord-1", status: "pending" });
        mocks.fetchCurrentUser.mockResolvedValue({ id: "u-1", credits: 200 });

        vi.spyOn(AntdApp, "useApp").mockReturnValue({
            message: {
                error: mocks.messageError,
                success: mocks.messageSuccess,
                warning: mocks.messageWarning,
                info: mocks.messageInfo,
            },
            modal: {},
            notification: {},
        } as never);
    });

    afterEach(() => {
        openSpy.mockRestore();
    });

    test("合法 https:// 支付链接允许以 noopener,noreferrer 在新窗口打开", async () => {
        mocks.createPaymentOrder.mockResolvedValue({
            orderId: "ord-safe",
            qrCode: "https://pay.example.com/checkout?token=abc",
            checkoutMode: "redirect",
        });

        renderRechargeView();
        const buyButton = await screen.findByRole("button", { name: /立即购买/ });
        await waitFor(() => expect(buyButton).not.toBeDisabled());
        fireEvent.click(buyButton);

        const openButton = await screen.findByRole("button", { name: "前往收银台支付" });
        fireEvent.click(openButton);

        expect(openSpy).toHaveBeenCalledTimes(1);
        expect(openSpy).toHaveBeenCalledWith(
            "https://pay.example.com/checkout?token=abc",
            "_blank",
            "noopener,noreferrer",
        );
        expect(mocks.messageError).not.toHaveBeenCalled();
    });

    test.each([
        "javascript:alert(document.domain)",
        "JAVASCRIPT:alert(1)",
        "data:text/html,<script>alert(1)</script>",
        "vbscript:msgbox(1)",
        "//evil.example.com/phish",
    ])("危险协议或非法支付链接 %s 被严格阻断，不调用 window.open", async (dangerousUrl) => {
        mocks.createPaymentOrder.mockResolvedValue({
            orderId: "ord-unsafe",
            qrCode: dangerousUrl,
            checkoutMode: "redirect",
        });

        const view = renderRechargeView();
        const buyButton = await screen.findByRole("button", { name: /立即购买/ });
        await waitFor(() => expect(buyButton).not.toBeDisabled());
        fireEvent.click(buyButton);

        const openButton = await screen.findByRole("button", { name: "前往收银台支付" });
        fireEvent.click(openButton);

        await waitFor(() => expect(mocks.messageError).toHaveBeenCalledWith("支付跳转链接无效或不安全，请刷新重试"));
        expect(openSpy).not.toHaveBeenCalled();
        view.unmount();
    });

    test("连点购买与弹窗内连点兑换受同步防重入锁保护，绝不重复提交", async () => {
        let resolveOrder: (value: unknown) => void = () => undefined;
        mocks.createPaymentOrder.mockImplementation(
            () => new Promise((resolve) => { resolveOrder = resolve; }),
        );
        let resolveRedeem: (value: unknown) => void = () => undefined;
        mocks.redeemCode.mockImplementation(
            () => new Promise((resolve) => { resolveRedeem = resolve; }),
        );

        renderRechargeView();
        const buyButton = await screen.findByRole("button", { name: /立即购买/ });
        await waitFor(() => expect(buyButton).not.toBeDisabled());
        fireEvent.click(buyButton);
        fireEvent.click(buyButton);
        fireEvent.click(buyButton);
        await waitFor(() => expect(mocks.createPaymentOrder).toHaveBeenCalledTimes(1));

        resolveOrder({
            orderId: "ord-single",
            qrCode: "https://pay.example.com/ok",
            checkoutMode: "redirect",
        });
        await screen.findByRole("button", { name: "前往收银台支付" });

        // 关闭收银弹窗后点击右上角「兑换码」打开兑换弹窗
        fireEvent.click(screen.getByRole("button", { name: "关闭收银台" }));
        fireEvent.click(screen.getByRole("button", { name: "兑换码" }));

        const input = await screen.findByPlaceholderText("输入兑换码");
        fireEvent.change(input, { target: { value: "CODE-123" } });
        const redeemBtn = screen.getByRole("button", { name: /确认兑换/ });
        fireEvent.click(redeemBtn);
        fireEvent.click(redeemBtn);
        await waitFor(() => expect(mocks.redeemCode).toHaveBeenCalledTimes(1));

        resolveRedeem({ amountMicrocredits: 50_000_000, pool: "general" });
        await waitFor(() => expect(mocks.messageSuccess).toHaveBeenCalledWith("兑换成功，到账 50 算力"));
        expect(mocks.setSession).toHaveBeenCalledWith({ id: "u-1", credits: 200 });
    });

    test("周期限购、限量库存与已售罄策略正确展示，售罄套餐按钮禁用", async () => {
        mocks.fetchTopupProducts.mockImplementation(async (kind: string) =>
            kind === "credits"
                ? [
                      {
                          id: "p-periodic",
                          name: "周期特惠包",
                          amountFen: 1900,
                          currency: "CNY",
                          creditsMicrocredits: 600_000_000,
                          saleStrategy: "periodic",
                          periodDays: 30,
                          periodPurchaseLimit: 1,
                          saleStatus: "on_sale",
                          canPurchase: true,
                      },
                      {
                          id: "p-soldout",
                          name: "限量特供包",
                          amountFen: 9900,
                          currency: "CNY",
                          creditsMicrocredits: 5000_000_000,
                          saleStrategy: "inventory",
                          stockTotal: 50,
                          stockRemaining: 0,
                          saleStatus: "sold_out",
                          canPurchase: false,
                      },
                  ]
                : [],
        );

        renderRechargeView();
        expect(await screen.findByText("每 30 天限 1 次")).toBeTruthy();
        expect(screen.getByText("0 / 50")).toBeTruthy();
        const soldOutBtn = screen.getByRole("button", { name: "已售罄" });
        expect(soldOutBtn).toBeDisabled();
    });
});
