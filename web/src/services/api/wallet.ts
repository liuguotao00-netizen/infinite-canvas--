/**
 * 影策对齐：用户钱包与算力运营、账单核对等财务 API。
 */
import { apiGet, compactApiParams, type ApiParams } from "@/services/api/request";
import type { PaymentOrder } from "@/services/api/recharge";

export {
    fetchAdminBillingOrders,
    resolveAdminBillingOrder,
    resolveAdminBillingOrders,
    type AdminBillingOrder,
} from "@/services/api/admin";

export type CreditAccount = {
    id?: string;
    kind?: string;
    userId?: string;
    availableMicrocredits: number;
    reservedMicrocredits: number;
    imageAvailableMicrocredits?: number;
    imageReservedMicrocredits?: number;
    videoAvailableMicrocredits?: number;
    videoReservedMicrocredits?: number;
    version?: number;
    createdAt?: string;
    updatedAt?: string;
};

export function totalAvailableMicrocredits(
    account?: Pick<CreditAccount, "availableMicrocredits" | "imageAvailableMicrocredits" | "videoAvailableMicrocredits"> | null,
) {
    if (!account) return 0;
    return (account.availableMicrocredits || 0) + (account.imageAvailableMicrocredits || 0) + (account.videoAvailableMicrocredits || 0);
}

export function totalReservedMicrocredits(
    account?: Pick<CreditAccount, "reservedMicrocredits" | "imageReservedMicrocredits" | "videoReservedMicrocredits"> | null,
) {
    if (!account) return 0;
    return (account.reservedMicrocredits || 0) + (account.imageReservedMicrocredits || 0) + (account.videoReservedMicrocredits || 0);
}

export type WalletHistoryType = "all" | "income" | "expenses" | "consume" | "refund";

export type WalletHistoryEntry = {
    id: string;
    userId?: string;
    type: string;
    amount: number;
    balance?: number;
    amountMicrocredits?: number;
    balanceMicrocredits?: number;
    model?: string;
    scene?: string;
    note?: string;
    remark?: string;
    createdAt: string;
    billingOrderId?: string;
    billingStatus?: string;
    reservedMicrocredits?: number;
    chargedMicrocredits?: number;
    refundedMicrocredits?: number;
    paymentOrderId?: string;
};

export type WalletPolicy = {
    signupBonusMicrocredits: number;
    checkinBonusMicrocredits: number;
    checkedInToday: boolean;
};

export type WalletSummary = {
    account: CreditAccount;
    entries: WalletHistoryEntry[];
    total: number;
    page: number;
    pageSize: number;
    policy: WalletPolicy;
};

export type WalletQuery = {
    page?: number;
    pageSize?: number;
    type?: WalletHistoryType | string;
    date?: string;
    keyword?: string;
};

export async function getWallet(token: string, query: WalletQuery = {}) {
    return apiGet<WalletSummary>("/api/wallet", compactApiParams(query as ApiParams), token);
}

export type MyPaymentOrderList = {
    items: PaymentOrder[];
    total: number;
};

export async function listMyPaymentOrders(token: string, query: { page?: number; pageSize?: number; status?: string } = {}) {
    return apiGet<MyPaymentOrderList>("/api/me/payment-orders", compactApiParams(query), token);
}
