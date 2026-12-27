import { Button } from "antd";

import { formatStorageBytes } from "@/shared/lib/storage-format";
import { StorageCapacityBar } from "@/shared/components/storage-capacity-bar";
import { useUserStorageUsage } from "@/shared/hooks/use-user-storage-usage";
import { cn } from "@/shared/lib/utils";
import { formatCurrencyFen } from "@/shared/lib/currency";
import { storageGrantActive, storageGrantSourceLabel, type UserStorageGrant } from "@/features/account/services/api/storage";

export function StorageGrantSummary({ usage, loading, grants }: { usage: ReturnType<typeof useUserStorageUsage>["usage"]; loading: boolean; grants: UserStorageGrant[] }) {
    const active = grants.filter((grant) => storageGrantActive(grant));
    const shown = active.slice(0, 4);
    return (
        <div className="rounded-xl border border-zinc-200 bg-white px-5 py-4 dark:border-zinc-800 dark:bg-zinc-950">
            <StorageCapacityBar
                loading={loading}
                usedBytes={usage?.bytes ?? 0}
                quotaBytes={usage?.quotaBytes ?? 0}
                grantedBytes={usage?.grantedBytes ?? 0}
                unlimited={usage?.unlimited}
                overLimit={usage?.overLimit}
                readOnly={usage?.readOnly}
                readOnlyAt={usage?.readOnlyAt}
            />
            {shown.length ? (
                <ul className="mt-3 mb-0 space-y-1 text-xs text-zinc-600 dark:text-zinc-300" aria-label="生效中的扩容">
                    {shown.map((grant) => (
                        <li key={grant.id}>
                            +{formatStorageBytes(grant.bytes)} · {grant.expiresAt ? `${formatGrantDate(grant.expiresAt)} 到期` : "永久"} · {storageGrantSourceLabel(grant)}
                        </li>
                    ))}
                    {active.length > 4 ? <li>另有 {active.length - 4} 条生效扩容</li> : null}
                </ul>
            ) : (
                <p className="mt-3 mb-0 text-xs text-zinc-400">暂无生效中的扩容</p>
            )}
        </div>
    );
}

function formatGrantDate(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

type GridItem = {
    id: string;
    name: string;
    amountFen: number;
    currency?: string;
    marketingText?: string;
    canPurchase?: boolean;
    buyDisabled?: boolean;
    detail: React.ReactNode;
    footer: string;
    onBuy: () => void;
};

export function PackageGrid({ compact, empty, emptyText = "暂无可用商品", buyingId, items }: { compact: boolean; empty: boolean; emptyText?: string; buyingId: string | null; items: GridItem[] }) {
    if (empty) {
        return <div className="rounded-xl border border-zinc-200 bg-white px-5 py-10 text-center text-sm text-zinc-500 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-400">{emptyText}</div>;
    }
    return (
        <div className={cn("grid grid-cols-1 gap-4 sm:grid-cols-2", compact ? "lg:grid-cols-2" : "lg:grid-cols-4")}>
            {items.map((pkg) => {
                return (
                    <article key={pkg.id} className="relative flex h-full flex-col rounded-xl border border-zinc-200 bg-white p-5 dark:border-zinc-800 dark:bg-zinc-950">
                        <h2 className="m-0 text-base font-semibold text-zinc-950 dark:text-zinc-100">{pkg.name}</h2>
                        <div className="mt-4 flex items-baseline gap-2">
                            <span className="text-2xl font-semibold tabular-nums tracking-tight text-zinc-950 dark:text-zinc-100">{formatCurrencyFen(pkg.amountFen, pkg.currency)}</span>
                        </div>
                        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-zinc-700 dark:text-zinc-300">{pkg.detail}</div>
                        {pkg.marketingText ? <p className="mt-3 mb-0 flex-1 whitespace-pre-wrap text-xs leading-5 text-zinc-500 dark:text-zinc-400">{pkg.marketingText}</p> : <div className="flex-1" />}
                        <p className="mt-3 mb-0 text-xs text-zinc-400 dark:text-zinc-500">{pkg.footer}</p>
                        <Button
                            type="primary"
                            block
                            className="mt-4"
                            loading={buyingId === pkg.id}
                            disabled={pkg.canPurchase === false || !!pkg.buyDisabled || (buyingId !== null && buyingId !== pkg.id)}
                            onClick={pkg.onBuy}
                        >
                            {pkg.canPurchase === false ? "不可购买" : pkg.buyDisabled ? "不可用该支付方式" : "购买"}
                        </Button>
                    </article>
                );
            })}
        </div>
    );
}
