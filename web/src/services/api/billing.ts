import { apiGet, apiPost, compactApiParams } from "@/services/api/request";
import type { PaymentOrder } from "@/services/api/recharge";

export type UserCreditLog = {
    id: string;
    type: string;
    amount: number;
    balance: number;
    remark: string;
    relatedId: string;
    createdAt: string;
};

export type UserCreditLogList = {
    items: UserCreditLog[];
    total: number;
};

export type UserPaymentOrderList = {
    items: PaymentOrder[];
    total: number;
};

export type BillingQuery = {
    page?: number;
    pageSize?: number;
    date?: string;
    type?: string;
};

export async function fetchMyCreditLogs(token: string, query: BillingQuery = {}) {
    return apiGet<UserCreditLogList>("/api/me/credit-logs", compactApiParams(query), token);
}

export async function fetchMyPaymentOrders(token: string, query: BillingQuery = {}) {
    return apiGet<UserPaymentOrderList>("/api/me/payment-orders", compactApiParams(query), token);
}

export const creditLogTypeLabels: Record<string, string> = {
    recharge_package: "套餐充值",
    recharge_bonus: "套餐赠送",
    ai_consume: "模型消费",
    ai_refund: "失败返还",
    credit_expire: "过期清零",
    admin_adjust: "平台调整",
};

export const creditLogTypeOptions = Object.entries(creditLogTypeLabels).map(([value, label]) => ({ value, label }));

export type BillingQuoteRequest = {
    modelKey: string;
    quantity?: number;
    resolution?: string;
    context?: Record<string, string>;
    imageInputs?: number;
    imageOutputs?: number;
};

export type BillingQuote = {
    modelKey: string;
    billingMode: string;
    priceCurrency: string;
    unitPriceMicrocredits: number;
    multiplierBasisPoints: number;
    quantity: number;
    amountMicrocredits: number;
    credits: number;
    capability: string;
    tierId?: string;
};

export async function quoteBilling(token: string, body: BillingQuoteRequest) {
    return apiPost<BillingQuote>("/api/v1/billing/quote", body, token);
}
