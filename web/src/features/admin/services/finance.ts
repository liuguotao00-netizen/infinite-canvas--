// 由原 services/api/admin.ts 按领域拆分，统一通过 ./index 对外导出。
import { apiDelete, apiDownloadBlob, apiGet, apiPost, apiPut, compactApiParams } from "@/shared/api/client";
import { MAX_TOPUP_CREDITS_MICROCREDITS } from "@/shared/constant/credits";
import type { AdminPaymentAnomalyList, AdminPaymentAnomalyQuery, AdminPaymentAnomalyResolvePayload, AdminPaymentAnomaly } from "./types/finance";
import type { AdminAnalytics, AnalyticsFilters, TopupProductKind, AdminTopupProduct, AdminUserQuery, AdminPaymentOrderList, AdminPaymentProviderView, AdminPaymentSyncPendingResult, AdminPaymentReconcileRun, AdminPaymentReconciliationQuery, AdminPaymentReconcileItem, AdminPaymentOrder, AdminRedeemBatch, AdminRedeemBatchCreatePayload, AdminRedeemBatchCreateResult, MembershipStatus, MembershipSalesSetting, MembershipTerm, MembershipCard, AdminCreditPolicy, FeatureAvailability, AdminBillingAutoRefundSetting, AdminBillingOrder } from "./types";

export async function fetchAdminAnalytics(filters: AnalyticsFilters = {}, signal?: AbortSignal) {
    return apiGet<AdminAnalytics>("/api/admin/analytics/overview", compactApiParams(filters as Record<string, never>), signal);
}

export async function exportAdminAnalytics(filters: AnalyticsFilters = {}, signal?: AbortSignal) {
    return apiDownloadBlob("/api/admin/analytics/export.csv", compactApiParams(filters as Record<string, never>), signal);
}

export async function fetchAdminTopupProducts(kind?: TopupProductKind, signal?: AbortSignal) {
    return apiGet<AdminTopupProduct[]>("/api/admin/topup-products", kind ? { kind } : undefined, signal);
}

export async function saveAdminTopupProduct(item: Partial<AdminTopupProduct>) {
    return apiPost<AdminTopupProduct>("/api/admin/topup-products", item);
}

export async function deleteAdminTopupProduct(id: string) {
    return apiDelete<{ ok: boolean }>(`/api/admin/topup-products/${encodeURIComponent(id)}`);
}

export async function fetchAdminPaymentOrders(query: AdminUserQuery & { status?: string } = {}, signal?: AbortSignal) {
    return apiGet<AdminPaymentOrderList>("/api/admin/payment-orders", compactApiParams(query), signal);
}

export async function fetchAdminPaymentProviders(signal?: AbortSignal) {
    return apiGet<AdminPaymentProviderView[]>("/api/admin/payment-providers", undefined, signal);
}

export async function updateAdminPaymentProviderConfig(providerId: string, body: { enabled: boolean; closeAfterMinutes: number; values: Record<string, string> }) {
    return apiPut<AdminPaymentProviderView>(`/api/admin/payment-providers/${encodeURIComponent(providerId)}/config`, body);
}

export async function syncAdminPendingPaymentOrders() {
    return apiPost<AdminPaymentSyncPendingResult>("/api/admin/payment-orders/sync-pending", {});
}

export async function runAdminPaymentTradeBillReconciliation(payload: { providerId: string; billDate: string }) {
    return apiPost<AdminPaymentReconcileRun>("/api/admin/payment-reconcile/trade-bill", payload);
}

export async function fetchAdminPaymentReconciliations(query: AdminPaymentReconciliationQuery = {}, signal?: AbortSignal) {
    return apiGet<{ runs: AdminPaymentReconcileRun[]; total: number; page: number; pageSize: number }>("/api/admin/payment-reconcile/runs", compactApiParams(query), signal);
}

