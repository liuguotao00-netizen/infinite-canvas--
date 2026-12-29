import type { ComponentProps } from "react";
import { cn } from "@/shared/lib/utils";
import { mono, paper } from "./surfaces";
import { announced, pct } from "../utils/range";

const fmt = (n: number) => n.toLocaleString("en-US");

interface ContextSegment {
  label: string;
  tokens: number;
  tint: string;
}

export function ContextBreakdown({
  segments,
  tokens,
  limit,
  note,
  statusText,
  className,
  ...props
}: Omit<ComponentProps<"div">, "children" | "segments" | "limit"> & {
  segments: readonly ContextSegment[];
  tokens?: number;
  limit?: number;
  note?: string;
  statusText?: string;
}) {
  const hasTokens = typeof tokens === "number" && Number.isFinite(tokens) && tokens >= 0;
  const used = hasTokens ? tokens : 0;
  const hasLimit = typeof limit === "number" && Number.isFinite(limit) && limit > 0;
  const pressure = hasLimit ? used / limit : 0;
  const exceeded = hasLimit && used > limit ? used - limit : 0;
  const share = (value: number) => hasLimit ? Math.min(100, Math.max(0, pct(value, limit))) : 0;
  const visibleSegments = segments.filter((segment) => segment.tokens > 0);
  const noBreakdownText = statusText || (hasTokens && visibleSegments.length === 0 ? "分类暂不可用" : undefined);

  return (
    <div
      data-slot="context-breakdown"
      className={cn(
        paper,
        "flex w-full max-w-sm flex-col gap-3 rounded-2xl p-4",
        className,
      )}
      {...props}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <span className="text-[13.5px] font-medium">上下文用量</span>
        {hasTokens ? (
          <span
            className={cn(
              mono,
              "tabular-nums",
              pressure > 0.85
                ? "text-amber-600 dark:text-amber-400"
                : "text-muted-foreground",
            )}
          >
            {hasLimit ? `${fmt(used)} / ${fmt(limit)}` : fmt(used)}
          </span>
        ) : (
          <span className="text-muted-foreground text-[13px]">{statusText || "暂未获取用量"}</span>
        )}
      </div>

      {hasTokens && hasLimit ? (
        <div className="bg-foreground/[0.06] inset-ring-border flex h-2 w-full overflow-hidden rounded-full inset-ring forced-colors:border">
          {visibleSegments.length > 0 ? (
            visibleSegments.map((segment, index) => {
              const width = share(segment.tokens);
              if (announced(width) === 0) return null;
              return (
                <span
                  key={`${segment.label}-${index}`}
                  role="meter"
                  aria-label={`${segment.label}占输入预算比例`}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={announced(width)}
                  aria-valuetext={`${fmt(segment.tokens)} / ${fmt(limit)}`}
                  className={cn(
                    "h-full transition-[width] duration-500 ease-out forced-color-adjust-none motion-reduce:transition-none",
                    segment.tint,
                  )}
                  style={{ width: `${width}%` }}
                />
              );
            })
          ) : used > 0 && announced(share(used)) > 0 ? (
            <span
              role="meter"
              aria-label="总上下文占输入预算比例"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={announced(share(used))}
              aria-valuetext={`${fmt(used)} / ${fmt(limit)}`}
              className={cn(
                "h-full transition-[width] duration-500 ease-out forced-color-adjust-none motion-reduce:transition-none",
                pressure > 0.85 ? "bg-amber-500/75" : "bg-foreground/35",
              )}
              style={{ width: `${share(used)}%` }}
            />
          ) : null}
        </div>
      ) : null}

      {hasTokens && visibleSegments.length > 0 ? (
        <div className="flex flex-col gap-1.5">
          {visibleSegments.map((segment, index) => (
            <div key={`${segment.label}-${index}`} className="flex items-center gap-2">
              <span
                aria-hidden
                className={cn(
                  "size-2 shrink-0 rounded-full forced-color-adjust-none",
                  segment.tint,
                )}
              />
              <span className="text-foreground/70 min-w-0 flex-1 truncate text-[13px]">
                {segment.label}
              </span>
              <span className={cn(mono, "text-muted-foreground shrink-0 tabular-nums")}>
                {fmt(segment.tokens)}
              </span>
            </div>
          ))}
        </div>
      ) : null}

      {hasTokens && noBreakdownText ? (
        <div className="text-muted-foreground text-[13px]">{noBreakdownText}</div>
      ) : null}

      {hasTokens && hasLimit ? (
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-2">
            <span
              aria-hidden
              className="bg-foreground/[0.08] inset-ring-border size-2 shrink-0 rounded-full inset-ring forced-colors:border"
            />
            <span className="text-muted-foreground min-w-0 flex-1 truncate text-[13px]">
              剩余输入预算
            </span>
            <span className={cn(mono, "text-muted-foreground shrink-0 tabular-nums")}>
              {fmt(Math.max(0, limit - used))}
            </span>
          </div>
          {exceeded > 0 ? (
            <div className="text-amber-600 dark:text-amber-400 text-[13px]" role="status">
              已超出输入预算 {fmt(exceeded)}
            </div>
          ) : null}
        </div>
      ) : null}

      {note ? <div className="text-muted-foreground text-[12px] leading-4">{note}</div> : null}
    </div>
  );
}
