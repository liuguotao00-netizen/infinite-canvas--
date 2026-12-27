import { Typography } from "antd";

import type { AdminBillingOrderReview } from "@/features/admin/services/finance";
import { formatAdminCredits, microToCredits, type AdminBillingOrder } from "@/features/admin/services";

export function billingOrderUserLabel(order: AdminBillingOrder) {
    return order.userDisplayName || order.userAccount || "";
}

export function billingOrderReservedMicro(order: AdminBillingOrder) {
    return order.reservedAmountMicrocredits || order.amountMicrocredits || 0;
}

export function renderBillingOrderUsage(order: AdminBillingOrder) {
    if (order.billingMode === "image_usage") {
        return (
            <div className="text-xs leading-5">
                <div className="font-medium tabular-nums">
                    {order.status === "settled"
                        ? `${formatAdminCredits(microToCredits(order.actualAmountMicrocredits || 0))} 算力`
                        : "等待图片用量结算"}
                </div>
                <div className="text-zinc-500">
                    {order.imageUsage
                        ? `输入 ${order.imageUsage.inputImages} 张 · 输出 ${order.imageUsage.outputs?.length || 0} 张`
                        : `预留最多 ${order.imageMaxOutputImages ?? order.quantity ?? 0} 张`}
                </div>
                {order.imageUsage?.outputs?.length ? (
                    <div className="text-zinc-500">
                        {order.imageUsage.outputs
                            .slice(0, 3)
                            .map((image) => `${image.width}×${image.height}`)
                            .join("、")}
                        {order.imageUsage.outputs.length > 3 ? "…" : ""}
                    </div>
                ) : null}
            </div>
        );
    }
    if (order.billingMode === "token") {
        return (
            <div className="text-xs leading-5">
                <div className="font-medium tabular-nums">
                    {order.status === "settled"
                        ? `${formatAdminCredits(microToCredits(order.actualAmountMicrocredits || 0))} 算力`
                        : "等待用量结算"}
                </div>
                <TokenUsageDetail order={order} />
            </div>
        );
    }
    return (
        <span className="tabular-nums">
            {order.status === "settled" ? formatAdminCredits(microToCredits(order.actualAmountMicrocredits || 0)) : "--"}
        </span>
    );
}

function TokenUsageDetail({ order }: { order: AdminBillingOrder }) {
    const tokens = order.outputTokens ?? 0;
    let detail = "";
    if (order.usageSource === "video_formula") {
        detail = `公式结算 · ${tokens.toLocaleString()} 视频 Token`;
    } else if (order.capability === "video") {
        detail = `上游用量 · ${tokens.toLocaleString()} 视频 Token`;
    } else {
        detail = `输入 ${order.inputTokens ?? 0} · 输出 ${tokens} · 缓存命中 ${order.cachedTokens ?? 0}${
            order.cacheWriteTokens ? ` · 缓存写入 ${order.cacheWriteTokens}` : ""
        }`;
    }
    return <div className="text-zinc-500">{detail}</div>;
}

export function renderBillingReviewReason(order: AdminBillingOrderReview) {
    const text = order.reviewReason || order.error || order.note;
    return text ? <Typography.Text ellipsis>{text}</Typography.Text> : <Typography.Text type="secondary">费用状态不明确</Typography.Text>;
}