export async function fetchAdminPaymentReconcileItems(runId: string, result?: string, page = 1, pageSize = 20, signal?: AbortSignal) {
    return apiGet<{ run: AdminPaymentReconcileRun; items: AdminPaymentReconcileItem[]; total: number; page: number; pageSize: number }>(
        `/api/admin/payment-reconcile/${encodeURIComponent(runId)}/items`,
        compactApiParams({ result: result && result !== "all" ? result : undefined, page, pageSize }),
        signal,
    );
}

/** 支付异常列表（对账/关单支付等异常订单人工处理入口）。 */
export async function fetchAdminPaymentAnomalies(query: AdminPaymentAnomalyQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminPaymentAnomalyList>("/api/admin/payment/anomalies", compactApiParams(query), signal);
}

export async function fetchAdminPaymentAnomaly(id: string, signal?: AbortSignal) {
    return apiGet<AdminPaymentAnomaly>(`/api/admin/payment/anomalies/${encodeURIComponent(id)}`, undefined, signal);
}

export async function resolveAdminPaymentAnomaly(id: string, payload: AdminPaymentAnomalyResolvePayload) {
    return apiPost<AdminPaymentAnomaly>(`/api/admin/payment/anomalies/${encodeURIComponent(id)}/resolve`, payload);
}

export async function syncAdminPaymentOrder(orderId: string) {
    return apiPost<AdminPaymentOrder>(`/api/admin/payment-orders/${encodeURIComponent(orderId)}/sync`, {});
}

export async function closeAdminPaymentOrder(orderId: string) {
    return apiPost<AdminPaymentOrder>(`/api/admin/payment-orders/${encodeURIComponent(orderId)}/close`, {});
}

export async function fetchAdminRedeemBatches(signal?: AbortSignal) {
    return apiGet<{ items: AdminRedeemBatch[] }>("/api/admin/redeem-batches", undefined, signal);
}

export async function createAdminRedeemBatch(payload: AdminRedeemBatchCreatePayload) {
    const amountMicrocredits = payload.amountMicrocredits;
    if (!Number.isSafeInteger(amountMicrocredits) || amountMicrocredits <= 0) {
        throw new Error("兑换额度必须为大于 0 的整数微积分");
    }
    if (amountMicrocredits > MAX_TOPUP_CREDITS_MICROCREDITS) {
        throw new Error("兑换额度超出上限");
    }
    return apiPost<AdminRedeemBatchCreateResult>("/api/admin/redeem-batches", {
        amountMicrocredits,
        count: payload.count,
        note: payload.note,
        onePerUser: payload.onePerUser,
        allowedCapability: payload.allowedCapability,
        expiresAt: payload.expiresAt,
    });
}

export async function disableAdminRedeemBatch(id: string) {
    return apiPost<{ disabled: boolean }>(`/api/admin/redeem-batches/${encodeURIComponent(id)}/disable`, {});
}

export async function fetchMembershipSales(signal?: AbortSignal) {
    return apiGet<MembershipStatus>("/api/payments/membership", undefined, signal);
}

export async function saveMembershipSales(salesEnabled: boolean) {
    return apiPut<MembershipSalesSetting>("/api/admin/payments/membership/sales", { salesEnabled });
}

export async function saveStorageSales(salesEnabled: boolean) {
    return apiPut<MembershipSalesSetting>("/api/admin/payments/storage/sales", { salesEnabled });
}

export async function saveMembershipCard(term: MembershipTerm, card: MembershipCard) {
    return apiPut<MembershipCard>(`/api/admin/payments/membership/cards/${encodeURIComponent(term)}`, { ...card, term });
}

export async function fetchAdminCreditPolicy(signal?: AbortSignal) {
    return apiGet<AdminCreditPolicy>("/api/admin/credit-policy", undefined, signal);
}

export async function fetchAdminFeatureAvailability(signal?: AbortSignal) {
    return apiGet<{ features: FeatureAvailability }>("/api/admin/settings/features", undefined, signal);
}

export async function saveAdminFeatureAvailability(features: FeatureAvailability) {
    return apiPut<{ features: FeatureAvailability }>("/api/admin/settings/features", { features });
}

