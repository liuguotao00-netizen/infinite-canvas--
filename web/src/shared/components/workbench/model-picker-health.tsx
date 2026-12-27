import { Tooltip } from "antd";

import { cn } from "@/shared/lib/utils";
import type { PublicCatalogModelTag, PublicModelAvailability } from "@/shared/types/model-contracts";

const TAG_COLOR_CLASS: Record<string, string> = {
    purple: "bg-purple-500/12 text-purple-600 dark:text-purple-300 border-purple-500/25",
    blue: "bg-blue-500/12 text-blue-600 dark:text-blue-300 border-blue-500/25",
    green: "bg-emerald-500/12 text-emerald-600 dark:text-emerald-300 border-emerald-500/25",
    gold: "bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/30",
    orange: "bg-orange-500/12 text-orange-600 dark:text-orange-300 border-orange-500/25",
    pink: "bg-pink-500/12 text-pink-600 dark:text-pink-300 border-pink-500/25",
};

function availabilityTone(rate: number) {
    if (rate >= 0.95) return "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400 border-emerald-500/25";
    if (rate >= 0.8) return "bg-amber-500/12 text-amber-700 dark:text-amber-300 border-amber-500/25";
    return "bg-rose-500/12 text-rose-600 dark:text-rose-400 border-rose-500/25";
}

function formatPercent(rate: number) {
    const pct = rate * 100;
    return pct >= 99.95 ? "100%" : `${pct.toFixed(1)}%`;
}

function availabilityTooltipText(availability: PublicModelAvailability): string {
    const recentTotal = availability.recentResults?.length ?? 0;
    const recentOk = (availability.recentResults || []).filter(Boolean).length;
    const recentPart = recentTotal > 0 ? `近 ${recentTotal} 次成功 ${recentOk}/${recentTotal}` : "近期暂无调用记录";
    if (availability.dataState === "ready" && typeof availability.rate24h === "number") {
        return `24h 可用率 ${formatPercent(availability.rate24h)}（${availability.sampleCount24h} 次样本）· ${recentPart}`;
    }
    if (availability.dataState === "insufficient") {
        return `24h 样本不足 10 次（当前 ${availability.sampleCount24h} 次）· ${recentPart}`;
    }
    return `24h 暂无调用样本 · ${recentPart}`;
}

/** 24h 可用率徽章（遵循 10 样本门槛：ready 显示百分比，insufficient/no_data 柔和弱化显示）。 */
export function ModelAvailabilityBadge({
    availability,
    compact = false,
}: {
    availability?: PublicModelAvailability;
    compact?: boolean;
}) {
    if (!availability) return null;
    if (availability.dataState === "ready" && typeof availability.rate24h === "number") {
        return (
            <Tooltip title={availabilityTooltipText(availability)}>
                <span
                    className={cn(
                        "inline-flex shrink-0 items-center rounded border px-1.5 py-0.5 text-[10px] font-medium tabular-nums leading-none",
                        availabilityTone(availability.rate24h),
                    )}
                >
                    {compact ? formatPercent(availability.rate24h) : `24h ${formatPercent(availability.rate24h)}`}
                </span>
            </Tooltip>
        );
    }
    if (!compact && availability.dataState === "insufficient") {
        return (
            <Tooltip title={availabilityTooltipText(availability)}>
                <span className="inline-flex shrink-0 items-center rounded border border-border/70 bg-muted/40 px-1.5 py-0.5 text-[10px] tabular-nums leading-none text-muted-foreground">
                    样本 {availability.sampleCount24h}
                </span>
            </Tooltip>
        );
    }
    return null;
}

/** 近 10 次调用成功/失败健康点条（从左到右时间演进，最右侧为最新一次调用）。 */
export function ModelHealthDots({
    availability,
    compact = false,
}: {
    availability?: PublicModelAvailability;
    compact?: boolean;
}) {
    if (!availability) return null;
    const recent = availability.recentResults || [];
    if (recent.length === 0 && compact) return null;
    const slots = 10;
    const padding = Math.max(0, slots - recent.length);

    return (
        <Tooltip title={availabilityTooltipText(availability)}>
            <span
                className="inline-flex shrink-0 items-center gap-[2px]"
                aria-label={availabilityTooltipText(availability)}
            >
                {Array.from({ length: padding }).map((_, index) => (
                    <span
                        key={`pad-${index}`}
                        className={cn(
                            "rounded-[1px] bg-muted-foreground/20",
                            compact ? "h-2 w-[3px]" : "h-2.5 w-1",
                        )}
                    />
                ))}
                {recent.map((ok, index) => (
                    <span
                        key={`res-${index}`}
                        className={cn(
                            "rounded-[1px]",
                            compact ? "h-2 w-[3px]" : "h-2.5 w-1",
                            ok ? "bg-emerald-500" : "bg-rose-500",
                        )}
                    />
                ))}
            </span>
        </Tooltip>
    );
}

/** 渠道模型标签列表（克制风格）。 */
export function ModelTagPills({ tags, max = 4 }: { tags?: PublicCatalogModelTag[]; max?: number }) {
    if (!tags?.length) return null;
    const visible = tags.filter((tag) => tag.text?.trim()).slice(0, max);
    if (!visible.length) return null;
    return (
        <span className="inline-flex flex-wrap items-center gap-1">
            {visible.map((tag, index) => (
                <span
                    key={tag.id || `${tag.text}-${index}`}
                    className={cn(
                        "inline-flex items-center rounded border px-1.5 py-0.5 text-[10px] font-medium leading-none",
                        TAG_COLOR_CLASS[tag.color] || TAG_COLOR_CLASS.blue,
                    )}
                >
                    {tag.text}
                </span>
            ))}
        </span>
    );
}
