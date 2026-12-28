import type { ReactNode } from "react";
import { ChevronDown } from "lucide-react";
import { Select, SelectContent, SelectItem, SelectTrigger } from "@/shared/components/ui/select";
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
    /** 左侧前缀文字；与 labelIcon 二选一 */
    label?: string;
    labelIcon?: ReactNode;
    className?: string;
    disabled?: boolean;
};

/** 工作台底部紧凑参数下拉：单行「图标/标签 + 当前值 + 箭头」。 */
export function CompactOptionSelect({ value, options, onChange, title, label, labelIcon, className, disabled = false }: CompactOptionSelectProps) {
    const safeOptions = options.filter((item) => item.value !== "");
    if (!safeOptions.length) return null;
    const selectedValue = safeOptions.some((item) => item.value === value) ? value : safeOptions[0].value;
    const selected = safeOptions.find((item) => item.value === selectedValue);
    const paramName = title || label || "参数";
    const triggerTitle = `${paramName}：${selected?.label ?? selectedValue}`;
    const displayValue = selected?.label ?? selectedValue;
    return (
        <div className="min-w-0 w-full">
            <Select value={selectedValue} onValueChange={onChange} disabled={disabled}>
                <SelectTrigger
                    title={triggerTitle}
                    aria-label={labelIcon && !label ? triggerTitle : undefined}
                    hideChevron
                    className={cn(
                        "!flex !h-9 !w-full !min-w-0 !flex-row !items-center !justify-between !gap-1 !rounded-lg !border !border-zinc-200/90 !bg-white !px-2.5 !py-0 !text-left !whitespace-nowrap !shadow-none hover:!border-zinc-300 hover:!bg-zinc-50 dark:!border-white/[0.09] dark:!bg-white/[0.04] dark:hover:!border-white/20 dark:hover:!bg-white/[0.08]",
                        className,
                    )}
                >
                    <span className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
                        {labelIcon ? <span className="shrink-0 text-zinc-500 dark:text-zinc-400">{labelIcon}</span> : null}
                        {!labelIcon && label ? (
                            <span className="shrink-0 text-[11px] leading-none text-zinc-500 dark:text-zinc-400">{label}</span>
                        ) : null}
                        <span className="min-w-0 truncate text-[13px] font-medium leading-none">{displayValue}</span>
                    </span>
                    <ChevronDown className="size-3.5 shrink-0 opacity-60" aria-hidden="true" />
                </SelectTrigger>
                <SelectContent
                    position="popper"
                    align="start"
                    sideOffset={8}
                    collisionPadding={12}
                    className="!min-w-[168px] !rounded-md !border !border-zinc-200/80 !bg-popover !p-1.5 !shadow-xl dark:!border-zinc-700"
                >
                    {safeOptions.map((item) => (
                        <SelectItem
                            key={item.value}
                            value={item.value}
                            disabled={item.disabled}
                            className="!min-h-9 !rounded-md !py-2 !pr-8 !pl-2.5 !text-[14px] transition-colors data-[state=checked]:!bg-zinc-100 dark:data-[state=checked]:!bg-zinc-800"
                        >
                            {item.label}
                        </SelectItem>
                    ))}
                </SelectContent>
            </Select>
        </div>
    );
}

export function CompactOptionBar({
    children,
    className,
    columns = 5,
    equalWidth = false,
}: {
    children: ReactNode;
    className?: string;
    columns?: 4 | 5;
    equalWidth?: boolean;
}) {
    if (equalWidth) {
        return (
            <div className={cn("flex w-full min-w-0 flex-nowrap items-stretch gap-2 [&>*]:min-w-0 [&>*]:flex-1", className)}>{children}</div>
        );
    }
    const basisClass = columns === 4 ? "[&>*]:!basis-[calc(25%-6px)]" : "[&>*]:!basis-[calc(20%-6.4px)]";
    return <div className={cn("flex w-full min-w-0 flex-wrap items-center gap-2", basisClass, className)}>{children}</div>;
}