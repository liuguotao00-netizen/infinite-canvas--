/**
 * 影策对齐：用户钱包与算力流水 API。
 */
import { apiGet, compactApiParams, type ApiParams } from "@/shared/api/client";
import type { PaymentOrder } from "@/features/account/services/api/recharge";

type CreditAccount = {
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

type WalletPolicy = {
    signupBonusMicrocredits?: number;
    checkinBonusMicrocredits?: number;
    checkedInToday?: boolean;
};

export type WalletHistoryEntry = {
    id?: string;
    type: string;
    amountMicrocredits?: number;
    amount?: number;
    balance?: number;
    balanceMicrocredits?: number;
    availableAfterMicrocredits?: number;
    pool?: string;
    billingOrderId?: string;
    paymentOrderId?: string;
    createdAt: string;
    model?: string;
    scene?: string;
    note?: string;
    billingStatus?: string;
    reservedMicrocredits?: number;
    chargedMicrocredits?: number;
    refundedMicrocredits?: number;
};

type WalletSummary = {
    account?: CreditAccount;
    entries: WalletHistoryEntry[];
    total: number;
    page?: number;
    pageSize?: number;
    policy?: WalletPolicy;
};

type WalletQuery = {
    page?: number;
    pageSize?: number;
    date?: string;
    type?: string;
};

export async function getWallet(query: WalletQuery = {}) {
    const params = compactApiParams({
        page: query.page,
        pageSize: query.pageSize,
        date: query.date,
        type: query.type,
    } as ApiParams);
    return apiGet<WalletSummary>("/api/wallet", params);
}

type MyPaymentOrdersQuery = {
    page?: number;
    pageSize?: number;
};

export async function listMyPaymentOrders(query: MyPaymentOrdersQuery = {}) {
    const params = compactApiParams({ page: query.page, pageSize: query.pageSize } as ApiParams);
    return apiGet<{ items: PaymentOrder[]; total: number }>("/api/me/payment-orders", params);
}


