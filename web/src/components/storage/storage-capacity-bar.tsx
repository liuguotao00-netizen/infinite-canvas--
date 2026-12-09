"use client";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import { cn } from "@/lib/utils";

const LOW_REMAINING_RATIO = 0.05;

type StorageCapacityBarProps = {
    usedBytes: number;
    quotaBytes: number;
    grantedBytes?: number;
    unlimited?: boolean;
    overLimit?: boolean;
    readOnly?: boolean;
    readOnlyAt?: string;
    className?: string;
    variant?: "default" | "compact";
    loading?: boolean;
};

function capacityPercent(used: number, quota: number) {
    if (quota <= 0) return 0;
    return Math.min(100, (used / quota) * 100);
}

export function StorageCapacityBar({
    usedBytes,
    quotaBytes,
    grantedBytes = 0,
    unlimited = false,
    overLimit = false,
    readOnly = false,
    readOnlyAt,
    className,
    variant = "default",
    loading = false,
}: StorageCapacityBarProps) {
    const used = Math.max(0, Number(usedBytes) || 0);
    const quota = unlimited ? 0 : Math.max(0, Number(quotaBytes) || 0);
    const granted = Math.max(0, Number(grantedBytes) || 0);
    const hasQuota = quota > 0;
    const compact = variant === "compact";
    const percent = capacityPercent(used, quota);
    const remainingBytes = hasQuota ? Math.max(0, quota - used) : 0;
    const remainingRatio = hasQuota ? remainingBytes / quota : 1;
    const isCritical = hasQuota && (overLimit || remainingRatio <= LOW_REMAINING_RATIO || readOnly);
    const barHeight = compact ? 6 : 8;
    const labelClass = compact ? "text-xs" : "text-sm";
    const mutedClass = "text-stone-400 dark:text-stone-500";

    if (loading) {
        return (
            <div className={cn("flex w-full min-w-0 flex-col gap-1.5", className)} aria-hidden>
                <div className={cn("flex justify-between gap-2", labelClass)}>
                    <div className="h-3.5 w-16 animate-pulse rounded bg-stone-200/80 dark:bg-stone-800/60" />
                    <div className="h-3.5 w-14 animate-pulse rounded bg-stone-200/80 dark:bg-stone-800/60" />
                </div>
                <div className="flex items-center gap-2">
                    <div className="h-1.5 flex-1 animate-pulse rounded-full bg-stone-200/80 dark:bg-stone-800/60" />
                    <div className="h-3.5 w-16 animate-pulse rounded bg-stone-200/80 dark:bg-stone-800/60" />
                </div>
            </div>
        );
    }

    const usedLabel = formatStorageBytes(used);
    const totalLabel = hasQuota ? formatStorageBytes(quota) : "不限";
    const remainingLabel = hasQuota ? formatStorageBytes(remainingBytes) : "不限";
    const baseBytes = hasQuota ? Math.max(0, quota - granted) : 0;

    return (
        <div
            className={cn("flex w-full min-w-0 flex-col", compact ? "gap-1" : "gap-1.5", labelClass, className)}
            aria-label={hasQuota ? `已用 ${usedLabel}，共 ${totalLabel}，剩余 ${remainingLabel}` : `已用 ${usedLabel}，不限容量`}
        >
            <div className="flex items-baseline justify-between gap-2 tabular-nums">
                <span className="text-stone-800 dark:text-stone-200">
                    已用 <span className={cn("font-semibold", isCritical && "text-red-500")}>{usedLabel}</span>
                </span>
                <span className={cn("shrink-0", mutedClass)}>共 {totalLabel}</span>
            </div>
            {hasQuota && !compact ? (
                <div className={cn("flex flex-wrap gap-x-3 gap-y-0.5 text-[11px]", mutedClass)}>
                    <span>基础 {formatStorageBytes(baseBytes)}</span>
                    {granted > 0 ? <span>扩容 {formatStorageBytes(granted)}</span> : null}
                    {overLimit ? <span className="text-amber-600 dark:text-amber-400">已超额</span> : null}
                    {readOnly ? <span className="text-red-500">只读{readOnlyAt ? `（自 ${readOnlyAt.slice(0, 10)}）` : ""}</span> : null}
                </div>
            ) : null}
            <div className="flex items-center gap-2">
                <div
                    className="min-w-0 flex-1 overflow-hidden rounded-full bg-stone-200/90 dark:bg-stone-700/80"
                    style={{ height: barHeight }}
                    role="progressbar"
                    aria-valuenow={Math.round(percent)}
                    aria-valuemin={0}
                    aria-valuemax={100}
                >
                    <div
                        className={cn("h-full rounded-full transition-[width] duration-300", isCritical ? "bg-red-500" : "bg-blue-500")}
                        style={{ width: `${percent}%` }}
                    />
                </div>
                <span className={cn("shrink-0 tabular-nums", mutedClass)}>剩余 {remainingLabel}</span>
            </div>
        </div>
    );
}
