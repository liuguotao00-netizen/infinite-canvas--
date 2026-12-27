import type { PaymentProviderOption } from "@/features/account/services/api/recharge";

/** 充值面板中的一个可选支付入口：渠道本身，或渠道内的一种支付方式。 */
export type PaymentOption = {
    key: string;
    providerId: string;
    method?: string;
    name: string;
    icon?: string;
    settlementCurrency: string;
    checkoutMode?: string;
    closeAfterMinutes?: number;
};

/** 渠道配置与当前插件版本不匹配时为 true：需管理员重新保存配置，前端不可作为可选支付方式。 */
function isPaymentProviderUnavailable(provider: PaymentProviderOption): boolean {
    return provider.requiresReconfigure === true;
}

/** 需要重新配置、当前不可用于下单的支付渠道。 */
export function unavailablePaymentProviders(providers: PaymentProviderOption[]): PaymentProviderOption[] {
    return providers.filter(isPaymentProviderUnavailable);
}

/** 把渠道列表展开成按钮：声明了支付方式的渠道每种方式一个入口，其余渠道一个入口；需重新配置的渠道不生成入口。 */
export function paymentOptionsFromProviders(providers: PaymentProviderOption[]): PaymentOption[] {
    return providers.filter((provider) => !isPaymentProviderUnavailable(provider)).flatMap((provider): PaymentOption[] => {
        const providerId = provider.providerId;
        const settlementCurrency = provider.settlementCurrency || "CNY";
        const methods = provider.methods || [];
        if (!methods.length) {
            return [
                {
                    key: providerId,
                    providerId,
                    name: provider.name,
                    icon: provider.icon,
                    settlementCurrency,
                    checkoutMode: provider.checkoutMode,
                    closeAfterMinutes: provider.closeAfterMinutes,
                },
            ];
        }
        return methods.map((method) => ({
            key: `${providerId}:${method.id}`,
            providerId,
            method: method.id,
            name: method.name,
            icon: method.icon || provider.icon,
            settlementCurrency,
            checkoutMode: provider.checkoutMode,
            closeAfterMinutes: provider.closeAfterMinutes,
        }));
    });
}

const RATE_SCALE = BigInt(1_000_000);
const ZERO = BigInt(0);
const TWO = BigInt(2);
const MAX_RATE_MICROS = BigInt(10_000) * RATE_SCALE;

/** 与后端 ParseUSDCnyRateMicros 一致。 */
function parsePaymentRateMicros(rate?: string): bigint | null {
    const text = (rate || "").trim();
    const match = /^(\d{1,5})(?:\.(\d{1,6}))?$/.exec(text);
    if (!match) return null;
    const micros = BigInt(match[1]) * RATE_SCALE + BigInt((match[2] || "").padEnd(6, "0") || "0");
    if (micros <= ZERO || micros > MAX_RATE_MICROS) return null;
    return micros;
}

/**
 * 预估渠道实收金额；不能换算时返回 null，调用方应禁用该支付入口。
 */
export function estimatePaymentCharge(
    amountFen: number,
    from: string,
    to: string,
    rate?: string,
): { amountFen: number; currency: string } | null {
    const fromCurrency = (from || "CNY").toUpperCase();
    const toCurrency = (to || "CNY").toUpperCase();
    if (fromCurrency === toCurrency) return { amountFen, currency: toCurrency };
    const micros = parsePaymentRateMicros(rate);
    if (!micros) return null;
    const amount = BigInt(Math.trunc(amountFen));
    let numerator: bigint;
    let denominator: bigint;
    if (fromCurrency === "USD" && toCurrency === "CNY") {
        numerator = amount * micros;
        denominator = RATE_SCALE;
    } else if (fromCurrency === "CNY" && toCurrency === "USD") {
        numerator = amount * RATE_SCALE;
        denominator = micros;
    } else {
        return null;
    }
    const charge = (numerator + denominator / TWO) / denominator;
    if (charge <= ZERO) return null;
    return { amountFen: Number(charge), currency: toCurrency };
}
