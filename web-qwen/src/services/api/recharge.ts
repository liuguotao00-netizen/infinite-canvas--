import { apiGet, apiPost } from "@/services/api/request";

export type CreditPackage = {
    id: string;
    name: string;
    credits: number;
    bonusCredits: number;
    originalPriceCents: number;
    payPriceCents: number;
    marketingText: string;
    badgeText: string;
    validDays: number;
    sortOrder: number;
    enabled: boolean;
};

export type PaymentOrderCreateResult = {
    orderId: string;
    qrCode: string;
};

export type PaymentOrder = {
    id: string;
    packageName: string;
    credits: number;
    bonusCredits: number;
    payPriceCents: number;
    validDays: number;
    status: string;
    paidAt?: string;
    createdAt: string;
};

export async function fetchCreditPackages(token: string) {
    return apiGet<CreditPackage[]>("/api/credit-packages", undefined, token);
}

export async function createPaymentOrder(token: string, packageId: string) {
    return apiPost<PaymentOrderCreateResult>("/api/payment/orders", { packageId }, token);
}

export async function refreshPaymentOrderPay(token: string, orderId: string) {
    return apiPost<PaymentOrderCreateResult>(`/api/payment/orders/${encodeURIComponent(orderId)}/pay`, {}, token);
}

export async function fetchPaymentOrder(token: string, orderId: string) {
    return apiGet<PaymentOrder>(`/api/payment/orders/${encodeURIComponent(orderId)}`, undefined, token);
}

export type CreditsSummary = {
    credits: number;
    expiringWithin7Days: number;
};

export async function fetchCreditsSummary(token: string) {
    return apiGet<CreditsSummary>("/api/credits/summary", undefined, token);
}

export function formatYuan(cents: number) {
    return `¥${(cents / 100).toFixed(2)}`;
}