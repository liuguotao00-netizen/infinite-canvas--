import { type ComponentProps, useMemo } from "react";
import { cn } from "@/shared/lib/utils";
import { take } from "../utils/range";

interface Segment {
  text: string;
  mono?: boolean;
}

type StreamToken = {
  text: string;
  mono: boolean;
};

const wordSegmenter =
  typeof Intl !== "undefined" && "Segmenter" in Intl
    ? new Intl.Segmenter(undefined, { granularity: "word" })
    : null;

function tokenizeSegments(
  segments: readonly { text: string; mono?: boolean }[],
): StreamToken[] {
  return segments.flatMap((segment) => {
    const pieces = wordSegmenter
      ? Array.from(wordSegmenter.segment(segment.text), (part) => part.segment)
      : segment.text.match(/\s+|[^\s]+/g) || [];
    return pieces.map((text) => ({ text, mono: segment.mono ?? false }));
  });
}

/** 计算官方 StreamingText 的分词数量，供外部按可见词数控制流式展示。 */
export function countStreamingTokens(
  segments: readonly { text: string; mono?: boolean }[],
) {
  return tokenizeSegments(segments).length;
}

export function StreamingText({
  segments,
  count,
  streaming,
  className,
  ...props
}: Omit<
  ComponentProps<"p">,
  "children" | "segments" | "count" | "streaming"
> & {
  segments: Segment[];
  count: number;
  streaming: boolean;
}) {
  const words = useMemo(() => tokenizeSegments(segments), [segments]);
  const shown = take(words, count);

  return (
    <p
      data-slot="streaming-text"
      className={cn(
        "min-h-[8.5rem] max-w-sm whitespace-pre-wrap text-sm leading-relaxed text-pretty",
        className,
      )}
      {...props}
    >
      {shown.map(({ text, mono: isMono }, i) => {
        if (!text.trim()) return <span key={i}>{text}</span>;
        const fresh = streaming && shown.length - 1 - i < 2;
        return (
          <span
            key={i}
            className="fade-in animate-in fill-mode-both duration-500 motion-reduce:animate-none"
          >
            <span
              className={cn(
                "transition-colors duration-700 motion-reduce:transition-none",
                fresh && "text-blue-500 dark:text-blue-400",
                isMono &&
                  "bg-foreground/[0.06] rounded-md px-1.5 py-0.5 font-mono text-[0.85em]",
              )}
            >
              {text}
            </span>
          </span>
        );
      })}
      {streaming && shown.length > 0 && (
        <span
          aria-hidden
          className="-mb-0.5 ml-0.5 inline-block h-4 w-0.5 animate-pulse rounded-full bg-blue-500 dark:bg-blue-400"
        />
      )}
    </p>
  );
}
