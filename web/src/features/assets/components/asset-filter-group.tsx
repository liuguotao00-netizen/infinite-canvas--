import type { ReactNode } from "react";
import { cn } from "@/shared/lib/utils";

/** 侧栏单个筛选分组：柔和浅灰选中态 + 右侧等宽计数 + 可选悬停操作（如文件夹重命名/删除）。 */
export function AssetFilterGroup({
    title,
    headerAction,
    options,
    value,
    counts,
    onChange,
    multi = false,
    selectedValues = [],
    onToggleMulti,
    renderItemAction,
}: {
    title?: string;
    headerAction?: ReactNode;
    options: Array<{ label: string; value: string }>;
    value?: string;
    counts?: Map<string, number>;
    onChange?: (value: string) => void;
    multi?: boolean;
    selectedValues?: string[];
    onToggleMulti?: (value: string) => void;
    renderItemAction?: (option: { label: string; value: string }) => ReactNode;
}) {
    return (
        <div className="flex flex-col gap-1">
            {title ? (
                <div className="mb-1 flex items-center justify-between px-2.5">
                    <span className="text-[11px] font-medium tracking-wide text-zinc-400 dark:text-zinc-500">
                        {title}
                    </span>
                    {headerAction}
                </div>
            ) : null}
            <div className="flex flex-wrap gap-1 lg:flex-col lg:flex-nowrap lg:gap-0.5">
                {options.map((option) => {
                    const active = multi
                        ? option.value === ""
                            ? selectedValues.length === 0
                            : selectedValues.includes(option.value)
                        : value === option.value;
                    const itemAction = renderItemAction?.(option);
                    return (
                        <div key={option.value || "__all__"} className="group/filter relative flex items-center">
                            <button
                                type="button"
                                aria-pressed={active}
                                className={cn(
                                    "flex h-8 w-auto flex-1 cursor-pointer items-center justify-between gap-2 rounded-lg border-0 px-2.5 text-[13px] transition-colors lg:w-full",
                                    itemAction && "pr-8",
                                    active
                                        ? "!bg-zinc-100 font-medium !text-zinc-900 dark:!bg-zinc-800/80 dark:!text-zinc-50"
                                        : "!bg-transparent !text-zinc-600 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!bg-zinc-800/50 dark:hover:!text-zinc-100",
                                )}
                                onClick={() => (multi ? onToggleMulti?.(option.value) : onChange?.(option.value))}
                            >
                                <span className="min-w-0 truncate text-left">{option.label}</span>
                                {counts ? (
                                    <span
                                        className={cn(
                                            "shrink-0 text-[11px] tabular-nums",
                                            active
                                                ? "text-zinc-500 dark:text-zinc-400"
                                                : "text-zinc-400 dark:text-zinc-500",
                                        )}
                                    >
                                        {counts.get(option.value) ?? 0}
                                    </span>
                                ) : null}
                            </button>
                            {itemAction ? (
                                <div className="absolute right-1.5 top-1/2 -translate-y-1/2 opacity-0 transition-opacity group-hover/filter:opacity-100 focus-within:opacity-100">
                                    {itemAction}
                                </div>
                            ) : null}
                        </div>
                    );
                })}
            </div>
        </div>
    );
}
