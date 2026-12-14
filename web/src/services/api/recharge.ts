import { apiGet, apiPost } from "@/services/api/request";

export type TopupProductKind = "credits" | "storage" | "membership";

export type TopupProduct = {
    id: string;
    name: string;
    description?: string;
    kind: TopupProductKind;
    amountFen: number;
    currency: string;
    creditsMicrocredits: number;
    storageBytes: number;
    storageDurationDays: number;
    membershipGroup?: string;
    membershipDays?: number;
    enabled: boolean;
    sortOrder: number;
    saleStrategy?: string;
    periodDays?: number;
    periodPurchaseLimit?: number;
    stockTotal?: number;
    stockRemaining?: number;
    saleStartAt?: string;
    saleEndAt?: string;
    saleStatus?: string;
    canPurchase?: boolean;
};

export type PaymentOrderCreateResult = {
    orderId: string;
    qrCode: string;
};

export type PaymentOrder = {
    id: string;
    productName: string;
    productId?: string;
    credits: number;
    amountFen?: number;
    chargeAmountFen?: number;
    merchantOrderNo?: string;
    providerId?: string;
    status: string;
    paidAt?: string;
    creditedAt?: string;
    createdAt: string;
};

export async function fetchTopupProducts(token: string, kind?: TopupProductKind) {
    return apiGet<TopupProduct[]>("/api/topup-products", kind ? { kind } : undefined, token);
}

export type MembershipCard = {
    term: string;
    enabled: boolean;
    currency: string;
    amountFen: number;
    membershipGroup: string;
    creditsMicrocredits: number;
    durationDays: number;
    name: string;
};

export type MembershipStatus = {
    salesEnabled: boolean;
    storageSalesEnabled?: boolean;
    baseGroup: string;
    effectiveGroup: string;
    endsAt: string;
    cards: MembershipCard[] | null;
    allCards?: MembershipCard[] | null;
};

export async function fetchMembershipStatus(token: string) {
    return apiGet<MembershipStatus>("/api/payments/membership", undefined, token);
}

export function membershipPackageId(term: string) {
    return `membership-${term}`;
}

export type PaymentMethodOption = {
    id: string;
    name: string;
    icon?: string;
};

export type PaymentProviderOption = {
    providerId: string;
    pluginId?: string;
    version?: string;
    name: string;
    icon?: string;
    enabled?: boolean;
    checkoutMode?: string;
    settlementCurrency?: string;
    methods?: PaymentMethodOption[];
};

export type PublicPaymentSettings = {
    defaultCurrency: string;
    usdCnyRate: string;
};

export async function fetchPaymentProviders(token: string) {
    return apiGet<PaymentProviderOption[]>("/api/payment/providers", undefined, token);
}

export async function fetchPublicPaymentSettings(token: string) {
    return apiGet<PublicPaymentSettings>("/api/payment/settings", undefined, token);
}

export async function createPaymentOrder(
    token: string,
    productId: string,
    providerId: string,
    idempotencyKey: string,
    method?: string,
) {
    return apiPost<PaymentOrderCreateResult>(
        "/api/payment/orders",
        { productId, providerId, idempotencyKey, method: method || undefined },
        token,
    );
}

export async function checkinCredits(token: string) {
    return apiPost<{ granted: boolean }>("/api/wallet/checkin", {}, token);
}

export async function redeemCode(token: string, code: string) {
    return apiPost<{ amountCredits: number; pool: string }>("/api/redeem", { code }, token);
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
    checkinBonusMicrocredits?: number;
    checkedInToday?: boolean;
};

export async function fetchCreditsSummary(token: string) {
    return apiGet<CreditsSummary>("/api/credits/summary", undefined, token);
}

export function formatYuan(cents: number) {
    return `¥${(cents / 100).toFixed(2)}`;
}
