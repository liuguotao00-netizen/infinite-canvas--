"use client";

import { ArrowLeft, ArrowRight, Music2, Trash2, Upload } from "lucide-react";
import type { ReactNode } from "react";
import { Button, Tag } from "antd";
import { ResourceAudio, ResourceImage, ResourceVideo } from "@/shared/components/media/resource-media";
import type { ReferenceImage } from "@/shared/types/image";
import type { ReferenceAudio, ReferenceVideo } from "@/shared/types/media";
import type { AssetPickerTarget } from "@/features/workbench/services/generation-history/video-workbench-types";
import { GENERIC_REFERENCE_LIMITS } from "@/features/workbench/services/generation-history/video-history";

/** 视频工作台表单控件：参考素材条与基础区块。 */
export function WorkbenchHeader() {
    return (
        <div className="flex items-center justify-between gap-3">
            <h1 className="text-2xl font-semibold text-zinc-950 dark:text-zinc-100">视频创作台</h1>
        </div>
    );
}

export function WorkbenchSection({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
    return (
        <section className="overflow-hidden rounded-lg border border-zinc-200 bg-background dark:border-zinc-800">
            <div className="flex items-center gap-2 px-3 py-2">
                <span className="text-sm font-medium">{title}</span>
                {typeof count === "number" ? <Tag className="m-0 text-xs">{count}</Tag> : null}
            </div>
            <div className="space-y-2 border-t border-zinc-200 p-3 dark:border-zinc-800">{children}</div>
        </section>
    );
}

export function FrameReferenceStrip({
    firstFrame,
    lastFrame,
    compact = false,
    onUploadFrame,
    onOpenAssetPicker,
    onRemoveFrame,
}: {
    firstFrame: ReferenceImage | null;
    lastFrame: ReferenceImage | null;
    compact?: boolean;
    onUploadFrame: (slot: "first" | "last") => void;
    onOpenAssetPicker?: (target?: AssetPickerTarget) => void;
    onRemoveFrame: (slot: "first" | "last") => void;
}) {
    return (
        <div className={`grid grid-cols-2 gap-2 rounded-lg border border-dashed border-zinc-300 p-2 dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24"}`}>
            <FrameReferenceSlot label="首帧" reference={firstFrame} compact={compact} onUpload={() => onUploadFrame("first")} onOpenAssets={onOpenAssetPicker ? () => onOpenAssetPicker("firstFrame") : undefined} onRemove={() => onRemoveFrame("first")} />
            <FrameReferenceSlot label="尾帧" reference={lastFrame} compact={compact} onUpload={() => onUploadFrame("last")} onOpenAssets={onOpenAssetPicker ? () => onOpenAssetPicker("lastFrame") : undefined} onRemove={() => onRemoveFrame("last")} />
        </div>
    );
}

function FrameReferenceSlot({
    label,
    reference,
    compact,
    onUpload,
    onOpenAssets,
    onRemove,
}: {
    label: string;
    reference: ReferenceImage | null;
    compact: boolean;
    onUpload: () => void;
    onOpenAssets?: () => void;
    onRemove: () => void;
}) {
    return (
        <div className={`group relative flex min-w-0 items-center justify-center overflow-hidden rounded-md border border-zinc-200 bg-zinc-50 text-xs text-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 ${compact ? "h-12" : "h-20"}`}>
            {reference ? (
                <>
                    <ResourceImage storageKey={reference.storageKey} src={reference.dataUrl} alt={reference.name} className="size-full object-cover" />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">{label}</span>
                    <span className="absolute inset-x-1 bottom-1 truncate rounded bg-black/60 px-1 py-0.5 text-[10px] text-white">{reference.name}</span>
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={onRemove} aria-label={`移除${label}`}>
                        <Trash2 className="size-3.5" />
                    </button>
                </>
            ) : (
                <div className="flex size-full flex-col items-center justify-center gap-1">
                    <button type="button" className="flex items-center gap-1 text-xs font-medium text-zinc-600 hover:text-zinc-900 dark:text-zinc-300 dark:hover:text-zinc-100" onClick={onUpload}>
                        <Upload className="size-3.5" />
                        上传{label}
                    </button>
                    {onOpenAssets ? (
                        <button type="button" className="text-[11px] text-sky-500 hover:underline" onClick={onOpenAssets}>
                            从资产选择
                        </button>
                    ) : null}
                </div>
            )}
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
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div key={item.id} className={`${compact ? "size-12" : "size-20"} group relative shrink-0 overflow-hidden rounded-md border border-zinc-200 dark:border-zinc-800`}>
                    <ResourceImage storageKey={item.storageKey} src={item.dataUrl} alt={item.name} className="size-full object-cover" />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">{index + 1}</span>
                    <ReferenceOrderButtons index={index} total={references.length} onMove={(offset) => onMoveReference(index, offset)} />
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考图">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? <div className="flex min-w-full items-center justify-center text-sm text-zinc-500">暂无参考图，最多 {maxCount} 张</div> : null}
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
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div key={item.id} className={`${compact ? "h-12 w-20" : "h-20 w-32"} group relative shrink-0 overflow-hidden rounded-md border border-zinc-200 bg-black dark:border-zinc-800`}>
                    <ResourceVideo storageKey={item.storageKey} src={item.url} className="size-full object-cover" muted preload="metadata" />
                    <span className="absolute left-1 top-1 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white">{index + 1}</span>
                    <ReferenceOrderButtons index={index} total={references.length} onMove={(offset) => onMoveReference(index, offset)} />
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考视频">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? <div className="flex min-w-full items-center justify-center text-sm text-zinc-500">暂无参考视频，最多 {maxCount} 个</div> : null}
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
            className={`hover-scrollbar hover-scrollbar-hint flex w-full min-w-0 max-w-full gap-2 overflow-x-scroll overflow-y-hidden rounded-lg border border-dashed border-zinc-300 p-2 overscroll-x-contain dark:border-zinc-700 ${compact ? "min-h-14" : "min-h-24 pb-3"}`}
        >
            {references.map((item, index) => (
                <div key={item.id} className={`${compact ? "h-12 w-40" : "h-20 w-48"} group relative flex shrink-0 flex-col justify-center gap-2 rounded-md border border-zinc-200 bg-zinc-50 px-2 dark:border-zinc-800 dark:bg-zinc-900`}>
                    <div className="flex min-w-0 items-center gap-2 text-xs text-zinc-500 dark:text-zinc-400">
                        <Music2 className="size-4 shrink-0" />
                        <span className="shrink-0 rounded bg-zinc-200 px-1 text-[10px] text-zinc-700 dark:bg-zinc-800 dark:text-zinc-200">{index + 1}</span>
                        <span className="truncate">{item.name}</span>
                    </div>
                    {!compact ? <ResourceAudio storageKey={item.storageKey} src={item.url} controls className="h-8 w-full" preload="metadata" /> : null}
                    <ReferenceOrderButtons index={index} total={references.length} onMove={(offset) => onMoveReference(index, offset)} />
                    <button type="button" className="absolute right-1 top-1 hidden size-6 items-center justify-center rounded bg-black/60 text-white group-hover:flex" onClick={() => onRemoveReference(item.id)} aria-label="移除参考音频">
                        <Trash2 className="size-3.5" />
                    </button>
                </div>
            ))}
            {!references.length ? <div className="flex min-w-full items-center justify-center text-center text-sm text-zinc-500">暂无参考音频，最多 {maxCount} 个，mp3/wav，单个 15MB 内</div> : null}
        </div>
    );
}

function ReferenceOrderButtons({ index, total, onMove }: { index: number; total: number; onMove: (offset: number) => void }) {
    if (total <= 1) return null;
    return (
        <div className="absolute inset-x-1 bottom-1 flex justify-between">
            <Button size="small" className="!h-6 !w-6 !min-w-6 !rounded-full !bg-white/85 !p-0 !shadow-sm" icon={<ArrowLeft className="size-3" />} disabled={index <= 0} onClick={() => onMove(-1)} />
            <Button size="small" className="!h-6 !w-6 !min-w-6 !rounded-full !bg-white/85 !p-0 !shadow-sm" icon={<ArrowRight className="size-3" />} disabled={index >= total - 1} onClick={() => onMove(1)} />
        </div>
    );
}
