import { adminBillingStatusLabels } from "@/shared/lib/credit-ledger";
import type { AdminCreditPolicy, AdminCreditPool } from "@/features/admin";
import type { AdminBillingOrderReview, AdminBillingReviewAction } from "@/features/admin/services/finance";

/** 算力运营页类型、筛选选项与表单换算辅助（纯函数）。 */
export const SCALE = 1_000_000;

export type PolicyForm = {
    signupBonus: number;
    checkinBonus: number;
    defaultMultiplier: number;
    overrides: { modelKey: string; multiplier: number }[];
};

export type AdjustForm = { userId: string; pool: AdminCreditPool; amount: number; note: string };

export const adjustPoolOptions: { label: string; value: AdminCreditPool }[] = [
    { label: "通用可用算力", value: "general" },
    { label: "仅限图片算力", value: "image" },
    { label: "仅限视频算力", value: "video" },
];

export function adjustPoolLabel(pool?: AdminCreditPool) {
    return adjustPoolOptions.find((item) => item.value === pool)?.label || "通用可用算力";
}

export type ResolveTarget = { ids: string[]; action: AdminBillingReviewAction; orders: AdminBillingOrderReview[] };

export type EvidenceForm = {
    note: string;
    amountCredits?: number;
    durationMs?: number;
    inputTokens?: number;
    outputTokens?: number;
    cachedTokens?: number;
    cacheWriteTokens?: number;
    providerRequestId?: string;
};

export const statusOptions = [
    { label: "待核对队列", value: "review" },
    { label: "全部历史", value: "all" },
    { label: "费用待核对", value: "uncertain" },
    { label: "运行中", value: "running" },
    { label: "已预授权", value: "reserved" },
    { label: "已结算", value: "settled" },
    { label: "已退款", value: "refunded" },
];

export const statusLabels = adminBillingStatusLabels;


export function resolveTitle(target: ResolveTarget | null) {
    if (!target) return "";
    const batch = target.ids.length > 1;
    if (target.action === "refund") return batch ? "批量退回预授权算力" : "确认退回预授权算力";
    if (target.action === "reconcile") return batch ? "批量核查计费订单" : "核查计费订单";
    if (target.action === "restore_charge") return "确认补扣已退款账单";
    if (target.action === "restore_waive") return "确认免除补扣";
    return batch ? "批量确认结算" : "确认结算计费订单";
}

export function reservedTotal(target: ResolveTarget | null) {
    if (!target) return 0;
    const ids = new Set(target.ids);
    return target.orders.filter((order) => ids.has(order.id)).reduce((sum, order) => sum + (order.reservedAmountMicrocredits || 0), 0);
}

export function allowedActions(order: AdminBillingOrderReview): AdminBillingReviewAction[] {
    return order.allowedActions || [];
}

export function canReview(order: AdminBillingOrderReview) {
    return allowedActions(order).length > 0;
}

export function canBatchAction(order: AdminBillingOrderReview, action: AdminBillingReviewAction) {
    if (action === "restore_charge" || action === "restore_waive") return false;
    return allowedActions(order).includes(action);
}

export function needsEvidence(order: AdminBillingOrderReview, action: AdminBillingReviewAction) {
    if (action !== "settle" && action !== "restore_charge") return false;
    return !order.evidenceAvailable;
}

export function openResolve(
    rows: AdminBillingOrderReview[],
    action: AdminBillingReviewAction,
    setTarget: (target: ResolveTarget) => void,
    noteForm: { resetFields: () => void },
) {
    if (rows.length === 0) return;
    noteForm.resetFields();
    setTarget({ ids: rows.map((row) => row.id), action, orders: rows });
}

export function creditsToMicro(amount?: number) {
    if (amount == null || Number.isNaN(amount)) return undefined;
    return Math.round(amount * SCALE);
}

export function policyPayload(values: PolicyForm): AdminCreditPolicy {
    const modelMultiplierBasisPoints: Record<string, number> = {};
    for (const row of values.overrides || []) {
        const key = (row.modelKey || "").trim();
        if (!key) continue;
        modelMultiplierBasisPoints[key] = Math.round((Number(row.multiplier) || 1) * 10000);
    }
    return {
        defaultMultiplierBasisPoints: Math.round((Number(values.defaultMultiplier) || 1) * 10000),
        modelMultiplierBasisPoints,
        signupBonusMicrocredits: Math.round((Number(values.signupBonus) || 0) * SCALE),
        checkinBonusMicrocredits: Math.round((Number(values.checkinBonus) || 0) * SCALE),
    };
}

export function toForm(policy: AdminCreditPolicy): PolicyForm {
    return {
        signupBonus: (policy.signupBonusMicrocredits || 0) / SCALE,
        checkinBonus: (policy.checkinBonusMicrocredits || 0) / SCALE,
        defaultMultiplier: (policy.defaultMultiplierBasisPoints || 10000) / 10000,
        overrides: Object.entries(policy.modelMultiplierBasisPoints || {}).map(([modelKey, bps]) => ({
            modelKey,
            multiplier: (bps || 10000) / 10000,
        })),
    };
}
