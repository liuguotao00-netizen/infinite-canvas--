import { describe, expect, it } from "vitest";

import type { PaymentProviderOption } from "@/features/account/services/api/recharge";

import { paymentOptionsFromProviders, unavailablePaymentProviders } from "./payment-options";

const providers: PaymentProviderOption[] = [
    {
        providerId: "wechat-native",
        name: "微信支付",
        settlementCurrency: "CNY",
        methods: [{ id: "wechat", name: "微信支付" }],
    },
    {
        providerId: "alipay-page-pay",
        name: "支付宝",
        settlementCurrency: "CNY",
        requiresReconfigure: true,
        methods: [{ id: "alipay", name: "支付宝" }],
    },
    {
        providerId: "unionpay",
        name: "云闪付",
    },
];

describe("paymentOptionsFromProviders", () => {
    it("展开可用渠道支付方式并过滤插件升级后需重新配置的渠道", () => {
        const options = paymentOptionsFromProviders(providers);
        expect(options.map((item) => item.key)).toEqual(["wechat-native:wechat", "unionpay"]);
        expect(options.map((item) => item.providerId)).not.toContain("alipay-page-pay");
    });

    it("列出需要重新配置的渠道供用户侧展示不可用提示", () => {
        expect(unavailablePaymentProviders(providers).map((item) => item.providerId)).toEqual(["alipay-page-pay"]);
        expect(unavailablePaymentProviders([{ providerId: "wechat-native", name: "微信支付", requiresReconfigure: false }])).toEqual([]);
    });
});
