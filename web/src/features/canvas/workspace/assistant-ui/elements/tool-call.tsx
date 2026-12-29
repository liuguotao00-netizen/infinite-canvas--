import type { ReactNode } from "react";
import { CheckIcon, ChevronRightIcon, XIcon } from "lucide-react";
import { cn } from "@/shared/lib/utils";
import {
  CollapsibleRoot as Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "./collapsible-root";
import { collapsePanel, ShimmerLabel } from "./surfaces";

export type ToolCallDetailRow = {
  label: string;
  value: string;
  muted?: boolean;
};

interface ToolCallProps {
  icon?: ReactNode;
  label: string;
  activeLabel: string;
  /** 保留可选签名兼容调用方，顶栏不再渲染工具名后的冗余参数胶囊。 */
  query?: string;
  request?: string;
  result?: string;
  /** 结构化键值明细行（优先渲染，替代旧版大黑框「请求 / 结果」两段式）。 */
  details?: readonly ToolCallDetailRow[];
  running: boolean;
  failed?: boolean;
  /** 中性回执不显示默认的完成对勾。 */
  neutral?: boolean;
  statusLabel?: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  className?: string;
  children?: ReactNode;
}

/** 受控工具披露面板（Timeline 细竖线极简流）：去大黑框与工具名后缀胶囊，展开仅呈现克制键值行。 */
export function ToolCall({
  icon, label, activeLabel, request, result, details, running, failed = false,
  neutral = false, statusLabel, open, onOpenChange, className, children,
}: ToolCallProps) {
  const rows: ToolCallDetailRow[] = details?.length
    ? [...details]
    : [
        ...(request ? [{ label: "请求", value: request, muted: true }] : []),
        ...(result ? [{ label: "结果", value: result }] : []),
      ];

  return (
    <Collapsible
      data-slot="tool-call"
      open={open}
      onOpenChange={onOpenChange}
      className={cn("w-full min-w-0", className)}
    >
      <CollapsibleTrigger className="group/tool text-muted-foreground hover:text-foreground/90 focus-visible:ring-foreground/40 flex w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-md py-1 text-[12.5px] outline-none focus-visible:ring-2 motion-safe:transition-colors">
        <ChevronRightIcon aria-hidden="true" className="size-3.5 shrink-0 opacity-55 duration-200 group-aria-expanded/tool:rotate-90 motion-safe:transition-transform motion-reduce:transition-none" />
        {icon ? (
          <span aria-hidden="true" className="inline-flex shrink-0 items-center opacity-70">
            {icon}
          </span>
        ) : null}
        <ShimmerLabel active={running} className="min-w-0 truncate text-start font-medium text-foreground/90">
          {running ? activeLabel : label}
        </ShimmerLabel>
        <span className="ms-auto flex min-w-0 max-w-[45%] shrink-0 items-center justify-end gap-1 text-[11.5px]">
          {statusLabel && <span className="truncate opacity-75" title={statusLabel}>{statusLabel}</span>}
          {running ? null : failed ? (
            <XIcon role="img" aria-label="失败" className="size-3.5 shrink-0 text-red-500" />
          ) : neutral ? null : (
            <CheckIcon role="img" aria-label="成功" className="size-3.5 shrink-0 text-emerald-500" />
          )}
        </span>
      </CollapsibleTrigger>
      <CollapsibleContent className={cn(collapsePanel, "outline-none")}>
        <div className="ms-[11px] mt-0.5 mb-1.5 space-y-1 border-s border-foreground/[0.12] ps-3.5 py-0.5 text-xs leading-5 wrap-anywhere">
          {rows.map((row, index) => (
            <div key={`${row.label}-${index}`} className="grid grid-cols-[56px_minmax(0,1fr)] items-baseline gap-2.5">
              <span className="text-[11.5px] text-muted-foreground/75">{row.label}</span>
              <span className={cn("whitespace-pre-line", row.muted ? "text-muted-foreground" : "text-foreground/90")}>
                {row.value}
              </span>
            </div>
          ))}
          {children}
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}