export async function fetchAdminBillingAutoRefund(signal?: AbortSignal) {
    return apiGet<{ setting: AdminBillingAutoRefundSetting }>("/api/admin/settings/billing-auto-refund", undefined, signal);
}

export async function saveAdminBillingAutoRefund(enabled: boolean) {
    return apiPost<{ setting: AdminBillingAutoRefundSetting }>("/api/admin/settings/billing-auto-refund", { enabled });
}

export async function saveAdminCreditPolicy(policy: AdminCreditPolicy) {
    return apiPost<AdminCreditPolicy>("/api/admin/credit-policy", policy);
}

export type AdminBillingReviewAction = "reconcile" | "settle" | "refund" | "restore_charge" | "restore_waive";

export type AdminBillingOrderReview = AdminBillingOrder & {
    reviewVersion?: string;
    allowedActions?: AdminBillingReviewAction[];
    blockedReason?: string;
    taskStatus?: string;
    taskActive?: boolean;
    providerSubmitted?: boolean;
    delivered?: boolean;
    evidenceAvailable?: boolean;
    reviewReason?: string;
    billingUnit?: string;
    billingMode?: string;
};

type AdminBillingReviewResult = {
    id: string;
    outcome: string;
    status: string;
    reason?: string;
    msg?: string;
    reviewVersion?: string;
    allowedActions?: AdminBillingReviewAction[];
    taskStatus?: string;
    stillRunning?: boolean;
};

type AdminBillingEvidencePayload = {
    reviewVersion: string;
    note: string;
    amountMicrocredits?: number;
    durationMs?: number;
    inputTokens?: number;
    outputTokens?: number;
    cachedTokens?: number;
    cacheWriteTokens?: number;
    providerRequestId?: string;
    action?: "charge" | "waive";
};

type AdminBillingBatchReviewItem = {
    id: string;
    action: "reconcile" | "settle" | "refund";
    reviewVersion: string;
    note?: string;
    amountMicrocredits?: number;
    durationMs?: number;
    inputTokens?: number;
    outputTokens?: number;
    cachedTokens?: number;
    cacheWriteTokens?: number;
    providerRequestId?: string;
};

type AdminBillingBatchReviewResult = {
    items: { id: string; outcome: string; status?: string; reason?: string; msg?: string }[];
    succeededCount: number;
    processingCount: number;
    failedCount: number;
};

export async function fetchAdminBillingOrders(query: { status?: string; keyword?: string; page?: number; pageSize?: number } = {}, signal?: AbortSignal) {
    return apiGet<{ orders: AdminBillingOrderReview[]; total: number }>("/api/admin/billing-orders", { status: query.status || "review", keyword: query.keyword, page: query.page || 1, pageSize: query.pageSize || 20 }, signal);
}

export async function reconcileAdminBillingOrder(id: string, payload: { reviewVersion: string; note: string }) {
    return apiPost<AdminBillingReviewResult>(`/api/admin/billing-orders/${encodeURIComponent(id)}/reconcile`, payload);
}

export async function settleAdminUncertainBillingOrder(id: string, payload: AdminBillingEvidencePayload) {
    return apiPost<AdminBillingReviewResult>(`/api/admin/billing-orders/${encodeURIComponent(id)}/settle-uncertain`, payload);
}

export async function refundAdminUncertainBillingOrder(id: string, payload: { reviewVersion: string; note: string }) {
    return apiPost<AdminBillingReviewResult>(`/api/admin/billing-orders/${encodeURIComponent(id)}/refund-uncertain`, payload);
}

export async function restoreAdminRefundedBillingOrder(id: string, payload: AdminBillingEvidencePayload) {
    return apiPost<AdminBillingReviewResult>(`/api/admin/billing-orders/${encodeURIComponent(id)}/restore-refunded`, payload);
}

export async function reviewAdminBillingOrders(items: AdminBillingBatchReviewItem[], note: string) {
    return apiPost<AdminBillingBatchReviewResult>("/api/admin/billing-orders/batch-review", { items, note });
}
