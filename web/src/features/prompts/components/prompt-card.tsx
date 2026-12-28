import { Copy } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { Tooltip } from "antd";

import type { Prompt } from "@/shared/api/prompts";
import { cn } from "@/shared/lib/utils";

/** 提示词卡片：全铺 4:3 封面（懒加载 + 防外链破图），悬停右上角显现操作，已收藏时常驻显示。 */
export function PromptCard({
    item,
    favorite = false,
    onOpen,
    onCopy,
    actionLabel = "复制提示词",
    actionIcon = <Copy className="size-3.5" />,
    extraAction,
}: {
    item: Prompt;
    favorite?: boolean;
    onOpen: () => void;
    onCopy: () => void;
    actionLabel?: string;
    actionIcon?: ReactNode;
    actionType?: "text" | "primary";
    extraAction?: ReactNode;
}) {
    const [imgLoaded, setImgLoaded] = useState(false);
    const [imgFailed, setImgFailed] = useState(false);

    useEffect(() => {
        setImgLoaded(false);
        setImgFailed(false);
    }, [item.coverUrl]);

    const showCover = Boolean(item.coverUrl && !imgFailed);

    return (
        <article className="group/card relative overflow-hidden rounded-xl border border-zinc-200/80 bg-zinc-100 transition-colors hover:border-zinc-300 dark:border-zinc-800 dark:bg-zinc-900 dark:hover:border-zinc-700">
            {/* 右上角操作区：默认悬停显现，已收藏时常驻显现 */}
            <div
                className={cn(
                    "absolute right-2 top-2 z-20 flex items-center gap-1.5 transition-opacity duration-150",
                    favorite
                        ? "opacity-100"
                        : "opacity-0 group-hover/card:opacity-100 group-focus-within/card:opacity-100",
                )}
                onClick={(event) => event.stopPropagation()}
            >
                <Tooltip title={actionLabel}>
                    <button
                        type="button"
                        aria-label={actionLabel}
                        className={cn(
                            "grid size-7 cursor-pointer place-items-center rounded-lg border border-black/10 !bg-white/90 !text-zinc-700 shadow-sm backdrop-blur transition-all hover:!bg-white dark:border-white/15 dark:!bg-zinc-900/90 dark:!text-zinc-200 dark:hover:!bg-zinc-800",
                            favorite &&
                                "opacity-0 group-hover/card:opacity-100 group-focus-within/card:opacity-100",
                        )}
                        onClick={onCopy}
                    >
                        {actionIcon}
                    </button>
                </Tooltip>
                {extraAction}
            </div>

            <div
                role="button"
                tabIndex={0}
                className="relative aspect-[4/3] w-full cursor-pointer overflow-hidden text-left"
                onClick={onOpen}
                onKeyDown={(event) => {
                    if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        onOpen();
                    }
                }}
            >
                <div className="absolute inset-0 h-full w-full">
                    {showCover ? (
                        <>
                            {!imgLoaded ? (
                                <div className="absolute inset-0 animate-pulse bg-zinc-200/70 dark:bg-zinc-800/70" aria-hidden />
                            ) : null}
                            <img
                                src={item.coverUrl}
                                alt={item.title}
                                loading="lazy"
                                decoding="async"
                                referrerPolicy="no-referrer"
                                className={cn(
                                    "h-full w-full object-cover transition-opacity duration-200",
                                    imgLoaded ? "opacity-100" : "opacity-0",
                                )}
                                onLoad={() => setImgLoaded(true)}
                                onError={() => setImgFailed(true)}
                            />
                        </>
                    ) : (
                        <div className="flex h-full items-center justify-center p-4 text-center text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                            <span className="line-clamp-5">{item.prompt}</span>
                        </div>
                    )}
                </div>

                {/* 悬停底部黑色渐变浮层：仅展示干净单行标题 */}
                <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/75 via-black/30 to-transparent px-3 pb-2.5 pt-8 opacity-0 transition-opacity duration-150 group-hover/card:opacity-100 group-focus-within/card:opacity-100">
                    <div className="truncate text-[13px] font-medium text-white">{item.title}</div>
                </div>
            </div>
        </article>
    );
}
