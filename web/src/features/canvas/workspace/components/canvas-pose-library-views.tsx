import { useCallback, useState } from "react";
import { Button } from "antd";
import { Check, ImageOff, Maximize2, X } from "lucide-react";

import { poseLibraryFileUrl } from "@/shared/api/pose-library";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, type CanvasColorTheme } from "@/shared/lib/canvas-theme";
import type { PoseLibraryFacet, PoseLibraryItem, PoseLibraryPose } from "@/shared/types/pose-library";

export type PickedPose = {
    item: PoseLibraryItem;
    pose: PoseLibraryPose;
};

type PoseViewColors = {
    borderColor: string;
    cardBg: string;
    panelBg: string;
    activeBg: string;
    textColor: string;
    mutedColor: string;
    activeStroke: string;
    panelColor: string;
};

/** 左侧体系 / 分类逐级收窄计数导航组。 */
export function PoseFacetGroup({
    label,
    allLabel,
    allCount,
    facets,
    value,
    activeBg,
    textColor,
    mutedColor,
    onChange,
}: {
    label: string;
    allLabel: string;
    allCount?: number;
    facets?: PoseLibraryFacet[];
    value: string;
    activeBg: string;
    textColor: string;
    mutedColor: string;
    onChange: (next: string) => void;
}) {
    if (!facets?.length) return null;
    return (
        <div role="group" aria-label={label} className="flex flex-col gap-0.5">
            <div className="px-2 pb-1 text-[12px] font-medium" style={{ color: mutedColor }}>
                {label}
            </div>
            <button
                type="button"
                aria-pressed={value === ""}
                onClick={() => onChange("")}
                className="flex h-8 cursor-pointer items-center justify-between gap-2 rounded-lg px-2 text-left text-[13px] transition-colors"
                style={{
                    background: value === "" ? activeBg : "transparent",
                    color: value === "" ? textColor : mutedColor,
                    fontWeight: value === "" ? 500 : 400,
                }}
            >
                <span className="truncate">{allLabel}</span>
                {allCount !== undefined ? <span className="shrink-0 text-[12px] tabular-nums">{allCount}</span> : null}
            </button>
            {facets.map((facet) => {
                const active = value === facet.name;
                return (
                    <button
                        key={facet.name}
                        type="button"
                        aria-pressed={active}
                        title={facet.name}
                        onClick={() => onChange(facet.name)}
                        className="flex h-8 cursor-pointer items-center justify-between gap-2 rounded-lg px-2 text-left text-[13px] transition-colors"
                        style={{
                            background: active ? activeBg : "transparent",
                            color: active ? textColor : mutedColor,
                            fontWeight: active ? 500 : 400,
                        }}
                    >
                        <span className="truncate">{facet.name}</span>
                        <span className="shrink-0 text-[12px] tabular-nums">{facet.count}</span>
                    </button>
                );
            })}
        </div>
    );
}

