import type { ReactNode } from "react";
import { cn } from "@/shared/lib/utils";

type SecurityRowProps = {
    icon?: ReactNode;
    label: string;
    value: string;
    badge?: ReactNode;
    metaRight?: ReactNode;
    monoValue?: boolean;
    actionLabel?: string;
    onAction?: () => void;
    danger?: boolean;
    disabled?: boolean;
};

/** 紧凑分组行风的账号安全配置项。 */
export function SecurityRow({
    icon,
    label,
    value,
    badge,
    metaRight,
    monoValue,
    actionLabel,
    onAction,
    danger,
    disabled,
}: SecurityRowProps) {
    return (
        <div className="flex items-center justify-between gap-4 px-4 py-3">
            <div className="flex min-w-0 flex-1 items-center gap-3">
                {icon ? (
                    <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-white text-zinc-500 ring-1 ring-zinc-200/80 dark:bg-zinc-900 dark:text-zinc-400 dark:ring-zinc-800">
                        {icon}
                    </div>
                ) : null}
                <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                        <span className="text-[13.5px] font-medium text-zinc-900 dark:text-zinc-100">{label}</span>
                        {badge}
                    </div>
                    <div className={cn("mt-0.5 truncate text-xs text-zinc-500 dark:text-zinc-400", monoValue && "font-mono")}>
                        {value}
                    </div>
                </div>
            </div>
            {metaRight ? <div className="shrink-0">{metaRight}</div> : null}
            {actionLabel && onAction ? (
                <button
                    type="button"
                    disabled={disabled}
                    onClick={onAction}
                    className={cn(
                        "shrink-0 cursor-pointer !bg-transparent px-1 py-0.5 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-40",
                        danger
                            ? "!text-red-500 hover:!text-red-600 dark:!text-red-400 dark:hover:!text-red-300"
                            : "!text-zinc-600 hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                    )}
                >
                    {actionLabel}
                </button>
            ) : null}
        </div>
    );
}
