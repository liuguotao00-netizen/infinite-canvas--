import { apiGet, apiPost } from "@/shared/api/client";

type TopupProductKind = "credits" | "storage" | "membership";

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

type PaymentOrderCreateResult = {
    orderId: string;
    qrCode: string;
    checkoutMode?: string;
    providerId?: string;
};

export type PaymentOrder = {
    id: string;
    productName: string;
    productId?: string;
    productKind?: TopupProductKind;
    creditsMicrocredits: number;
    amountFen?: number;
    currency?: string;
    chargeAmountFen?: number;
    chargeCurrency?: string;
    merchantOrderNo?: string;
    providerId?: string;
    status: string;
    expiresAt?: string;
    checkoutExpiresAt?: string;
    paidAt?: string;
    creditedAt?: string;
    createdAt: string;
};

export async function fetchTopupProducts(kind?: TopupProductKind, signal?: AbortSignal) {
    return apiGet<TopupProduct[]>("/api/topup-products", kind ? { kind } : undefined, signal);
}

type MembershipCard = {
    term: string;
    enabled: boolean;
    currency: string;
    amountFen: number;
    membershipGroup: string;
    creditsMicrocredits: number;
    durationDays: number;
    name: string;
};

type MembershipStatus = {
    salesEnabled: boolean;
    storageSalesEnabled?: boolean;
    baseGroup: string;
    effectiveGroup: string;
    endsAt: string;
    cards: MembershipCard[] | null;
    allCards?: MembershipCard[] | null;
};

export async function fetchMembershipStatus(signal?: AbortSignal) {
    return apiGet<MembershipStatus>("/api/payments/membership", undefined, signal);
}



type PaymentMethodOption = {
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
    configId?: string;
    closeAfterMinutes?: number;
    settlementCurrency?: string;
    methods?: PaymentMethodOption[];
    /** 插件升级后旧配置快照版本不匹配：下单会被后端拒绝，前端不应展示为可选支付方式。 */
    requiresReconfigure?: boolean;
};

type PublicPaymentSettings = {
    defaultCurrency: string;
    usdCnyRate: string;
};

export async function fetchPaymentProviders(signal?: AbortSignal) {
    return apiGet<PaymentProviderOption[]>("/api/payment/providers", undefined, signal);
}

export async function fetchPublicPaymentSettings(signal?: AbortSignal) {
    return apiGet<PublicPaymentSettings>("/api/payment/settings", undefined, signal);
}

export async function createPaymentOrder(
    productId: string,
    providerId: string,
    idempotencyKey: string,
    method?: string,
) {
    return apiPost<PaymentOrderCreateResult>(
        "/api/payment/orders",
        { productId, providerId, idempotencyKey, method: method || undefined },
    );
}

type CheckinCreditsResult = {
    granted: boolean;
    account: RedeemCodeAccount;
    bonusMicrocredits: number;
};

export async function checkinCredits() {
    return apiPost<CheckinCreditsResult>("/api/wallet/checkin", {});
}

type RedeemCodeAccount = {
    availableMicrocredits: number;
    reservedMicrocredits: number;
    imageAvailableMicrocredits: number;
    imageReservedMicrocredits: number;
    videoAvailableMicrocredits: number;
    videoReservedMicrocredits: number;
};

type RedeemCodeResult = {
    amountMicrocredits: number;
    pool: string;
    account: RedeemCodeAccount;
};

export async function redeemCode(code: string) {
    return apiPost<RedeemCodeResult>("/api/redeem", { code });
}

export async function refreshPaymentOrderPay(orderId: string) {
    return apiPost<PaymentOrderCreateResult>(`/api/payment/orders/${encodeURIComponent(orderId)}/pay`, {});
}

export async function fetchPaymentOrder(orderId: string, signal?: AbortSignal) {
    return apiGet<PaymentOrder>(`/api/payment/orders/${encodeURIComponent(orderId)}`, undefined, signal);
}

type CreditsSummary = {
    credits: number;
    signupBonusMicrocredits?: number;
    checkinBonusMicrocredits?: number;
    checkedInToday?: boolean;
};

export async function fetchCreditsSummary() {
    return apiGet<CreditsSummary>("/api/credits/summary", undefined);
}
