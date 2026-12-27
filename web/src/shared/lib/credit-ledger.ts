/** 钱包账本展示（逻辑对齐影策，产品文案统一为「算力」） */

const CREDIT_SCALE = 1_000_000;

export const creditLogTypeLabels: Record<string, string> = {
    payment_topup: "在线充值",
    consume: "模型调用",
    refund: "消费退款",
    redeem: "兑换码充值",
    signup_bonus: "注册奖励",
    checkin_bonus: "签到奖励",
    membership_bonus: "会员赠送",
    team_transfer: "团队算力划转",
    admin_adjustment: "后台调整",
    admin_grant: "后台调整",
    referral_commission: "推广返佣",
    billing: "模型调用",
};

export const creditLogPoolLabels: Record<string, string> = {
    general: "通用",
    image: "图片",
    video: "视频",
};

/** income=充值记录，expenses=算力消耗历史 */
export const walletHistoryTypeOptions = [
    { value: "income", label: "充值记录" },
    { value: "expenses", label: "算力消耗历史" },
    { value: "consume", label: "模型调用" },
    { value: "refund", label: "消费退款" },
] as const;

/** 用户账单列表状态标签（ledger 摘要用语） */


/** 管理端计费订单表格状态（影策 billingStatusLabels） */
export const adminBillingStatusLabels: Record<string, string> = {
    uncertain: "待核对",
    running: "运行中",
    reserved: "已预授权",
    settled: "已结算",
    refunded: "已退款",
};

function microToDisplayCredits(micro: number): number {
    return micro / CREDIT_SCALE;
}

/** 将微积分格式化为不含千分位逗号的数值字符串（支持安全参与 Number 换算）。 */
export function formatCredits(micro: number, precision = 6): string {
    const value = microToDisplayCredits(Number.isFinite(micro) ? micro : 0);
    return Number.isInteger(value) ? String(value) : String(Number(value.toFixed(precision)));
}

type FormatMicroCreditsOptions = {
    minimumFractionDigits?: number;
    useGrouping?: boolean;
};

export function formatMicroCredits(micro: number, precision = 6, options?: FormatMicroCreditsOptions): string {
    const value = microToDisplayCredits(Number.isFinite(micro) ? micro : 0);
    return value.toLocaleString("zh-CN", {
        minimumFractionDigits: options?.minimumFractionDigits,
        maximumFractionDigits: precision,
        useGrouping: options?.useGrouping,
    });
}

export type BillingLogProjection = {
    type: string;
    billingStatus?: string;
    reservedMicrocredits?: number;
    chargedMicrocredits?: number;
    refundedMicrocredits?: number;
    model?: string;
    note?: string;
};

/** 影策 workspace-wallet-history-row */
export function billingLogPresentation(entry: BillingLogProjection): { title: string; summary: string; detail: string } {
    if (entry.type !== "billing") {
        return { title: "", summary: "", detail: "" };
    }
    const title = creditLogTypeLabels.billing;
    const reserved = formatMicroCredits(entry.reservedMicrocredits ?? 0);
    let summary = "";
    let detail = "";
    switch (entry.billingStatus) {
        case "settled": {
            const charged = formatMicroCredits(entry.chargedMicrocredits ?? 0);
            summary = `实际消耗 ${charged} 算力`;
            const released = entry.refundedMicrocredits ?? 0;
            const chargedMicro = entry.chargedMicrocredits ?? 0;
            const reservedMicro = entry.reservedMicrocredits ?? 0;
            if (released > 0) {
                detail = `原预留 ${reserved}，未使用的 ${formatMicroCredits(released)} 已释放。`;
            } else if (chargedMicro > reservedMicro) {
                detail = `原预留 ${reserved}，另补扣 ${formatMicroCredits(chargedMicro - reservedMicro)} 算力。`;
            } else {
                detail = `原预留 ${reserved} 算力，已完成结算。`;
            }
            break;
        }
        case "refunded":
            summary = "已退回 · 未扣费";
            detail = `原预留 ${reserved}，未使用的 ${formatMicroCredits(entry.refundedMicrocredits ?? entry.reservedMicrocredits ?? 0)} 已释放。`;
            break;
        case "uncertain":
            summary = "费用待核对";
            detail = `冻结 ${reserved} 算力，等待费用核对。`;
            break;
        case "running":
        case "reserved":
            summary = "待结算";
            detail = `已冻结 ${reserved} 算力，尚未计入实际消耗。`;
            break;
        default:
            summary = "";
            break;
    }
    return { title, summary, detail };
}

export function billingLogSummary(entry: BillingLogProjection): string {
    const { summary, detail } = billingLogPresentation(entry);
    if (!summary && !detail) return "";
    return detail ? `${summary} ${detail}` : summary;
}