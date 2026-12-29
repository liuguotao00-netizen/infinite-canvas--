import { memo, type ComponentProps } from "react";
import { cn } from "@/shared/lib/utils";

/**
 * 高性能流式文本渲染原语：
 * - 单文本节点直接输出，避免逐词 `Intl.Segmenter` 分词与数千个带动画 `<span>` 造成的 DOM/布局爆炸；
 * - 流式态仅在末尾挂载一个极简光标节点，保持 O(1) DOM 体量与 60fps 流畅输出。
 */
export const StreamingText = memo(function StreamingText({
  text,
  streaming,
  className,
  ...props
}: Omit<ComponentProps<"p">, "children"> & {
  text: string;
  streaming: boolean;
}) {
  return (
    <p
      data-slot="streaming-text"
      className={cn(
        "min-h-[1.25rem] whitespace-pre-wrap break-words text-sm leading-relaxed text-pretty",
        className,
      )}
      {...props}
    >
      {text}
      {streaming && text.length > 0 && (
        <span
          aria-hidden
          className="-mb-0.5 ml-0.5 inline-block h-4 w-0.5 animate-pulse rounded-full bg-blue-500 dark:bg-blue-400"
        />
      )}
    </p>
  );
});
