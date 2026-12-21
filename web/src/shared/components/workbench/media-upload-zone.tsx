"use client";

import { Plus } from "lucide-react";
import { cn } from "@/shared/lib/utils";

export type MediaUploadCount = { label: string; current: number; max: number };

/** 工作台统一上传区：大卡片样式，支持资产选择和本地上传，替代零散按钮。 */
export function MediaUploadZone({
    onUpload,
    onOpenAssets,
    counts = [],
    hint,
    compact = false,
    className,
}: {
    onUpload: () => void;
    onOpenAssets?: () => void;
    counts?: MediaUploadCount[];
    hint?: string;
    compact?: boolean;
    className?: string;
}) {
    const supportText = hint || (counts.length ? `支持 ${counts.map((item) => `${item.label}(${item.current}/${item.max})`).join("、")}` : "");
    return (
        <div
            role="button"
            tabIndex={0}
            className={cn(
                "group flex cursor-pointer flex-col items-center justify-center rounded-xl border border-zinc-700 text-center transition hover:border-zinc-500 dark:border-zinc-700 dark:hover:border-zinc-500",
                compact ? "min-h-16 gap-0.5 px-3 py-2" : "min-h-28 gap-1.5 px-4 py-5",
                className,
            )}
            style={{ backgroundColor: "#141414" }}
            onClick={onUpload}
            onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    onUpload();
                }
            }}
        >
            <Plus className={compact ? "size-4 text-zinc-500" : "size-5 text-zinc-500"} />
            <div className={cn("text-zinc-700 dark:text-zinc-200", compact ? "text-xs" : "text-sm")}>
                从
                {onOpenAssets ? (
                    <button
                        type="button"
                        className="mx-1 font-medium hover:underline"
                        style={{ color: "#a78bfa" }}
                        onClick={(event) => {
                            event.stopPropagation();
                            onOpenAssets();
                        }}
                    >
                        资产
                    </button>
                ) : (
                    <span className="mx-1 text-zinc-500">资产</span>
                )}
                或
                <button
                    type="button"
                    className="ml-1 font-medium hover:underline"
                    style={{ color: "#a78bfa" }}
                    onClick={(event) => {
                        event.stopPropagation();
                        onUpload();
                    }}
                >
                    本地上传
                </button>
            </div>
            {supportText ? <div className="text-[11px] text-zinc-500 dark:text-zinc-400">{supportText}</div> : null}
        </div>
    );
}
