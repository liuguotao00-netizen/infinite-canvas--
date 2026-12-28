import { ArrowLeft, ArrowRight, Music2, Trash2 } from "lucide-react";
import { Button } from "antd";
import { ResourceAudio, ResourceImage, ResourceVideo } from "@/shared/components/media/resource-media";
import { MediaUploadSlot, UPLOAD_GROUP_CLASS } from "@/features/workbench/components/media-upload-zone";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { AssetPickerTarget } from "@/features/workbench/services/generation-history/video-workbench-types";
import { GENERIC_REFERENCE_LIMITS } from "@/features/workbench/services/generation-history/video-history";

/** 视频工作台表单控件：首尾帧双槽与参考素材条。 */
export function FrameReferenceStrip({
    firstFrame,
    lastFrame,
    onUploadFrame,
    onOpenAssetPicker,
    onRemoveFrame,
}: {
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    onUploadFrame: (slot: "first" | "last") => void;
    onOpenAssetPicker: (target?: AssetPickerTarget) => void;
    onRemoveFrame: (slot: "first" | "last") => void;
}) {
    const frames = [
        { slot: "first", target: "firstFrame", label: "首帧", reference: firstFrame },
        { slot: "last", target: "lastFrame", label: "尾帧", reference: lastFrame },
    ] as const;

    return (
        <div className={UPLOAD_GROUP_CLASS}>
            {frames.map(({ slot, target, label, reference }) => (
                <MediaUploadSlot
                    key={slot}
                    label={`上传${label}`}
                    onUpload={() => onUploadFrame(slot)}
                    onOpenAssets={() => onOpenAssetPicker(target)}
                >
                    {reference ? (
                        <>
                            <ResourceImage
                                storageKey={reference.storageKey}
                                src={reference.dataUrl}
                                alt={reference.name}
                                className="size-full object-cover"
                            />
                            <span className="absolute left-1.5 top-1.5 rounded-md bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs">
                                {label}
                            </span>
                            <span className="absolute inset-x-1.5 bottom-1.5 truncate rounded-md bg-black/60 px-1.5 py-0.5 text-[10px] text-white backdrop-blur-xs">
                                {reference.name}
                            </span>
                            <button
                                type="button"
                                className="absolute right-1.5 top-1.5 flex size-6 cursor-pointer items-center justify-center rounded-md border-0 !bg-black/60 !text-white opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                                onClick={() => onRemoveFrame(slot)}
                                aria-label={`移除${label}`}
                            >
                                <Trash2 className="size-3.5" />
                            </button>
                        </>
                    ) : null}
                </MediaUploadSlot>
            ))}
        </div>
    );
}

export function ReferenceImageStrip({
    references,
    compact = false,
    maxCount = GENERIC_REFERENCE_LIMITS.images,
    onRemoveReference,
    onMoveReference,
}: {
    references: ReferenceImage[];
    compact?: boolean;
    maxCount?: number;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2 overscroll-x-contain dark:border-zinc-800 dark:bg-zinc-900/40 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div
                    key={item.id}
                    className={`${compact ? "size-12" : "size-20"} group relative shrink-0 overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-800`}
                >
                    <ResourceImage
                        storageKey={item.storageKey}
                        src={item.dataUrl}
                        alt={item.name}
                        className="size-full object-cover"
                    />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1 py-0.5 text-[10px] font-medium text-white">
                        {index + 1}
                    </span>
                    <ReferenceOrderButtons
                        index={index}
                        total={references.length}
                        onMove={(offset) => onMoveReference(index, offset)}
                    />
                    <button
                        type="button"
                        className="absolute right-1 top-1 hidden size-6 cursor-pointer items-center justify-center rounded-md border-0 !bg-black/60 !text-white group-hover:flex"
                        onClick={() => onRemoveReference(item.id)}
                        aria-label="移除参考图"
                    >
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? (
                <div className="flex min-w-full items-center justify-center text-xs text-zinc-400">
                    暂无参考图，最多 {maxCount} 张
                </div>
            ) : null}
        </div>
    );
}

