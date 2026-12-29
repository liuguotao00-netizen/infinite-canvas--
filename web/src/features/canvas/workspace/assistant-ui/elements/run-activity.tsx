import type { ReactNode } from "react";
import { ChevronRightIcon } from "lucide-react";
import { cn } from "@/shared/lib/utils";
import {
  CollapsibleRoot as Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "./collapsible-root";
import { collapsePanel } from "./surfaces";

export type RunActivityStatus =
  | "running"
  | "requires-action"
  | "complete"
  | "cancelled"
  | "incomplete"
  | "error";

export type RunActivityEntry = {
  id: string;
  kind: "commentary" | "tool";
  label: string;
  content: ReactNode;
};

interface RunActivityProps {
  status: RunActivityStatus;
  statusLabel: string;
  /** Formatted from the caller's persisted run timing. */
  durationLabel?: ReactNode;
  entries: readonly RunActivityEntry[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Pending decisions and recovery controls remain outside the disclosure. */
  attention?: ReactNode;
  /** Final-answer content remains outside the disclosure. */
  children?: ReactNode;
  className?: string;
}

export function RunActivity({
  status,
  statusLabel,
  durationLabel,
  entries,
  open,
  onOpenChange,
  attention,
  children,
  className,
}: RunActivityProps) {
  const latestActivity =
    status === "running"
      ? entries.findLast((entry) => entry.label.trim())?.label
      : undefined;

  // Each changing text is its own element's only child, so page translation
  // (which swaps text nodes for <font>, leaving whitespace alone) never leaves
  // React a detached node to remove or update.
  const label = (withDuration: boolean) =>
    withDuration && durationLabel != null ? (
      <>
        <span>{statusLabel}</span> <span>{durationLabel}</span>
      </>
    ) : (
      <span>{statusLabel}</span>
    );

  const summary = (
    <span className="text-start tabular-nums">{label(true)}</span>
  );

  const statusDot =
    status === "running"
      ? "bg-foreground/70 animate-pulse"
      : status === "error"
        ? "bg-red-500"
        : status === "requires-action"
          ? "bg-amber-500"
          : undefined;

  return (
    <div
      data-slot="run-activity"
      data-status={status}
      className={cn("flex min-w-0 flex-col gap-2", className)}
    >
      {entries.length > 0 ? (
        <Collapsible open={open} onOpenChange={onOpenChange}>
          <CollapsibleTrigger
            aria-busy={status === "running"}
            className="group/trigger text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 flex max-w-full items-center gap-1.5 rounded-md py-0.5 text-[13px] outline-none focus-visible:ring-[3px]"
          >
            <ChevronRightIcon
              aria-hidden="true"
              className="size-3.5 shrink-0 opacity-70 transition-transform duration-200 group-data-open/trigger:rotate-90 group-data-panel-open/trigger:rotate-90 motion-reduce:transition-none"
            />
            {statusDot ? (
              <span aria-hidden="true" className={cn("size-1.5 shrink-0 rounded-full", statusDot)} />
            ) : null}
            {summary}
          </CollapsibleTrigger>
          <CollapsibleContent className={cn(collapsePanel, "peer")}>
            <ol className="border-foreground/12 ms-1.5 flex min-w-0 flex-col gap-2.5 border-s ps-3 pt-2 pb-0.5 text-[13px] wrap-anywhere">
              {entries.map((entry) => (
                <li key={entry.id} data-activity-kind={entry.kind} className="min-w-0">
                  {entry.content}
                </li>
              ))}
            </ol>
          </CollapsibleContent>
          {!open && latestActivity && (
            // The panel stays mounted during its exit animation.
            <p className="text-muted-foreground ps-5 text-sm wrap-anywhere peer-[:not([hidden])]:hidden">
              {latestActivity}
            </p>
          )}
        </Collapsible>
      ) : (
        <p className="text-muted-foreground py-1 text-sm">{summary}</p>
      )}
      {/* Announce the settled duration without announcing streaming timer ticks. */}
      <span role="status" aria-atomic="true" className="sr-only">
        {label(status !== "running")}
      </span>
      {attention}
      {children}
    </div>
  );
}
