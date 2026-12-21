"use client";

import type { ReactNode } from "react";
import { ChevronDown } from "lucide-react";
import { Select, SelectContent, SelectItem, SelectTrigger } from "@/shared/ui/select";
import { cn } from "@/shared/lib/utils";

export type CompactOption = {
    value: string;
    label: string;
    disabled?: boolean;
};

type CompactOptionSelectProps = {
    value: string;
    options: CompactOption[];
    onChange: (value: string) => void;
    title?: string;
    label?: string;
    className?: string;
    disabled?: boolean;
};

/** 工作台底部紧凑参数下拉：显示“参数名 + 当前值”，点击弹出选项菜单。 */
export function CompactOptionSelect({ value, options, onChange, title, label, className, disabled = false }: CompactOptionSelectProps) {
    const safeOptions = options.filter((item) => item.value !== "");
    if (!safeOptions.length) return null;
    const selectedValue = safeOptions.some((item) => item.value === value) ? value : safeOptions[0].value;
    const selected = safeOptions.find((item) => item.value === selectedValue);
    return (
        <Select value={selectedValue} onValueChange={onChange} disabled={disabled}>
            <SelectTrigger
                title={title || label}
                hideChevron
                className={cn(
                    "!h-[54px] !w-auto !min-w-[68px] !flex-1 !flex-col !items-stretch !justify-center gap-1 !rounded-xl !border !border-zinc-200/80 !bg-zinc-50/80 !px-2.5 !py-1.5 !text-left !shadow-none hover:!border-zinc-300 hover:!bg-zinc-100 dark:!border-zinc-800 dark:!bg-zinc-900/70 dark:hover:!border-zinc-700 dark:hover:!bg-zinc-900",
                    className,
                )}
            >
                {label ? <span className="truncate text-[11px] leading-none text-zinc-500 dark:text-zinc-400">{label}</span> : null}
                <span className={cn("flex w-full min-w-0 items-center justify-between gap-1", label ? "text-[15px] font-medium" : "text-sm")}>
                    <span className="truncate">{selected?.label ?? selectedValue}</span>
                    <ChevronDown className="size-4 shrink-0 text-zinc-400 dark:text-zinc-500" aria-hidden="true" />
                </span>
            </SelectTrigger>
            <SelectContent
                position="popper"
                align="start"
                sideOffset={8}
                collisionPadding={12}
                className="!min-w-[168px] !rounded-xl !border !border-zinc-200/80 !bg-popover !p-1.5 !shadow-xl dark:!border-zinc-700"
            >
                {safeOptions.map((item) => (
                    <SelectItem
                        key={item.value}
                        value={item.value}
                        disabled={item.disabled}
                        className="!min-h-9 !rounded-lg !py-2 !pr-8 !pl-2.5 !text-[14px] transition-colors data-[state=checked]:!bg-zinc-100 dark:data-[state=checked]:!bg-zinc-800"
                    >
                        {item.label}
                    </SelectItem>
                ))}
            </SelectContent>
        </Select>
    );
}

export function CompactOptionBar({ children, className, columns = 5 }: { children: ReactNode; className?: string; columns?: 4 | 5 }) {
    const basisClass = columns === 4 ? "[&>*]:!basis-[calc(25%-6px)]" : "[&>*]:!basis-[calc(20%-6.4px)]";
    return <div className={cn("flex w-full min-w-0 flex-wrap items-center gap-2", basisClass, className)}>{children}</div>;
}
