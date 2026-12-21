import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchAdminPaymentProviders = vi.fn();
const fetchAdminSettings = vi.fn();
const saveAdminPaymentSettings = vi.fn();
const updateAdminPaymentProviderConfig = vi.fn();

vi.mock("@/features/admin", () => ({
    fetchAdminPaymentProviders: (...args: unknown[]) => fetchAdminPaymentProviders(...args),
    fetchAdminSettings: (...args: unknown[]) => fetchAdminSettings(...args),
    saveAdminPaymentSettings: (...args: unknown[]) => saveAdminPaymentSettings(...args),
    updateAdminPaymentProviderConfig: (...args: unknown[]) => updateAdminPaymentProviderConfig(...args),
}));

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

import { PaymentSettingsPanel } from "./payment-settings-panel";

const outdatedProvider = {
    id: "alipay-page-pay",
    pluginId: "payment-alipay-page",
    name: "支付宝电脑网站支付",
    icon: "brand:alipay",
    checkoutMode: "page",
    enabled: true,
    configured: true,
    closeAfterMinutes: 30,
    configId: "cfg-old",
    version: 2,
    notifyUrl: "https://canvas.example.com/api/payments/notify/alipay-page-pay/cfg-old",
    values: {
        siteOrigin: "https://canvas.example.com",
        appId: "2021000000000000",
        sellerId: "",
        gateway: "https://openapi.alipay.com/gateway.do",
        settlementCurrency: "CNY",
    },
    secretConfigured: { merchantPrivateKey: true, alipayPublicKey: true },
    configFields: [
        { name: "siteOrigin", type: "url", label: "服务器公网地址", required: true, description: "用于生成支付宝异步通知地址。" },
        { name: "appId", type: "string", label: "应用 AppID", required: true },
        { name: "sellerId", type: "string", label: "支付宝商户 PID", required: true },
        { name: "merchantPrivateKey", type: "textarea", label: "应用私钥", required: true, secret: true },
        { name: "alipayPublicKey", type: "textarea", label: "支付宝公钥", required: true, secret: true },
        { name: "gateway", type: "url", label: "支付宝网关", required: true, default: "https://openapi.alipay.com/gateway.do" },
        { name: "sandbox", type: "bool", label: "沙箱环境", default: "false" },
    ],
    requiresReconfigure: true,
};

const adminSettings = {
    public: {},
    private: { payment: { defaultCurrency: "CNY", usdCnyRate: "7.25" } },
};

function renderPanel() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <App>
                <PaymentSettingsPanel />
            </App>
        </QueryClientProvider>,
    );
}

describe("PaymentSettingsPanel 插件升级重新配置", () => {
    beforeEach(() => {
        fetchAdminPaymentProviders.mockReset().mockResolvedValue([outdatedProvider]);
        fetchAdminSettings.mockReset().mockResolvedValue(adminSettings);
        saveAdminPaymentSettings.mockReset().mockResolvedValue(adminSettings);
        updateAdminPaymentProviderConfig.mockReset().mockResolvedValue({
            ...outdatedProvider,
            version: 3,
            configId: "cfg-new",
            requiresReconfigure: false,
        });
        vi.spyOn(App, "useApp").mockReturnValue({
            message: { success: vi.fn(), error: vi.fn(), warning: vi.fn() },
            modal: {},
            notification: {},
        } as never);
    });

    it("展示版本不匹配提示、禁用启用开关并保留动态配置字段", async () => {
        renderPanel();

        await waitFor(() => expect(screen.getByText("需重新配置")).toBeTruthy());
        expect(screen.getByText("插件已升级，需要重新保存配置后启用")).toBeTruthy();

        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /重新保存配置/ }));
        });

        await waitFor(() => expect(screen.getByRole("dialog")).toBeTruthy());
        expect(screen.getByLabelText(/服务器公网地址/)).toHaveValue("https://canvas.example.com");
        expect(screen.getByLabelText(/支付宝商户 PID/)).toHaveValue("");
        expect(screen.getByLabelText(/支付宝网关/)).toHaveValue("https://openapi.alipay.com/gateway.do");
        expect(screen.getByLabelText(/支付宝网关/).tagName).toBe("INPUT");
        const enabledSwitch = screen.getByRole("switch", { name: "启用渠道" });
        expect((enabledSwitch as HTMLButtonElement).disabled).toBe(true);
    });

    it("重新保存配置时按原启用状态提交并包含 siteOrigin/sellerId/gateway", async () => {
        renderPanel();

        await waitFor(() => expect(screen.getByRole("button", { name: /重新保存配置/ })).toBeTruthy());
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /重新保存配置/ }));
        });
        await waitFor(() => expect(screen.getByRole("dialog")).toBeTruthy());

        await act(async () => {
            fireEvent.change(screen.getByLabelText(/支付宝商户 PID/), { target: { value: "2088000000000000" } });
        });
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /保存新版本/ }));
        });

        await waitFor(() => expect(updateAdminPaymentProviderConfig).toHaveBeenCalledTimes(1));
        const [providerId, body] = updateAdminPaymentProviderConfig.mock.calls[0] as [
            string,
            { enabled: boolean; closeAfterMinutes: number; values: Record<string, string> },
        ];
        expect(providerId).toBe("alipay-page-pay");
        expect(body.enabled).toBe(true);
        expect(body.values).toMatchObject({
            siteOrigin: "https://canvas.example.com",
            sellerId: "2088000000000000",
            gateway: "https://openapi.alipay.com/gateway.do",
        });
    });
});
