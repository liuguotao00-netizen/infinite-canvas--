import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchAdminPaymentProviders = vi.fn();
const fetchAdminPaymentSettings = vi.fn();
const saveAdminPaymentSettings = vi.fn();
const updateAdminPaymentProviderConfig = vi.fn();

vi.mock("@/features/admin", () => ({
    adminSettingsQueryKeys: {
        payment: (token: string) => ["admin", "settings", "payment", token] as const,
    },
    fetchAdminPaymentProviders: (...args: unknown[]) => fetchAdminPaymentProviders(...args),
    fetchAdminPaymentSettings: (...args: unknown[]) => fetchAdminPaymentSettings(...args),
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

const paymentSettings = {
    defaultCurrency: "CNY",
    usdCnyRate: "7.25",
    membership: { salesEnabled: true },
    storage: { salesEnabled: false },
};

function renderPanel() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(
        <QueryClientProvider client={client}>
            <App>
                <PaymentSettingsPanel />
            </App>
        </QueryClientProvider>,
    );
    return { ...view, client };
}

describe("PaymentSettingsPanel 插件升级重新配置", () => {
    beforeEach(() => {
        fetchAdminPaymentProviders.mockReset().mockResolvedValue([outdatedProvider]);
        fetchAdminPaymentSettings.mockReset().mockResolvedValue(paymentSettings);
        saveAdminPaymentSettings.mockReset().mockResolvedValue({
            defaultCurrency: "USD",
            usdCnyRate: "7.30",
            membership: { salesEnabled: true },
            storage: { salesEnabled: false },
        });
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

    it("保存结算汇率时发送平铺 AdminPrivatePaymentSettings 并更新独立 payment 子域缓存", async () => {
        const updatedPayment = {
            defaultCurrency: "USD",
            usdCnyRate: "7.30",
            membership: { salesEnabled: true },
            storage: { salesEnabled: false },
        };
        fetchAdminPaymentSettings.mockReset().mockResolvedValueOnce(paymentSettings).mockResolvedValue(updatedPayment);
        saveAdminPaymentSettings.mockReset().mockResolvedValue(updatedPayment);
        const { client } = renderPanel();

        await waitFor(() => expect(screen.getByLabelText("USD/CNY")).toHaveValue("7.25"));

        await act(async () => {
            fireEvent.change(screen.getByLabelText("默认币种"), { target: { value: "USD" } });
            fireEvent.change(screen.getByLabelText("USD/CNY"), { target: { value: " 7.30 " } });
        });
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: "保存汇率" }));
        });

        await waitFor(() => expect(saveAdminPaymentSettings).toHaveBeenCalledTimes(1));
        const submitted = saveAdminPaymentSettings.mock.calls[0]?.[0] as Record<string, unknown>;
        expect(submitted).toEqual(updatedPayment);
        expect("public" in submitted).toBe(false);
        expect("private" in submitted).toBe(false);

        await waitFor(() => {
            const cached = client.getQueryData(["admin", "settings", "payment", "admin-1"]) as {
                defaultCurrency?: string;
                usdCnyRate?: string;
            };
            expect(cached?.defaultCurrency).toBe("USD");
            expect(cached?.usdCnyRate).toBe("7.30");
        });
    });

    it("动态表单支持 password 掩码输入、枚举 select、multiselect 逗号转换、动态 expiryPolicy 与易支付/虎皮椒/支付FM 品牌图标", async () => {
        const epayProvider = {
            id: "epay",
            pluginId: "official-payment-epay",
            name: "易支付",
            icon: "assets/icon.svg",
            checkoutMode: "redirect",
            enabled: true,
            configured: true,
            closeAfterMinutes: 10,
            expiryPolicy: { defaultMinutes: 10, minMinutes: 3, maxMinutes: 15 },
            configId: "cfg-epay",
            version: 1,
            values: {
                siteOrigin: "https://canvas.example.com",
                pid: "10001",
                submitMode: "api",
                payTypes: "alipay,wxpay",
            },
            secretConfigured: { key: true },
            configFields: [
                { name: "siteOrigin", type: "url", label: "服务器公网地址", required: true },
                { name: "pid", type: "string", label: "商户号 (pid)", required: true },
                { name: "key", type: "password", label: "商户密钥 (key)", secret: true },
                { name: "submitMode", type: "string", label: "下单方式", default: "api", values: ["api", "submit"] },
                { name: "payTypes", type: "multiselect", label: "启用的支付方式", default: "alipay,wxpay", values: ["alipay", "wxpay", "qqpay", "usdt"] },
            ],
        };
        const xunhuProvider = {
            ...epayProvider,
            id: "xunhupay-aggregate",
            pluginId: "official-payment-xunhupay",
            name: "虎皮椒聚合支付",
            icon: "assets/icon.svg",
        };
        const zhifufmProvider = {
            ...epayProvider,
            id: "zhifufm-pay",
            pluginId: "official-payment-zhifufm",
            name: "支付FM",
            icon: "assets/icon.svg",
        };
        fetchAdminPaymentProviders.mockReset().mockResolvedValue([epayProvider, xunhuProvider, zhifufmProvider]);
        updateAdminPaymentProviderConfig.mockReset().mockResolvedValue({ ...epayProvider, version: 2 });

        renderPanel();
        await waitFor(() => expect(screen.getByText("易支付")).toBeTruthy());
        expect(screen.getByLabelText("易支付")).toBeTruthy();
        expect(screen.getByLabelText("虎皮椒聚合支付")).toBeTruthy();
        expect(screen.getByLabelText("支付FM")).toBeTruthy();

        const configButtons = screen.getAllByRole("button", { name: /配置/ });
        await act(async () => {
            fireEvent.click(configButtons[0]!);
        });
        await waitFor(() => expect(screen.getByRole("dialog")).toBeTruthy());

        // password 字段渲染为密码输入框且设置 autoComplete="new-password"
        const keyInput = screen.getByLabelText("商户密钥 (key)") as HTMLInputElement;
        expect(keyInput.type).toBe("password");
        expect(keyInput.getAttribute("autocomplete")).toBe("new-password");

        // 动态关单范围文案与 InputNumber 边界使用插件 expiryPolicy（3–15）
        expect(screen.getByText("允许范围 3–15 分钟")).toBeTruthy();
        const closeInput = screen.getByRole("spinbutton", { name: "未支付关单（分钟）" }) as HTMLInputElement;
        expect(closeInput.getAttribute("aria-valuemin")).toBe("3");
        expect(closeInput.getAttribute("aria-valuemax")).toBe("15");

        // 带 values 的 string 字段与 multiselect 均渲染为 Select 组合框
        expect(screen.getByRole("combobox", { name: "下单方式" })).toBeTruthy();
        expect(screen.getByRole("combobox", { name: "启用的支付方式" })).toBeTruthy();

        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /保存新版本/ }));
        });
        await waitFor(() => expect(updateAdminPaymentProviderConfig).toHaveBeenCalledTimes(1));
        const [, body] = updateAdminPaymentProviderConfig.mock.calls[0] as [
            string,
            { enabled: boolean; closeAfterMinutes: number; values: Record<string, string> },
        ];
        expect(body.closeAfterMinutes).toBe(10);
        expect(body.values.submitMode).toBe("api");
        expect(body.values.payTypes).toBe("alipay,wxpay");
    });
});
