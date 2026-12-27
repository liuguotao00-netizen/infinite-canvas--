import { Upload } from "lucide-react";
import type { ReactNode } from "react";
import { WorkbenchLinkButton } from "./workbench-link-button";

export type MediaUploadCount = { label: string; current: number; max: number };

/** 单个参考素材槽和首尾帧双槽共用虚线外框，按槽数等宽分列。 */
export const UPLOAD_GROUP_CLASS = "grid grid-flow-col auto-cols-fr gap-2 rounded-md border border-dashed border-zinc-300 p-2 dark:border-zinc-700";

/** 已选帧直接展示预览；空槽的本地上传与资产选择是两个独立的键盘入口。 */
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
        <div className="group relative flex h-32 min-w-0 flex-col items-center justify-center gap-1 overflow-hidden rounded-md border border-zinc-200 bg-zinc-50 text-xs text-zinc-500 dark:border-zinc-800 dark:bg-zinc-900">
            {children ?? (
                <>
                    <button
                        type="button"
                        className="flex cursor-pointer items-center gap-1 text-xs font-medium text-zinc-600 after:absolute after:inset-0 hover:text-zinc-900 dark:text-zinc-300 dark:hover:text-zinc-100"
                        onClick={onUpload}
                    >
                        <Upload className="size-3.5" />
                        {label}
                    </button>
                    <WorkbenchLinkButton className="relative z-10" onClick={onOpenAssets}>从资产选择</WorkbenchLinkButton>
                    {hint ? <span className="px-2 text-center text-[11px] dark:text-zinc-400">{hint}</span> : null}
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
    const hint = counts.length ? `支持 ${counts.map(({ label, current, max }) => `${label}(${current}/${max})`).join("、")}` : undefined;
    return (
        <div className={UPLOAD_GROUP_CLASS}>
            <MediaUploadSlot label="本地上传" onUpload={onUpload} onOpenAssets={onOpenAssets} hint={hint} />
        </div>
    );
}
