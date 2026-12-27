/*
 * Adapted from https://r.assistant-ui.com/elements-tool-call.json
 * and https://r.assistant-ui.com/elements-surfaces.json (field).
 * MIT License
 * Copyright (c) 2026 AgentbaseAI Inc.
 *
 * Permission is hereby granted, free of charge, to any person obtaining a copy
 * of this software and associated documentation files (the "Software"), to deal
 * in the Software without restriction, including without limitation the rights
 * to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
 * copies of the Software, and to permit persons to whom the Software is
 * furnished to do so, subject to the following conditions:
 *
 * The above copyright notice and this permission notice shall be included in all
 * copies or substantial portions of the Software.
 *
 * THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
 * IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
 * FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
 * AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
 * LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
 * OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
 * SOFTWARE.
 */

import type { ReactNode } from "react";
import { CheckIcon, ChevronRightIcon, XIcon } from "lucide-react";
import { cn } from "@/shared/lib/utils";
import {
  CollapsibleRoot as Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "./collapsible-root";
import { collapsePanel, mono, ShimmerLabel } from "./surfaces";

const field = "bg-foreground/[0.04] forced-colors:border dark:bg-foreground/[0.06]";

interface ToolCallProps {
  icon?: ReactNode;
  label: string;
  activeLabel: string;
  query: string;
  request: string;
  result: string;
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

/** 受控工具披露面板。调用方仅传可公开文案，操作区与展开按钮互为兄弟。 */
export function ToolCall({
  icon, label, activeLabel, query, request, result, running, failed = false,
  neutral = false, statusLabel, open, onOpenChange, className, children,
}: ToolCallProps) {
  return (
    <Collapsible
      data-slot="tool-call"
      open={open}
      onOpenChange={onOpenChange}
      className={cn("w-full min-w-0", className)}
    >
      <CollapsibleTrigger className="group/tool text-muted-foreground hover:text-foreground/90 focus-visible:ring-foreground/40 flex w-full min-w-0 items-center gap-1.5 rounded-md py-0.5 text-[13px] outline-none focus-visible:ring-2 motion-safe:transition-colors">
        <ChevronRightIcon aria-hidden="true" className="size-3.5 shrink-0 opacity-60 duration-200 group-aria-expanded/tool:rotate-90 motion-safe:transition-transform motion-reduce:transition-none" />
        {icon ? (
          <span aria-hidden="true" className="inline-flex shrink-0 items-center opacity-75">
            {icon}
          </span>
        ) : null}
        <ShimmerLabel active={running} className="max-w-[46%] shrink-0 truncate text-start">
          {running ? activeLabel : label}
        </ShimmerLabel>
        {query && (
          <span className={cn(mono, "bg-foreground/[0.06] text-foreground/70 min-w-0 truncate rounded-md px-1.5 py-0.5")}>
            {query}
          </span>
        )}
        <span className="ms-auto flex min-w-0 max-w-[45%] shrink-0 items-center justify-end gap-1 text-xs">
          {statusLabel && <span className="truncate" title={statusLabel}>{statusLabel}</span>}
          {running ? null : failed ? (
            <XIcon role="img" aria-label="失败" className="size-3.5 shrink-0 text-red-500" />
          ) : neutral ? null : (
            <CheckIcon role="img" aria-label="成功" className="size-3.5 shrink-0 text-emerald-500" />
          )}
        </span>
      </CollapsibleTrigger>
      <CollapsibleContent className={cn(collapsePanel, "outline-none")}>
        <div className={cn(field, "mt-1.5 overflow-hidden rounded-xl text-xs leading-5 wrap-anywhere")}>
          <div className="px-3 pt-2 pb-1.5">
            <p className={cn(mono, "text-muted-foreground mb-0.5")}>请求</p>
            <p className="text-muted-foreground whitespace-pre-line">{request}</p>
          </div>
          <div className="bg-foreground/[0.06] mx-3 h-px" />
          <div className="px-3 pt-1.5 pb-2">
            <p className={cn(mono, "text-muted-foreground mb-0.5")}>结果</p>
            <p className="text-foreground/90 whitespace-pre-line">{result}</p>
            {children}
          </div>
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}