/** 网格姿势卡片：支持点击多选、右上角选中徽标、放大查看高清原图与底部同组多视角切换。 */
export function PoseCard({
    pose,
    item,
    picked,
    colors,
    onToggle,
    onShowAngle,
    onPreview,
}: {
    pose: PoseLibraryPose;
    item: PoseLibraryItem;
    picked: Map<string, PickedPose>;
    colors: PoseViewColors;
    onToggle: (pose: PoseLibraryPose, item: PoseLibraryItem) => void;
    onShowAngle: (pose: PoseLibraryPose, item: PoseLibraryItem) => void;
    onPreview: (item: PoseLibraryItem) => void;
}) {
    const selected = picked.has(item.id);
    const pickedAngles = pose.items.filter((option) => picked.has(option.id)).length;
    return (
        <article
            className="group flex flex-col overflow-hidden rounded-xl border transition-colors"
            style={{
                borderColor: selected ? colors.activeStroke : colors.borderColor,
                background: colors.cardBg,
            }}
        >
            <div className="relative aspect-[3/4] overflow-hidden">
                <button
                    type="button"
                    aria-pressed={selected}
                    aria-label={`${selected ? "取消选择" : "选择"} ${pose.name} ${item.angle}`}
                    onClick={() => onToggle(pose, item)}
                    className="block size-full cursor-pointer border-0 bg-transparent p-0"
                >
                    <PoseThumbImage
                        src={poseLibraryFileUrl(item.id, "thumb", item.version)}
                        alt={`${pose.name}（${item.angle}）`}
                    />
                </button>
                <span
                    aria-hidden="true"
                    className="pointer-events-none absolute right-2 top-2 grid size-6 place-items-center rounded-full border transition-opacity"
                    style={{
                        borderColor: selected ? colors.activeStroke : colors.borderColor,
                        background: selected ? colors.activeStroke : colors.panelColor,
                        color: selected ? colors.panelColor : colors.mutedColor,
                        opacity: selected ? 1 : 0.72,
                    }}
                >
                    <Check className="size-3.5" strokeWidth={2.4} />
                </span>
                <button
                    type="button"
                    aria-label={`放大查看 ${pose.name} ${item.angle}`}
                    title="查看大图"
                    onClick={() => onPreview(item)}
                    className="absolute bottom-2 right-2 grid size-7 cursor-pointer place-items-center rounded-lg border opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                    style={{ borderColor: colors.borderColor, background: colors.panelColor, color: colors.textColor }}
                >
                    <Maximize2 className="size-3.5" />
                </button>
            </div>

            <div className="flex flex-col gap-1 p-2.5">
                <div className="truncate text-[13px] font-medium leading-4" title={pose.name} style={{ color: colors.textColor }}>
                    {pose.name}
                </div>
                <div className="flex items-center justify-between gap-2 text-[12px] leading-4" style={{ color: colors.mutedColor }}>
                    <span className="truncate">{pose.category}</span>
                    <span className="shrink-0">
                        {item.angle}
                        {pickedAngles > 1 ? ` · 已选 ${pickedAngles}` : ""}
                    </span>
                </div>
                {pose.items.length > 1 ? (
                    <div className="mt-1 flex flex-wrap gap-1" role="group" aria-label={`${pose.name} 视角切换`}>
                        {pose.items.map((option) => {
                            const active = option.id === item.id;
                            const isPicked = picked.has(option.id);
                            return (
                                <button
                                    key={option.id}
                                    type="button"
                                    aria-pressed={active}
                                    onClick={() => onShowAngle(pose, option)}
                                    className="cursor-pointer rounded-md border px-1.5 py-0.5 text-[12px] leading-4 transition-colors"
                                    style={{
                                        borderColor: active || isPicked ? colors.activeStroke : colors.borderColor,
                                        background: active ? colors.panelColor : "transparent",
                                        color: active ? colors.textColor : colors.mutedColor,
                                    }}
                                >
                                    {option.angle}
                                </button>
                            );
                        })}
                    </div>
                ) : null}
            </div>
        </article>
    );
}

