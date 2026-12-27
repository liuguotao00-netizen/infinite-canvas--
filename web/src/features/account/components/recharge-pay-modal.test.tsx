import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { beforeEach, describe, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
    fetchPaymentOrder: vi.fn(),
    refreshPaymentOrderPay: vi.fn(),
    fetchCurrentUser: vi.fn(),
    setSession: vi.fn(),
}));

vi.mock("@/features/account/services/api/recharge", () => ({
    fetchPaymentOrder: (...args: unknown[]) => mocks.fetchPaymentOrder(...args),
    refreshPaymentOrderPay: (...args: unknown[]) => mocks.refreshPaymentOrderPay(...args),
}));

vi.mock("@/shared/api/auth", () => ({
    fetchCurrentUser: (...args: unknown[]) => mocks.fetchCurrentUser(...args),
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: Record<string, unknown>) => unknown) =>
        selector({
            setSession: mocks.setSession,
        }),
}));

import { RechargePayModal, type PayModalState } from "./recharge-pay-modal";

function renderModal(payModal: PayModalState) {
    const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <ConfigProvider>
                <AntdApp>
                    <RechargePayModal
                        token="u-1"
                        payModal={payModal}
                        providerName="虎皮椒聚合支付"
                        fallbackCloseSeconds={300}
                        onUpdateModal={vi.fn()}
                        onClose={vi.fn()}
                    />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
}

describe("RechargePayModal 二维码图片直接展示与安全校验", () => {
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
        mocks.fetchPaymentOrder.mockReset().mockResolvedValue({ id: "ord-1", status: "pending" });
        mocks.refreshPaymentOrderPay.mockReset();
        mocks.fetchCurrentUser.mockReset();
        mocks.setSession.mockReset();
    });

    test("checkoutMode=qr_image 时直接渲染安全 HTTPS 二维码图片，杜绝套娃 QRCode", () => {
        renderModal({
            orderId: "ord-hupi-1",
            qrCode: "https://api.xunhupay.com/payments/wechat/qrcode?id=123",
            checkoutMode: "qr_image",
            productName: "100 算力包",
            amountFen: 1000,
            currency: "CNY",
            deadlineMs: Date.now() + 180_000,
        });

        const img = screen.getByRole("img", { name: "支付二维码" }) as HTMLImageElement;
        expect(img.getAttribute("src")).toBe("https://api.xunhupay.com/payments/wechat/qrcode?id=123");
        expect(document.querySelector(".ant-qrcode")).toBeNull();
    });

    test("checkoutMode=qr_code 但 qrCode 为二维码图片 URL（.png / qrcode 接口）时直接渲染图片不套娃", () => {
        const { unmount } = renderModal({
            orderId: "ord-hupi-2",
            qrCode: "https://api.xunhupay.com/payments/wechat/qrcode?id=456",
            checkoutMode: "qr_code",
            productName: "100 算力包",
            amountFen: 1000,
            currency: "CNY",
            deadlineMs: Date.now() + 180_000,
        });

        const img = screen.getByRole("img", { name: "支付二维码" }) as HTMLImageElement;
        expect(img.getAttribute("src")).toBe("https://api.xunhupay.com/payments/wechat/qrcode?id=456");
        expect(document.querySelector(".ant-qrcode")).toBeNull();
        unmount();

        renderModal({
            orderId: "ord-png-1",
            qrCode: "https://cdn.pay.example.com/qr/order-99.png?token=ok",
            checkoutMode: "qr_code",
            productName: "100 算力包",
            amountFen: 1000,
            currency: "CNY",
            deadlineMs: Date.now() + 180_000,
        });
        const pngImg = screen.getByRole("img", { name: "支付二维码" }) as HTMLImageElement;
        expect(pngImg.getAttribute("src")).toBe("https://cdn.pay.example.com/qr/order-99.png?token=ok");
        expect(document.querySelector(".ant-qrcode")).toBeNull();
    });

    test("普通支付协议码（weixin:// 或 https://qr.alipay.com/bax...）仍通过 QRCode 编码渲染", () => {
        const { unmount } = renderModal({
            orderId: "ord-wx-1",
            qrCode: "weixin://wxpay/bizpayurl?pr=abc123",
            checkoutMode: "qr_code",
            productName: "100 算力包",
            amountFen: 1000,
            currency: "CNY",
            deadlineMs: Date.now() + 180_000,
        });
        expect(screen.queryByRole("img", { name: "支付二维码" })).toBeNull();
        expect(document.querySelector(".ant-qrcode")).not.toBeNull();
        unmount();

        renderModal({
            orderId: "ord-ali-1",
            qrCode: "https://qr.alipay.com/bax0123456789",
            checkoutMode: "qr_code",
            productName: "100 算力包",
            amountFen: 1000,
            currency: "CNY",
            deadlineMs: Date.now() + 180_000,
        });
        expect(screen.queryByRole("img", { name: "支付二维码" })).toBeNull();
        expect(document.querySelector(".ant-qrcode")).not.toBeNull();
    });

    test("checkoutMode=qr_image 但地址非安全 HTTPS 时拒绝渲染 img 并给出安全提示", () => {
        renderModal({
            orderId: "ord-unsafe-img",
            qrCode: "http://insecure.example.com/qr.png",
            checkoutMode: "qr_image",
            productName: "100 算力包",
            amountFen: 1000,
            currency: "CNY",
            deadlineMs: Date.now() + 180_000,
        });

        expect(screen.queryByRole("img", { name: "支付二维码" })).toBeNull();
        expect(screen.getByText("支付二维码地址无效或不安全，请刷新重试")).toBeTruthy();
    });
});