export function ReferenceVideoStrip({
    references,
    compact = false,
    maxCount = GENERIC_REFERENCE_LIMITS.videos,
    onRemoveReference,
    onMoveReference,
}: {
    references: ReferenceVideo[];
    compact?: boolean;
    maxCount?: number;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2 overscroll-x-contain dark:border-zinc-800 dark:bg-zinc-900/40 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div
                    key={item.id}
                    className={`${compact ? "h-12 w-20" : "h-20 w-32"} group relative shrink-0 overflow-hidden rounded-lg border border-zinc-200 bg-black dark:border-zinc-800`}
                >
                    <ResourceVideo
                        storageKey={item.storageKey}
                        src={item.url}
                        className="size-full object-cover"
                        muted
                        preload="metadata"
                    />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1 py-0.5 text-[10px] font-medium text-white">
                        {index + 1}
                    </span>
                    <ReferenceOrderButtons
                        index={index}
                        total={references.length}
                        onMove={(offset) => onMoveReference(index, offset)}
                    />
                    <button
                        type="button"
                        className="absolute right-1 top-1 hidden size-6 cursor-pointer items-center justify-center rounded-md border-0 !bg-black/60 !text-white group-hover:flex"
                        onClick={() => onRemoveReference(item.id)}
                        aria-label="移除参考视频"
                    >
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? (
                <div className="flex min-w-full items-center justify-center text-xs text-zinc-400">
                    暂无参考视频，最多 {maxCount} 个
                </div>
            ) : null}
        </div>
    );
}

export function ReferenceAudioStrip({
    references,
    compact = false,
    maxCount = GENERIC_REFERENCE_LIMITS.audios,
    onRemoveReference,
    onMoveReference,
}: {
    references: ReferenceAudio[];
    compact?: boolean;
    maxCount?: number;
    onRemoveReference: (id: string) => void;
    onMoveReference: (index: number, offset: number) => void;
}) {
    return (
        <div
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2 overscroll-x-contain dark:border-zinc-800 dark:bg-zinc-900/40 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div
                    key={item.id}
                    className={`${compact ? "h-12 w-40" : "h-20 w-48"} group relative flex shrink-0 flex-col justify-center gap-2 rounded-lg border border-zinc-200 bg-white px-2.5 dark:border-zinc-800 dark:bg-zinc-900`}
                >
                    <div className="flex min-w-0 items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
                        <Music2 className="size-3.5 shrink-0" />
                        <span className="shrink-0 rounded bg-zinc-100 px-1 text-[10px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                            {index + 1}
                        </span>
                        <span className="truncate">{item.name}</span>
                    </div>
                    {!compact ? (
                        <ResourceAudio storageKey={item.storageKey} src={item.url} controls className="h-8 w-full" preload="metadata" />
                    ) : null}
                    <ReferenceOrderButtons
                        index={index}
                        total={references.length}
                        onMove={(offset) => onMoveReference(index, offset)}
                    />
                    <button
                        type="button"
                        className="absolute right-1 top-1 hidden size-6 cursor-pointer items-center justify-center rounded-md border-0 !bg-black/60 !text-white group-hover:flex"
                        onClick={() => onRemoveReference(item.id)}
                        aria-label="移除参考音频"
                    >
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? (
                <div className="flex min-w-full items-center justify-center text-center text-xs text-zinc-400">
                    暂无参考音频，最多 {maxCount} 个，mp3/wav，单个 15MB 内
                </div>
            ) : null}
        </div>
    );
}

function ReferenceOrderButtons({
    index,
    total,
    onMove,
}: {
    index: number;
    total: number;
    onMove: (offset: number) => void;
}) {
    if (total <= 1) return null;
    return (
        <div className="absolute inset-x-1 bottom-1 flex justify-between">
            <Button
                size="small"
                className="!h-5 !w-5 !min-w-5 !rounded-full !bg-white/85 !p-0 !shadow-sm"
                icon={<ArrowLeft className="size-3" />}
                disabled={index <= 0}
                onClick={() => onMove(-1)}
            />
            <Button
                size="small"
                className="!h-5 !w-5 !min-w-5 !rounded-full !bg-white/85 !p-0 !shadow-sm"
                icon={<ArrowRight className="size-3" />}
                disabled={index >= total - 1}
                onClick={() => onMove(1)}
            />
        </div>
    );
}