/** 姿势原图高清预览二级浮层（支持切换同组视角并勾选）。 */
export function PosePreviewLightbox({
    preview,
    picked,
    colorTheme,
    backdropBackground,
    colors,
    onChangePreview,
    onToggle,
    onClose,
}: {
    preview: PickedPose;
    picked: Map<string, PickedPose>;
    colorTheme: CanvasColorTheme;
    backdropBackground: string;
    colors: PoseViewColors;
    onChangePreview: (next: PickedPose) => void;
    onToggle: (pose: PoseLibraryPose, item: PoseLibraryItem) => void;
    onClose: () => void;
}) {
    const isSelected = picked.has(preview.item.id);
    return (
        <div
            role="dialog"
            aria-modal="true"
            aria-label={`${preview.pose.name} 高清预览`}
            className="fixed inset-0 z-[60] flex items-center justify-center p-6 backdrop-blur-xs"
            style={{ background: backdropBackground }}
            onMouseDown={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <div
                className={`flex h-[78vh] w-full max-w-[900px] overflow-hidden rounded-2xl border ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...canvasGlassPanelSurface(colorTheme),
                    background: colors.panelBg,
                    borderColor: colors.borderColor,
                    color: colors.textColor,
                }}
            >
                <div className="relative flex min-w-0 flex-1 items-center justify-center p-4" style={{ background: colors.cardBg }}>
                    <PoseThumbImage
                        key={preview.item.id}
                        src={poseLibraryFileUrl(preview.item.id, "image", preview.item.version)}
                        alt={`${preview.pose.name}（${preview.item.angle}）`}
                        contain
                    />
                </div>
                <aside className="flex w-[248px] shrink-0 flex-col justify-between gap-4 border-l p-4" style={{ borderColor: colors.borderColor }}>
                    <div className="space-y-4">
                        <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                                {preview.pose.code ? (
                                    <span className="font-mono text-[12px]" style={{ color: colors.mutedColor }}>
                                        {preview.pose.code}
                                    </span>
                                ) : null}
                                <h3 className="m-0 text-[13px] font-semibold leading-5" style={{ color: colors.textColor }}>
                                    {preview.pose.name}
                                </h3>
                                <p className="m-0 mt-0.5 text-[12px]" style={{ color: colors.mutedColor }}>
                                    {preview.pose.category} · {preview.pose.system}
                                </p>
                            </div>
                            <button
                                type="button"
                                aria-label="关闭高清预览"
                                onClick={onClose}
                                className="grid size-7 shrink-0 cursor-pointer place-items-center rounded-md transition-opacity hover:opacity-75"
                                style={{ color: colors.mutedColor }}
                            >
                                <X className="size-4" />
                            </button>
                        </div>

                        {preview.pose.items.length > 1 ? (
                            <div className="space-y-2">
                                <div className="text-[12px]" style={{ color: colors.mutedColor }}>
                                    切换视角
                                </div>
                                <div className="grid grid-cols-2 gap-1.5">
                                    {preview.pose.items.map((option) => {
                                        const isCurrent = option.id === preview.item.id;
                                        const isPicked = picked.has(option.id);
                                        return (
                                            <button
                                                key={option.id}
                                                type="button"
                                                aria-pressed={isCurrent}
                                                onClick={() => onChangePreview({ pose: preview.pose, item: option })}
                                                className="flex cursor-pointer items-center justify-between rounded-lg border px-2 py-1.5 text-[12px]"
                                                style={{
                                                    borderColor: isCurrent ? colors.activeStroke : colors.borderColor,
                                                    background: isCurrent ? colors.activeBg : "transparent",
                                                    color: colors.textColor,
                                                }}
                                            >
                                                <span className="truncate">{option.angle}</span>
                                                {isPicked ? <Check className="size-3 shrink-0" /> : null}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                        ) : null}
                    </div>

                    <div className="flex flex-col gap-2">
                        <Button
                            block
                            type={isSelected ? "default" : "primary"}
                            onClick={() => onToggle(preview.pose, preview.item)}
                        >
                            {isSelected ? "取消选择" : `选择 ${preview.item.angle}`}
                        </Button>
                        <Button block type="text" onClick={onClose}>
                            返回列表
                        </Button>
                    </div>
                </aside>
            </div>
        </div>
    );
}

/** 姿势缩略图 / 原图加载器：失败回退为极简缺图图标。 */
export function PoseThumbImage({ src, alt, contain = false }: { src: string; alt: string; contain?: boolean }) {
    const [failed, setFailed] = useState(false);
    const handleRef = useCallback((img: HTMLImageElement | null) => {
        if (img?.complete && img.naturalWidth === 0) setFailed(true);
    }, []);
    if (failed) {
        return (
            <span className="grid size-full place-items-center opacity-50">
                <ImageOff className="size-5" />
            </span>
        );
    }
    return (
        <img
            ref={handleRef}
            src={src}
            alt={alt}
            loading="lazy"
            decoding="async"
            draggable={false}
            onError={() => setFailed(true)}
            className={`size-full ${contain ? "object-contain" : "object-cover"}`}
        />
    );
}
