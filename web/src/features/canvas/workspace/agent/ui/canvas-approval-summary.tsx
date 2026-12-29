import { useEffect, useState } from "react";
import { Clock } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { formatCredits } from "@/shared/lib/credit-ledger";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasApprovalCardModel } from "../core/canvas-approval-policy";

function remainingSecondsOf(expiresAt: string, nowMs: number): number | null {
    const target = Date.parse(expiresAt);
    if (!Number.isFinite(target)) return null;
    return Math.max(0, Math.floor((target - nowMs) / 1000));
}

function formatCountdown(seconds: number): string {
    if (seconds <= 0) return "已过期";
    const hours = Math.floor(seconds / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    const secs = seconds % 60;
    const mm = String(minutes).padStart(2, "0");
    const ss = String(secs).padStart(2, "0");
    return hours > 0 ? `${String(hours).padStart(2, "0")}:${mm}:${ss}` : `${mm}:${ss}`;
}

/** 审批有效期实时倒计时微标：等宽数字每秒递减，临近 60 秒自动转柔和琥珀色提醒。 */
export function CanvasApprovalCountdown({ expiresAt }: { expiresAt: string }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [nowMs, setNowMs] = useState(() => Date.now());
    const remaining = remainingSecondsOf(expiresAt, nowMs);

    useEffect(() => {
        if (remaining === null || remaining <= 0) return;
        const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [expiresAt, remaining === null || remaining <= 0]);

    if (remaining === null) return null;
    const urgent = remaining <= 60;
    return (
        <span
            data-approval-countdown
            title={remaining > 0 ? `剩余有效时间 ${formatCountdown(remaining)}` : "审批已过期"}
            className={`inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-[11px] tabular-nums ${urgent ? "text-amber-500" : ""}`}
            style={{
                background: `color-mix(in srgb, ${theme.node.text} 4.5%, transparent)`,
                ...(urgent ? undefined : { color: theme.node.muted }),
            }}
        >
            <Clock className="size-3 shrink-0" aria-hidden="true" />
            <span>{formatCountdown(remaining)}</span>
        </span>
    );
}

/** 媒体付费阶段的费用上限徽章（兼容单张与批量免单 0 积分）。 */
export function CanvasApprovalFeeBadge({
    quote,
    quoteMissing,
}: {
    quote: CanvasApprovalCardModel["quote"];
    quoteMissing: boolean;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    if (!quote || quoteMissing) {
        return (
            <span className="inline-flex items-center rounded-full bg-red-500/10 px-2.5 py-0.5 text-[11px] font-medium text-red-500">
                费用上限：暂无法确认
            </span>
        );
    }
    const feeLimit = quote.chargeLimitMicrocredits ?? quote.amountMicrocredits;
    return (
        <span
            className="inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-semibold tabular-nums"
            style={{ background: `color-mix(in srgb, ${theme.node.text} 7%, transparent)`, color: theme.node.text }}
        >
            {quote.batch && feeLimit === 0
                ? "费用上限：本次免单（0 积分）"
                : `费用上限：本次最多 ${formatCredits(feeLimit)} 积分`}
            {quote.authorizedHoldLimitMicrocredits !== undefined && quote.authorizedHoldLimitMicrocredits > feeLimit
                ? ` · 冻结上限 ${formatCredits(quote.authorizedHoldLimitMicrocredits)} 积分`
                : ""}
        </span>
    );
}

/** 媒体批量提示与报价缺失告警区（单张正常报价直接由默认展开的调参区承载，避免重复堆叠）。 */
export function CanvasApprovalMediaSummary({
    quote,
    quoteMissing,
    batchHints,
}: {
    quote: CanvasApprovalCardModel["quote"];
    quoteMissing: boolean;
    batchHints: readonly string[];
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    if (quote && !quoteMissing && !batchHints.length) return null;
    return (
        <div className="space-y-1.5 px-0.5">
            {quote && !quoteMissing ? (
                <div className="flex flex-wrap items-center gap-1 text-[11px]" style={{ color: theme.node.muted }}>
                    {batchHints.map((hint) => (
                        <span key={hint} className="rounded-md px-1.5 py-0.5" style={{ background: `color-mix(in srgb, ${theme.node.text} 5.5%, transparent)` }}>
                            {hint}
                        </span>
                    ))}
                </div>
            ) : (
                <div className="space-y-0.5" role="status">
                    <p className="text-[12px] text-red-500">报价信息不完整，无法确认付费，请重新报价或暂不执行。</p>
                    {quote?.model ? <div className="text-[11px]" style={{ color: theme.node.muted }}>模型：{quote.model}</div> : null}
                </div>
            )}
        </div>
    );
}
