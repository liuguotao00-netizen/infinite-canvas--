"use client";

import { Typography } from "antd";
import dayjs from "dayjs";

import { billingLogPresentation, creditLogTypeLabels, formatMicroCredits, type BillingLogProjection } from "@/shared/lib/credit-ledger";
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

/** 结构对齐影策 workspace-wallet-history-row（文案来自 credit-ledger） */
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
        : [entry.model, entry.scene, entry.note || entry.remark].filter(Boolean);
    const amount = ledgerAmount(entry);

    return (
        <article className="flex flex-wrap items-start justify-between gap-2 border-b border-zinc-200 py-3 dark:border-zinc-800">
            <div className="min-w-0 flex-1">
                <Typography.Text strong>{title}</Typography.Text>
                {descriptionParts.length > 0 ? (
                    <div className="mt-0.5 text-xs text-zinc-500 dark:text-zinc-400">{descriptionParts.join(" · ")}</div>
                ) : null}
            </div>
            <time className="shrink-0 text-xs text-zinc-500" dateTime={entry.createdAt}>
                {dayjs(entry.createdAt).format("YYYY-MM-DD HH:mm:ss")}
            </time>
            {!billing ? (
                <Typography.Text className="shrink-0 tabular-nums" type={amount.positive ? "success" : amount.negative ? "danger" : undefined}>
                    {amount.text}
                </Typography.Text>
            ) : null}
        </article>
    );
}
