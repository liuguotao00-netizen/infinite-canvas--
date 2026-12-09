"use client";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import { cn } from "@/lib/utils";

const LOW_REMAINING_RATIO = 0.05;

type StorageCapacityBarProps = {
    usedBytes: number;
    quotaBytes: number;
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
    className,
    variant = "default",
    loading = false,
}: StorageCapacityBarProps) {
    const used = Math.max(0, Number(usedBytes) || 0);
    const quota = Math.max(0, Number(quotaBytes) || 0);
    const hasQuota = quota > 0;
    const compact = variant === "compact";
    const percent = capacityPercent(used, quota);
    const remainingBytes = hasQuota ? Math.max(0, quota - used) : 0;
    const remainingRatio = hasQuota ? remainingBytes / quota : 1;
    const isCritical = hasQuota && remainingRatio <= LOW_REMAINING_RATIO;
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
                        style={{ width: `${hasQuota ? percent : 0}%` }}
                    />
                </div>
                <span className={cn("shrink-0 tabular-nums", mutedClass, isCritical && "!text-red-500")}>
                    剩余 {remainingLabel}
                </span>
            </div>
        </div>
    );
}