import { Upload } from "lucide-react";
import type { ReactNode } from "react";

export type MediaUploadCount = { label: string; current: number; max: number };

/** 单个参考素材槽与首尾帧双槽共用等宽网格，彻底去除外层双层虚线套娃框。 */
export const UPLOAD_GROUP_CLASS = "grid grid-flow-col auto-cols-fr gap-2.5";

/** 已选帧直接展示预览；空槽为单层轻虚线框，本地上传与从素材选择保持独立键盘入口。 */
export function MediaUploadSlot({
    label,
    onUpload,
    onOpenAssets,
    hint,
    children,
}: {
    label: string;
    onUpload: () => void;
    onOpenAssets: () => void;
    hint?: string;
    children?: ReactNode;
}) {
    return (
        <div
            className={
                children
                    ? "group relative flex h-28 min-w-0 flex-col items-center justify-center overflow-hidden rounded-lg border border-zinc-200/90 bg-zinc-50 text-xs text-zinc-500 dark:border-white/[0.09] dark:bg-white/[0.03]"
                    : "group relative flex h-28 min-w-0 flex-col items-center justify-center gap-1.5 overflow-hidden rounded-lg border border-dashed border-zinc-200/90 bg-zinc-50/50 px-3 text-xs text-zinc-500 transition-colors hover:border-zinc-400 hover:bg-zinc-50 dark:border-white/[0.12] dark:bg-white/[0.025] dark:hover:border-white/25 dark:hover:bg-white/[0.05]"
            }
        >
            {children ?? (
                <>
                    <button
                        type="button"
                        className="flex cursor-pointer items-center gap-1.5 border-0 !bg-transparent p-0 text-xs font-medium !text-zinc-700 transition-colors after:absolute after:inset-0 hover:!text-zinc-950 dark:!text-zinc-200 dark:hover:!text-white"
                        onClick={onUpload}
                    >
                        <Upload className="size-3.5" />
                        <span>{label}</span>
                    </button>
                    <button
                        type="button"
                        onClick={onOpenAssets}
                        className="relative z-10 cursor-pointer border-0 !bg-transparent p-0 text-[11px] font-medium !text-zinc-400 transition-colors hover:!text-zinc-900 dark:!text-zinc-500 dark:hover:!text-zinc-200"
                    >
                        从素材库选择
                    </button>
                    {hint ? (
                        <span className="max-w-full truncate px-1 text-center text-[11px] text-zinc-400 dark:text-zinc-500">
                            {hint}
                        </span>
                    ) : null}
                </>
            )}
        </div>
    );
}

/** 生图和视频参考素材的上传区按当前模型展示可用额度。 */
export function MediaUploadZone({
    onUpload,
    onOpenAssets,
    counts,
}: {
    onUpload: () => void;
    onOpenAssets: () => void;
    counts: MediaUploadCount[];
}) {
    const hint = counts.length
        ? counts.map(({ label, current, max }) => `${label} ${current}/${max}`).join(" · ")
        : undefined;
    return (
        <div className={UPLOAD_GROUP_CLASS}>
            <MediaUploadSlot label="本地上传" onUpload={onUpload} onOpenAssets={onOpenAssets} hint={hint} />
        </div>
    );
}
