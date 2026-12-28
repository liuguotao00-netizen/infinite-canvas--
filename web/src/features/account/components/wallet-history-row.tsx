import dayjs from "dayjs";

import { billingLogPresentation, creditLogTypeLabels, formatMicroCredits, type BillingLogProjection } from "@/shared/lib/credit-ledger";
import { cn } from "@/shared/lib/utils";
import type { WalletHistoryEntry } from "@/features/account/services/api/wallet";

type Props = {
    entry: WalletHistoryEntry;
};

function ledgerAmount(entry: WalletHistoryEntry) {
    const micro = entry.amountMicrocredits;
    if (typeof micro === "number" && Number.isFinite(micro)) {
        const text = formatMicroCredits(micro);
        return { text: micro > 0 ? `+${text}` : text, positive: micro > 0, negative: micro < 0 };
    }
    const amount = entry.amount ?? 0;
    return { text: `${amount > 0 ? "+" : ""}${amount}`, positive: amount > 0, negative: amount < 0 };
}

/** 账单流水单行展示：无外盒细横线文档流，时间与金额变动等宽右对齐。 */
export function WalletHistoryRow({ entry }: Props) {
    const billing = entry.type === "billing";
    const presentation = billing ? billingLogPresentation(entry as BillingLogProjection) : null;
    const title = billing
        ? presentation && presentation.summary
            ? `${presentation.title} · ${presentation.summary}`
            : presentation?.title || creditLogTypeLabels.billing
        : creditLogTypeLabels[entry.type] || entry.type;

    const descriptionParts = billing
        ? [presentation?.detail, entry.model, entry.note].filter(Boolean)
        : [entry.model, entry.scene, entry.note].filter(Boolean);
    const amount = ledgerAmount(entry);

    return (
        <article className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 transition-colors hover:bg-white/70 dark:hover:bg-zinc-900/70">
            <div className="min-w-0 flex-1">
                <div className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">{title}</div>
                {descriptionParts.length > 0 ? (
                    <div className="mt-0.5 truncate text-xs text-zinc-500 dark:text-zinc-400">
                        {descriptionParts.join(" · ")}
                    </div>
                ) : null}
            </div>
            <div className="flex shrink-0 items-center gap-5">
                <time className="w-[116px] text-right font-mono text-xs tabular-nums text-zinc-400 dark:text-zinc-500" dateTime={entry.createdAt}>
                    {dayjs(entry.createdAt).format("YYYY-MM-DD HH:mm")}
                </time>
                {!billing ? (
                    <span
                        className={cn(
                            "min-w-[80px] text-right font-mono text-sm font-medium tabular-nums",
                            amount.positive
                                ? "text-emerald-600 dark:text-emerald-400"
                                : amount.negative
                                  ? "text-zinc-950 dark:text-zinc-100"
                                  : "text-zinc-400",
                        )}
                    >
                        {amount.text}
                    </span>
                ) : null}
            </div>
        </article>
    );
}
