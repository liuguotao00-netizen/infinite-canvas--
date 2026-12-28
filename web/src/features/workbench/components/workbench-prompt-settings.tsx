import type { ReactNode } from "react";

import { cn } from "@/shared/lib/utils";

type WorkbenchPromptSettingOption = {
    value: string;
    label: string;
};

/** 提示词框下方：左侧标签 + 右侧柔和浅灰/白胶囊分段切换。 */
export function WorkbenchPromptSettingRow({
    label,
    value,
    options,
    onChange,
    className,
}: {
    label: string;
    value: string;
    options: WorkbenchPromptSettingOption[];
    onChange: (value: string) => void;
    className?: string;
}) {
    if (!options.length) return null;
    return (
        <div className={cn("flex items-center justify-between gap-3", className)}>
            <span className="shrink-0 text-xs text-zinc-500 dark:text-zinc-400">{label}</span>
            <div className="inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-lg bg-zinc-100/90 p-0.5 dark:bg-zinc-900">
                {options.map((item) => {
                    const active = item.value === value;
                    return (
                        <button
                            key={item.value}
                            type="button"
                            className={cn(
                                "h-7 shrink-0 cursor-pointer whitespace-nowrap rounded-md border-0 px-2.5 text-xs font-medium transition-all",
                                active
                                    ? "!bg-white !text-zinc-950 shadow-2xs dark:!bg-zinc-800 dark:!text-white"
                                    : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                            )}
                            onClick={() => onChange(item.value)}
                        >
                            {item.label}
                        </button>
                    );
                })}
            </div>
        </div>
    );
}

export function WorkbenchPromptSettingsPanel({ children, className }: { children: ReactNode; className?: string }) {
    if (!children) return null;
    return <div className={cn("space-y-2.5", className)}>{children}</div>;
}
